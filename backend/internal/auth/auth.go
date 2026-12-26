package auth

import (
	"os-backend/internal/audit"
	"os-backend/internal/common"
)


import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/argon2"
	_ "modernc.org/sqlite"
)

const (
	common.SessionCookieName = "os_session"
	sessionTTL        = 12 * time.Hour
	sessionMaxAge     = 7 * 24 * time.Hour
	argonTime         = 3
	argonMemory       = 64 * 1024
	argonThreads      = 1
	argonKeyLen       = 32
	argonSaltLen      = 16
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,24}$`)

var commonPasswords = map[string]struct{}{
	"password": {}, "password123": {}, "123456789012": {}, "qwerty123456": {},
	"admin123456": {}, "administrator": {}, "letmein123456": {}, "welcome12345": {},
	"abc123456789": {}, "iloveyou1234": {},
}

type User struct {
	ID        int64
	Username  string
	Role      string
	CreatedAt string
}

type AuthContext struct {
	UserID    int64
	Username  string
	Role      string
	SessionID string
	CSRF      string
}

type authContextKey struct{}

func common.ContextFromRequest(r *http.Request) (*AuthContext, bool) {
	ctx, ok := r.Context().Value(authContextKey{}).(*AuthContext)
	return ctx, ok
}

type rateEntry struct {
	count       int
	windowStart time.Time
	lockedUntil time.Time
}

type common.RateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rateEntry
	max     int
	window  time.Duration
	lock    time.Duration
}

func common.NewRateLimiter(max int, window, lock time.Duration) *common.RateLimiter {
	return &common.RateLimiter{
		entries: make(map[string]*rateEntry),
		max:     max,
		window:  window,
		lock:    lock,
	}
}

func (rl *common.RateLimiter) Allow(key string) (bool, int) {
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

func (rl *common.RateLimiter) Fail(key string, lock time.Duration) {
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

func (rl *common.RateLimiter) Reset(key string) {
	if rl == nil {
		return
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.entries, key)
}

type AuthStore struct {
	db             *sql.DB
	setupFilePath  string
	loginUserLimit *common.RateLimiter
	loginIPLimit   *common.RateLimiter
	globalLimit    *common.RateLimiter
	dummyHash      string
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

func randomToken(n int) (string, error) {
	b, err := randomBytes(n)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func common.SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func common.ConstantTimeEqualHex(a, b string) bool {
	ab, err1 := hex.DecodeString(a)
	bb, err2 := hex.DecodeString(b)
	if err1 != nil || err2 != nil || len(ab) != len(bb) || len(ab) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(ab, bb) == 1
}

func hashPassword(password string) (string, error) {
	salt, err := randomBytes(argonSaltLen)
	if err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("argon2id$%d$%d$%d$%s$%s",
		argonTime, argonMemory, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "argon2id" {
		return false
	}
	var timeCost, memory, threads uint32
	if _, err := fmt.Sscanf(parts[1]+" "+parts[2]+" "+parts[3], "%d %d %d", &timeCost, &memory, &threads); err != nil {
		return false
	}
	if timeCost < 1 || timeCost > 10 || memory < 1024 || memory > 256*1024 || threads < 1 || threads > 4 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) != argonKeyLen {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, memory, uint8(threads), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func validateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return common.NewAPIError(400, "用户名需为 2-24 位字母、数字、下划线或连字符")
	}
	return nil
}

func validatePassword(password string) error {
	runes := []rune(password)
	if len(runes) < 12 || len(runes) > 128 {
		return common.NewAPIError(400, "密码需为 12-128 位且包含大小写字母、数字和符号")
	}
	var hasUpper, hasLower, hasDigit, hasSymbol bool
	for _, r := range runes {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r):
			hasSymbol = true
		}
	}
	if !hasUpper || !hasLower || !hasDigit || !hasSymbol {
		return common.NewAPIError(400, "密码需为 12-128 位且包含大小写字母、数字和符号")
	}
	if _, weak := commonPasswords[strings.ToLower(password)]; weak {
		return common.NewAPIError(400, "密码过于常见，请更换")
	}
	return nil
}

func OpenAuth(dbPath, setupTokenEnv, dataDir string) (*AuthStore, error) {
	if dbPath == "" {
		dbPath = filepath.Join(dataDir, "auth.db")
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	pragmas := []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA busy_timeout=5000`,
		`PRAGMA foreign_keys=ON`,
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, err
		}
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE COLLATE NOCASE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'admin',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash TEXT NOT NULL UNIQUE,
			csrf_token TEXT NOT NULL,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			ip TEXT NOT NULL DEFAULT '',
			ua TEXT NOT NULL DEFAULT '',
			revoked_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, err
		}
	}

	dummyToken, err := randomToken(24)
	if err != nil {
		db.Close()
		return nil, err
	}
	dummy, err := hashPassword(dummyToken)
	if err != nil {
		db.Close()
		return nil, err
	}

	a := &AuthStore{
		db:             db,
		setupFilePath:  filepath.Join(dataDir, "setup.token"),
		loginUserLimit: common.NewRateLimiter(5, 15*time.Minute, 15*time.Minute),
		loginIPLimit:   common.NewRateLimiter(20, 15*time.Minute, 15*time.Minute),
		globalLimit:    common.NewRateLimiter(120, time.Minute, time.Minute),
		dummyHash:      dummy,
	}
	if err := a.prepareSetupToken(setupTokenEnv); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

