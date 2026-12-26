package common

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	MaxBodyBytes      = 15 << 20
	SessionCookieName = "os_session"
)

type Result struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

type ApiError struct {
	Status int
	Msg    string
}

func (e *ApiError) Error() string { return e.Msg }

func NewAPIError(status int, msg string) *ApiError { return &ApiError{Status: status, Msg: msg} }

func EnvOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

type Handler func(http.ResponseWriter, *http.Request) (any, error)

type AuthContext struct {
	UserID    int64
	Username  string
	Role      string
	SessionID string
	CSRF      string
}

type authContextKey struct{}

func WithAuthContext(r *http.Request, ctx *AuthContext) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), authContextKey{}, ctx))
}

func ContextFromRequest(r *http.Request) (*AuthContext, bool) {
	ctx, ok := r.Context().Value(authContextKey{}).(*AuthContext)
	return ctx, ok
}

type AuditHook func(actor, action, target string, status int, msg, ip string)

func WriteJSON(w http.ResponseWriter, status int, payload Result) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	body := http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	defer body.Close()
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		return NewAPIError(400, "请求格式无效")
	}
	return nil
}

func StatusOf(err error) (int, string) {
	status := http.StatusInternalServerError
	msg := err.Error()
	var ae *ApiError
	if errors.As(err, &ae) {
		status = ae.Status
		msg = ae.Msg
	} else if errors.Is(err, os.ErrNotExist) {
		status = http.StatusNotFound
	}
	return status, msg
}

func Wrap(action string, fn Handler, audit AuditHook) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fn(w, r)
		status := http.StatusOK
		msg := ""
		if err != nil {
			status, msg = StatusOf(err)
			WriteJSON(w, status, Result{OK: false, Error: msg})
		} else {
			WriteJSON(w, status, Result{OK: true, Data: data})
		}
		if audit != nil {
			actor := ClientIP(r)
			if id, name, ok := ActorFromRequest(r); ok {
				actor = fmt.Sprintf("%d:%s", id, name)
			}
			audit(actor, action, r.URL.RequestURI(), status, msg, ClientIP(r))
		}
	}
}

func NormalizeVirtualPath(input string) string {
	s := strings.ReplaceAll(input, "\\", "/")
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return path.Clean(s)
}

func IsValidEntryName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 255 {
		return false
	}
	return !strings.ContainsAny(name, "/\\\x00")
}

func ActorFromRequest(r *http.Request) (int64, string, bool) {
	ctx, ok := ContextFromRequest(r)
	if !ok {
		return 0, "", false
	}
	return ctx.UserID, ctx.Username, true
}

func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func ConstantTimeEqualHex(a, b string) bool {
	ab, err1 := hex.DecodeString(a)
	bb, err2 := hex.DecodeString(b)
	if err1 != nil || err2 != nil || len(ab) != len(bb) || len(ab) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(ab, bb) == 1
}

func IsSecureRequest(r *http.Request) bool {
	if strings.EqualFold(os.Getenv("OS_COOKIE_SECURE"), "1") {
		return true
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if strings.EqualFold(os.Getenv("OS_TRUST_PROXY"), "1") {
		if xff := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); xff != "" {
			return xff
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	return host
}

func SameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		origin = strings.TrimSpace(r.Header.Get("Referer"))
		if origin != "" {
			if idx := strings.Index(origin, "://"); idx >= 0 {
				rest := origin[idx+3:]
				if slash := strings.IndexByte(rest, '/'); slash >= 0 {
					origin = origin[:idx+3+slash]
				}
			}
		}
	}
	if origin == "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if strings.EqualFold(os.Getenv("OS_TRUST_PROXY"), "1") {
		if forwardedHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); forwardedHost != "" {
			host = forwardedHost
		}
	}
	return strings.EqualFold(origin, scheme+"://"+host)
}

type rateEntry struct {
	count       int
	windowStart time.Time
	lockedUntil time.Time
}

type RateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rateEntry
	max     int
	window  time.Duration
	lock    time.Duration
}

func NewRateLimiter(max int, window, lock time.Duration) *RateLimiter {
	return &RateLimiter{
		entries: make(map[string]*rateEntry),
		max:     max,
		window:  window,
		lock:    lock,
	}
}

func (rl *RateLimiter) Allow(key string) (bool, int) {
	if rl == nil {
		return true, 0
	}
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if len(rl.entries) > 10000 {
		for k, e := range rl.entries {
			if now.After(e.lockedUntil) && now.Sub(e.windowStart) > rl.window {
				delete(rl.entries, k)
			}
		}
	}

	e := rl.entries[key]
	if e == nil {
		e = &rateEntry{windowStart: now}
		rl.entries[key] = e
	}
	if now.Before(e.lockedUntil) {
		return false, int(e.lockedUntil.Sub(now).Seconds()) + 1
	}
	if now.Sub(e.windowStart) >= rl.window {
		e.count = 0
		e.windowStart = now
	}
	e.count++
	if e.count > rl.max {
		e.lockedUntil = now.Add(rl.lock)
		return false, int(rl.lock.Seconds())
	}
	return true, 0
}

func (rl *RateLimiter) Fail(key string, lock time.Duration) {
	if rl == nil {
		return
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	e := rl.entries[key]
	if e == nil {
		e = &rateEntry{windowStart: time.Now()}
		rl.entries[key] = e
	}
	e.lockedUntil = time.Now().Add(lock)
}

func (rl *RateLimiter) Reset(key string) {
	if rl == nil {
		return
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.entries, key)
}

func IsCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }
