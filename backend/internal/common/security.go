package common

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type redisClient struct {
	conn net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
}

func dialRedis(addr, password string, db int) (*redisClient, error) {
	conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(800 * time.Millisecond))
	c := &redisClient{conn: conn, r: bufio.NewReader(conn), w: bufio.NewWriter(conn)}
	if password != "" {
		if _, err := c.do("AUTH", password); err != nil {
			conn.Close()
			return nil, err
		}
	}
	if db != 0 {
		if _, err := c.do("SELECT", strconv.Itoa(db)); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return c, nil
}

func (c *redisClient) close() { _ = c.conn.Close() }

func (c *redisClient) do(args ...string) (any, error) {
	if _, err := fmt.Fprintf(c.w, "*%d\r\n", len(args)); err != nil {
		return nil, err
	}
	for _, arg := range args {
		if _, err := fmt.Fprintf(c.w, "$%d\r\n%s\r\n", len(arg), arg); err != nil {
			return nil, err
		}
	}
	if err := c.w.Flush(); err != nil {
		return nil, err
	}
	line, err := c.r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if len(line) == 0 {
		return nil, errors.New("empty redis reply")
	}
	switch line[0] {
	case '+':
		return line[1:], nil
	case '-':
		return nil, fmt.Errorf("redis: %s", line[1:])
	case ':':
		return strconv.ParseInt(line[1:], 10, 64)
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(c.r, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	default:
		return nil, fmt.Errorf("unsupported redis reply: %q", line)
	}
}

func (rl *RateLimiter) redisKey(key string) string {
	if len(key) > 120 {
		key = SHA256Hex(key)
	}
	return rl.redisPrefix + key
}

func (rl *RateLimiter) redisDo(args ...string) (int64, error) {
	c, err := dialRedis(rl.redisAddr, rl.redisPass, rl.redisDB)
	if err != nil {
		return 0, err
	}
	defer c.close()
	v, err := c.do(args...)
	if err != nil {
		return 0, err
	}
	switch n := v.(type) {
	case int64:
		return n, nil
	case nil:
		return 0, nil
	default:
		return 0, nil
	}
}

func (rl *RateLimiter) allowRedis(key string) (bool, int) {
	lockKey := rl.redisKey("lock:" + key)
	countKey := rl.redisKey("count:" + key)
	windowSec := int(rl.window.Seconds())
	if windowSec < 1 {
		windowSec = 1
	}
	lockSec := int(rl.lock.Seconds())
	if lockSec < 1 {
		lockSec = 1
	}
	c, err := dialRedis(rl.redisAddr, rl.redisPass, rl.redisDB)
	if err != nil {
		return !rl.failClosed, 1
	}
	defer c.close()
	v, err := c.do("EXISTS", lockKey)
	if err != nil {
		return !rl.failClosed, 1
	}
	if n, ok := v.(int64); ok && n > 0 {
		return false, lockSec
	}
	v, err = c.do("INCR", countKey)
	if err != nil {
		return !rl.failClosed, 1
	}
	count, ok := v.(int64)
	if !ok {
		return !rl.failClosed, 1
	}
	if count == 1 {
		_, _ = c.do("EXPIRE", countKey, strconv.Itoa(windowSec))
	}
	if count > int64(rl.max) {
		_, _ = c.do("SET", lockKey, "1", "NX", "EX", strconv.Itoa(lockSec))
		return false, lockSec
	}
	return true, 0
}

func (rl *RateLimiter) failRedis(key string, lock time.Duration) {
	lockSec := int(lock.Seconds())
	if lockSec < 1 {
		lockSec = 1
	}
	_, _ = rl.redisDo("SET", rl.redisKey("lock:"+key), "1", "EX", strconv.Itoa(lockSec))
}

func (rl *RateLimiter) resetRedis(key string) {
	_, _ = rl.redisDo("DEL", rl.redisKey("count:"+key), rl.redisKey("lock:"+key))
}

func (rl *RateLimiter) countRedis(key string) int {
	c, err := dialRedis(rl.redisAddr, rl.redisPass, rl.redisDB)
	if err != nil {
		return 0
	}
	defer c.close()
	v, err := c.do("GET", rl.redisKey("count:"+key))
	if err != nil {
		return 0
	}
	s, ok := v.(string)
	if !ok {
		return 0
	}
	n, _ := strconv.Atoi(s)
	return n
}

// Count returns the current count for key without increasing it.
func (rl *RateLimiter) Count(key string) int {
	if rl == nil {
		return 0
	}
	if rl.redisAddr != "" {
		return rl.countRedis(key)
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if e := rl.entries[key]; e != nil && time.Since(e.windowStart) < rl.window {
		return e.count
	}
	return 0
}

// RedisDistinctAdd counts distinct members in a sliding window; used to detect
// credential stuffing (many usernames from one IP). Returns -1 when Redis is unavailable.
func RedisDistinctAdd(bucket, member string, window time.Duration) int {
	addr := strings.TrimSpace(os.Getenv("OS_REDIS_ADDR"))
	if addr == "" {
		return -1
	}
	rl := &RateLimiter{
		redisAddr:   addr,
		redisPass:   os.Getenv("OS_REDIS_PASSWORD"),
		redisDB:     EnvInt("OS_REDIS_DB", 0),
		redisPrefix: EnvOrDefault("OS_REDIS_PREFIX", "os:rl:"),
		failClosed:  true,
	}
	key := rl.redisKey("distinct:" + bucket)
	added, err := rl.redisDo("SADD", key, member)
	if err != nil {
		return -1
	}
	if added == 1 {
		sec := int64(window.Seconds())
		if sec < 1 {
			sec = 1
		}
		_, _ = rl.redisDo("EXPIRE", key, strconv.FormatInt(sec, 10))
	}
	count, err := rl.redisDo("SCARD", key)
	if err != nil {
		return -1
	}
	return int(count)
}

func NotifySecurity(event, severity string, fields map[string]any) {
	webhook := strings.TrimSpace(os.Getenv("OS_SECURITY_WEBHOOK"))
	if webhook == "" {
		return
	}
	payload := map[string]any{
		"event":    event,
		"severity": severity,
		"time":     time.Now().UTC().Format(time.RFC3339),
		"fields":   fields,
	}
	go func() {
		data, err := json.Marshal(payload)
		if err != nil {
			return
		}
		client := &http.Client{Timeout: 2 * time.Second}
		req, err := http.NewRequest(http.MethodPost, webhook, bytes.NewReader(data))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if token := strings.TrimSpace(os.Getenv("OS_SECURITY_WEBHOOK_TOKEN")); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("security webhook failed: %v", err)
			return
		}
		_ = resp.Body.Close()
	}()
}

func DeviceFingerprint(r *http.Request) string {
	raw := r.UserAgent() + "|" + r.Header.Get("Accept-Language")
	h := SHA256Hex(raw)
	if len(h) > 16 {
		return h[:16]
	}
	return h
}

func IPPrefix(ipStr string) string {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return ""
	}
	if ip.To4() != nil {
		if _, cidr, err := net.ParseCIDR(ip.String() + "/24"); err == nil {
			return cidr.String()
		}
	}
	if _, cidr, err := net.ParseCIDR(ip.String() + "/48"); err == nil {
		return cidr.String()
	}
	return ""
}

func IsPrivateIP(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}