func (a *AuthStore) Close() error {
	return a.db.Close()
}

func getMeta(tx *sql.Tx, key string) (string, error) {
	var v string
	err := tx.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func setMeta(tx *sql.Tx, key, value string) error {
	_, err := tx.Exec(`INSERT INTO meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func deleteMeta(tx *sql.Tx, key string) error {
	_, err := tx.Exec(`DELETE FROM meta WHERE key = ?`, key)
	return err
}

func (a *AuthStore) prepareSetupToken(envToken string) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	initialized, err := getMeta(tx, "initialized")
	if err != nil {
		return err
	}
	var userCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&userCount); err != nil {
		return err
	}
	if initialized == "1" || userCount > 0 {
		if initialized != "1" {
			if err := setMeta(tx, "initialized", "1"); err != nil {
				return err
			}
		}
		_ = deleteMeta(tx, "setup_token_hash")
		_ = deleteMeta(tx, "setup_token_expires_at")
		_ = os.Remove(a.setupFilePath)
		return tx.Commit()
	}

	token := strings.TrimSpace(envToken)
	if envToken != "" && len(token) < 24 {
		return fmt.Errorf("OS_SETUP_TOKEN 至少 24 个字符")
	}
	if token == "" {
		if raw, err := os.ReadFile(a.setupFilePath); err == nil {
			token = strings.TrimSpace(string(raw))
		}
	}
	if len(token) < 24 {
		generated, err := randomToken(30)
		if err != nil {
			return err
		}
		token = generated
		if err := os.WriteFile(a.setupFilePath, []byte(token+"\n"), 0o600); err != nil {
			return fmt.Errorf("write setup token: %w", err)
		}
		log.Printf("初始化密钥已生成: %s（初始化完成后自动删除）", a.setupFilePath)
	} else if envToken != "" {
		log.Printf("初始化密钥已由 OS_SETUP_TOKEN 提供")
	}

	if err := setMeta(tx, "setup_token_hash", common.SHA256Hex(token)); err != nil {
		return err
	}
	if err := setMeta(tx, "setup_token_expires_at", time.Now().UTC().Add(24*time.Hour).Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *AuthStore) Initialized() (bool, error) {
	var v string
	err := a.db.QueryRow(`SELECT value FROM meta WHERE key = 'initialized'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
			return false, err
		}
		return count > 0, nil
	}
	if err != nil {
		return false, err
	}
	return v == "1", nil
}

func (a *AuthStore) checkSetupKey(key string) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hash, err := getMeta(tx, "setup_token_hash")
	if err != nil {
		return err
	}
	expStr, err := getMeta(tx, "setup_token_expires_at")
	if err != nil {
		return err
	}
	if hash == "" {
		return common.NewAPIError(401, "初始化密钥无效")
	}
	exp, err := time.Parse(time.RFC3339, expStr)
	if err != nil || time.Now().UTC().After(exp) {
		return common.NewAPIError(401, "初始化密钥已过期，请重启服务")
	}
	if !common.ConstantTimeEqualHex(common.SHA256Hex(key), hash) {
		return common.NewAPIError(401, "初始化密钥无效")
	}
	return nil
}

func (a *AuthStore) Setup(username, password, confirm, setupKey string) (*User, string, string, error) {
	initialized, err := a.Initialized()
	if err != nil {
		return nil, "", "", err
	}
	if initialized {
		return nil, "", "", common.NewAPIError(409, "系统已初始化")
	}
	if err := a.checkSetupKey(setupKey); err != nil {
		return nil, "", "", err
	}
	if err := validateUsername(username); err != nil {
		return nil, "", "", err
	}
	if err := validatePassword(password); err != nil {
		return nil, "", "", err
	}
	if password != confirm {
		return nil, "", "", common.NewAPIError(400, "两次输入的密码不一致")
	}
	hash, err := hashPassword(password)
	if err != nil {
		return nil, "", "", err
	}

	tx, err := a.db.Begin()
	if err != nil {
		return nil, "", "", err
	}
	defer tx.Rollback()

	var existing int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&existing); err != nil {
		return nil, "", "", err
	}
	var metaInit string
	if v, err := getMeta(tx, "initialized"); err == nil {
		metaInit = v
	} else {
		return nil, "", "", err
	}
	if existing > 0 || metaInit == "1" {
		return nil, "", "", common.NewAPIError(409, "系统已初始化")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := tx.Exec(`INSERT INTO users(username, password_hash, role, created_at, updated_at) VALUES(?, ?, 'admin', ?, ?)`,
		username, hash, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, "", "", common.NewAPIError(409, "系统已初始化")
		}
		return nil, "", "", err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, "", "", err
	}
	if err := setMeta(tx, "initialized", "1"); err != nil {
		return nil, "", "", err
	}
	_ = deleteMeta(tx, "setup_token_hash")
	_ = deleteMeta(tx, "setup_token_expires_at")
	if err := tx.Commit(); err != nil {
		return nil, "", "", err
	}
	_ = os.Remove(a.setupFilePath)

	user := &User{ID: id, Username: username, Role: "admin", CreatedAt: now}
	token, csrf, err := a.newSession(id, "", "")
	if err != nil {
		return nil, "", "", err
	}
	return user, token, csrf, nil
}

func loginKey(ip, username string) string {
	return ip + "|" + strings.ToLower(strings.TrimSpace(username))
}

func (a *AuthStore) Login(username, password, ip string) (*User, string, string, error) {
	userKey := loginKey(ip, username)
	if ok, _ := a.loginUserLimit.Allow(userKey); !ok {
		return nil, "", "", common.NewAPIError(429, "尝试过于频繁，请稍后再试")
	}
	if ok, _ := a.loginIPLimit.Allow(ip); !ok {
		return nil, "", "", common.NewAPIError(429, "尝试过于频繁，请稍后再试")
	}

	var u User
	var hash string
	err := a.db.QueryRow(`SELECT id, username, password_hash, role, created_at FROM users WHERE username = ?`,
		username).Scan(&u.ID, &u.Username, &hash, &u.Role, &u.CreatedAt)
	valid := verifyPassword(hash, password)
	if errors.Is(err, sql.ErrNoRows) {
		_ = verifyPassword(a.dummyHash, password)
	}
	if errors.Is(err, sql.ErrNoRows) || !valid {
		return nil, "", "", common.NewAPIError(401, "用户名或密码错误")
	}
	if err != nil {
		return nil, "", "", err
	}

	a.loginUserLimit.Reset(userKey)
	token, csrf, err := a.newSession(u.ID, ip, "")
	if err != nil {
		return nil, "", "", err
	}
	return &u, token, csrf, nil
}

func (a *AuthStore) newSession(userID int64, ip, ua string) (string, string, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	csrf, err := randomToken(24)
	if err != nil {
		return "", "", err
	}
	id, err := randomToken(16)
	if err != nil {
		return "", "", err
	}
	now := time.Now().UTC()
	_, err = a.db.Exec(`INSERT INTO sessions(id, user_id, token_hash, csrf_token, created_at, expires_at, last_seen_at, ip, ua)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, common.SHA256Hex(token), csrf,
		now.Format(time.RFC3339), now.Add(sessionTTL).Format(time.RFC3339), now.Format(time.RFC3339), ip, ua)
	if err != nil {
		return "", "", err
	}
	return token, csrf, nil
}

func (a *AuthStore) Authenticate(token string) (*AuthContext, error) {
	if token == "" {
		return nil, common.NewAPIError(401, "未登录")
	}
	now := time.Now().UTC()
	var ctx AuthContext
	var expiresStr, createdStr string
	err := a.db.QueryRow(`SELECT s.id, s.user_id, u.username, u.role, s.csrf_token, s.expires_at, s.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.revoked_at = ''`, common.SHA256Hex(token)).
		Scan(&ctx.SessionID, &ctx.UserID, &ctx.Username, &ctx.Role, &ctx.CSRF, &expiresStr, &createdStr)
	if err != nil {
		return nil, common.NewAPIError(401, "登录已过期")
	}
	expires, err1 := time.Parse(time.RFC3339, expiresStr)
	created, err2 := time.Parse(time.RFC3339, createdStr)
	if err1 != nil || err2 != nil || !now.Before(expires) || !now.Before(created.Add(sessionMaxAge)) {
		_ = a.Revoke(ctx.SessionID)
		return nil, common.NewAPIError(401, "登录已过期")
	}
	newExpires := expires
	if expires.Sub(now) < sessionTTL/2 {
		maxEnd := created.Add(sessionMaxAge)
		candidate := now.Add(sessionTTL)
		if candidate.Before(maxEnd) {
			newExpires = candidate
			_, _ = a.db.Exec(`UPDATE sessions SET expires_at = ? WHERE id = ?`, newExpires.Format(time.RFC3339), ctx.SessionID)
		}
	}
	_, _ = a.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE id = ?`, now.Format(time.RFC3339), ctx.SessionID)
	return &ctx, nil
}

func (a *AuthStore) Revoke(sessionID string) error {
	_, err := a.db.Exec(`UPDATE sessions SET revoked_at = ? WHERE id = ? AND revoked_at = ''`,
		time.Now().UTC().Format(time.RFC3339), sessionID)
	return err
}

func (a *AuthStore) RevokeOtherSessions(userID int64, sessionID string) error {
	_, err := a.db.Exec(`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND id != ? AND revoked_at = ''`,
		time.Now().UTC().Format(time.RFC3339), userID, sessionID)
	return err
}

func (a *AuthStore) ChangePassword(userID int64, oldPassword, newPassword, confirm string) error {
	var hash string
	if err := a.db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash); err != nil {
		return err
	}
	if !verifyPassword(hash, oldPassword) {
		return common.NewAPIError(400, "当前密码不正确")
	}
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	if newPassword == oldPassword {
		return common.NewAPIError(400, "新密码不能与当前密码相同")
	}
	if newPassword != confirm {
		return common.NewAPIError(400, "两次输入的密码不一致")
	}
	newHash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = a.db.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`,
		newHash, time.Now().UTC().Format(time.RFC3339), userID)
	return err
}

func writeSessionCookie(w http.ResponseWriter, token string, secure bool, maxAge int) {
	cookie := &http.Cookie{
		Name:     common.SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	}
	http.SetCookie(w, cookie)
}

func clearSessionCookie(w http.ResponseWriter, secure bool) {
	writeSessionCookie(w, "", secure, -1)
}

func common.IsSecureRequest(r *http.Request) bool {
	if strings.EqualFold(os.Getenv("OS_COOKIE_SECURE"), "1") {
		return true
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func common.ClientIP(r *http.Request) string {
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

func common.SameOrigin(r *http.Request) bool {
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

func (a *AuthStore) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := common.ClientIP(r)
		if ok, _ := s.globalLimit.Allow(ip); !ok {
			common.WriteJSON(w, http.StatusTooManyRequests, common.Result{OK: false, Error: "请求过于频繁"})
			return
		}
		cookie, err := r.Cookie(common.SessionCookieName)
		if err != nil || cookie.Value == "" {
			common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
			return
		}
		ctx, err := s.Authenticate(cookie.Value)
		if err != nil {
			clearSessionCookie(w, common.IsSecureRequest(r))
			common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "登录已过期"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !common.SameOrigin(r) || !common.ConstantTimeEqualHex(common.SHA256Hex(r.Header.Get("X-CSRF-Token")), common.SHA256Hex(ctx.CSRF)) {
				common.WriteJSON(w, http.StatusForbidden, common.Result{OK: false, Error: "跨站请求被拒绝"})
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authContextKey{}, ctx)))
	}
}

func (a *AuthStore) HandleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	initialized, err := s.Initialized()
	if err != nil {
		common.WriteJSON(w, http.StatusInternalServerError, common.Result{OK: false, Error: "服务异常"})
		return
	}
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"initialized": initialized}})
}

func decodeAuthJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	body := http.MaxBytesReader(w, r.Body, 8192)
	defer body.Close()
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		return common.NewAPIError(400, "请求格式无效")
	}
	return nil
}

func (a *AuthStore) HandleSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && !common.SameOrigin(r) {
		common.WriteJSON(w, http.StatusForbidden, common.Result{OK: false, Error: "跨站请求被拒绝"})
		return
	}
	var body struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
		SetupKey        string `json:"setupKey"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	user, token, csrf, err := s.Setup(body.Username, body.Password, body.ConfirmPassword, body.SetupKey)
	if err != nil {
		status := http.StatusInternalServerError
		msg := err.Error()
		var ae *common.ApiError
		if errors.As(err, &ae) {
			status, msg = ae.Status, ae.Msg
		}
		s.Audit.Log(fmt.Sprintf("setup:%s", body.Username), "setup", "/api/auth/setup", status, msg, common.ClientIP(r))
		common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
		return
	}
	writeSessionCookie(w, token, common.IsSecureRequest(r), int(sessionTTL.Seconds()))
	s.Audit.Log(fmt.Sprintf("%d:%s", user.ID, user.Username), "setup", "/api/auth/setup", 200, "", common.ClientIP(r))
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: accountPayload(user, csrf)})
}

func (a *AuthStore) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && !common.SameOrigin(r) {
		common.WriteJSON(w, http.StatusForbidden, common.Result{OK: false, Error: "跨站请求被拒绝"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	ip := common.ClientIP(r)
	user, token, csrf, err := s.Login(body.Username, body.Password, ip)
	if err != nil {
		status := http.StatusInternalServerError
		msg := err.Error()
		var ae *common.ApiError
		if errors.As(err, &ae) {
			status, msg = ae.Status, ae.Msg
		}
		s.Audit.Log(fmt.Sprintf("login:%s", body.Username), "login_fail", "/api/auth/login", status, msg, ip)
		common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
		return
	}
	writeSessionCookie(w, token, common.IsSecureRequest(r), int(sessionTTL.Seconds()))
	s.Audit.Log(fmt.Sprintf("%d:%s", user.ID, user.Username), "login", "/api/auth/login", 200, "", ip)
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: accountPayload(user, csrf)})
}

func accountPayload(user *User, csrf string) map[string]any {
	return map[string]any{
		"id":        user.ID,
		"username":  user.Username,
		"role":      user.Role,
		"createdAt": user.CreatedAt,
		"csrfToken": csrf,
	}
}

func (a *AuthStore) HandleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ctx, ok := common.ContextFromRequest(r)
	if !ok {
		common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
		return
	}
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{
		"id":        ctx.UserID,
		"username":  ctx.Username,
		"role":      ctx.Role,
		"csrfToken": ctx.CSRF,
	}})
}

func (a *AuthStore) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ctx, _ := common.ContextFromRequest(r)
	if ctx != nil {
		_ = s.Revoke(ctx.SessionID)
		s.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "logout", "/api/auth/logout", 200, "", common.ClientIP(r))
	}
	clearSessionCookie(w, common.IsSecureRequest(r))
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"ok": true}})
}

func (a *AuthStore) HandleChangePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ctx, ok := common.ContextFromRequest(r)
	if !ok {
		common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
		return
	}
	var body struct {
		OldPassword     string `json:"oldPassword"`
		NewPassword     string `json:"newPassword"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	if err := s.ChangePassword(ctx.UserID, body.OldPassword, body.NewPassword, body.ConfirmPassword); err != nil {
		status := http.StatusInternalServerError
		msg := err.Error()
		var ae *common.ApiError
		if errors.As(err, &ae) {
			status, msg = ae.Status, ae.Msg
		}
		s.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "password_fail", "/api/auth/password", status, msg, common.ClientIP(r))
		common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
		return
	}
	_ = s.RevokeOtherSessions(ctx.UserID, ctx.SessionID)
	s.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "password", "/api/auth/password", 200, "", common.ClientIP(r))
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"ok": true}})
}
