package auth

import (
	"os-backend/internal/audit"
	"os-backend/internal/common"
)

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/argon2"
	_ "modernc.org/sqlite"
)

const (
	argonTime     = 3
	argonMemory   = 64 * 1024
	argonThreads  = 1
	argonKeyLen   = 32
	argonSaltLen  = 16
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,24}$`)

var commonPasswords = map[string]struct{}{
	"password": {}, "password123": {}, "123456789012": {}, "qwerty123456": {},
	"admin123456": {}, "administrator": {}, "letmein123456": {}, "welcome12345": {},
	"abc123456789": {}, "iloveyou1234": {}, "1234567890ab": {}, "qwertyuiop12": {},
	"admin@123456": {}, "root12345678": {}, "passw0rd123!": {}, "changeme1234!": {},
	"p@ssw0rd1234": {}, "1234567890a!": {}, "zaq12wsxcde3": {}, "qazwsx12345!": {},
}

type User struct {
	ID        int64
	Username  string
	Role      string
	CreatedAt string
}

type SessionInfo struct {
	ID        string `json:"id"`
	IP        string `json:"ip"`
	UA        string `json:"ua"`
	CreatedAt string `json:"createdAt"`
	LastSeen  string `json:"lastSeen"`
	Current   bool   `json:"current"`
}

type LoginOutcome struct {
	User           *User
	Token          string
	CSRF           string
	Stage          string
	Ticket         string
	EnrollSecret   string
	EnrollURI      string
	RecoveryCodes  []string
	Risk           *riskDecision
}

type AuthStore struct {
	Audit          *audit.AuditStore
	db             *sql.DB
	loginUserLimit *common.RateLimiter
	loginIPLimit   *common.RateLimiter
	globalLimit    *common.RateLimiter
	failureLimit   *common.RateLimiter
	stuffingLimit  *common.RateLimiter
	challengeLimit *common.RateLimiter
	dummyHash      string
	sessionIdle    time.Duration
	sessionMaxAge  time.Duration
	maxSessions    int
	mfaKey         []byte
	risk           *RiskEngine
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

func OpenAuth(dbPath, dataDir string) (*AuthStore, error) {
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
		`CREATE TABLE IF NOT EXISTS password_history (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_password_history_user ON password_history(user_id, id DESC)`,
		`CREATE TABLE IF NOT EXISTS mfa (
			user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			secret_enc TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 0,
			last_counter INTEGER NOT NULL DEFAULT 0,
			recovery_hashes TEXT NOT NULL DEFAULT '[]',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS auth_tickets (
			ticket_hash TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			scope TEXT NOT NULL,
			secret_enc TEXT NOT NULL DEFAULT '',
			recovery_hashes TEXT NOT NULL DEFAULT '[]',
			ip TEXT NOT NULL DEFAULT '',
			ua TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS login_challenges (
			id TEXT PRIMARY KEY,
			target TEXT NOT NULL,
			answer_hash TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			used_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS login_profiles (
			user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			country TEXT NOT NULL DEFAULT '',
			city TEXT NOT NULL DEFAULT '',
			lat REAL NOT NULL DEFAULT 0,
			lon REAL NOT NULL DEFAULT 0,
			device TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			last_at TEXT NOT NULL,
			regions TEXT NOT NULL DEFAULT '[]',
			devices TEXT NOT NULL DEFAULT '[]',
			updated_at TEXT NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, err
		}
	}

	tx, err := db.Begin()
	if err != nil {
		db.Close()
		return nil, err
	}
	mfaKey, err := initMFAKey(db, tx)
	if err != nil {
		_ = tx.Rollback()
		db.Close()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		db.Close()
		return nil, err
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
		loginUserLimit: common.NewRateLimiterFromEnv(5, 15*time.Minute, 15*time.Minute),
		loginIPLimit:   common.NewRateLimiterFromEnv(20, 15*time.Minute, 15*time.Minute),
		globalLimit:    common.NewRateLimiterFromEnv(120, time.Minute, time.Minute),
		failureLimit:   common.NewRateLimiterFromEnv(50, 15*time.Minute, 15*time.Minute),
		stuffingLimit:  common.NewRateLimiterFromEnv(4, 15*time.Minute, 15*time.Minute),
		challengeLimit: common.NewRateLimiterFromEnv(20, 5*time.Minute, 5*time.Minute),
		dummyHash:      dummy,
		sessionIdle:    common.EnvDuration("OS_SESSION_IDLE", 30*time.Minute),
		sessionMaxAge:  common.EnvDuration("OS_SESSION_MAX_AGE", 8*time.Hour),
		maxSessions:    common.EnvInt("OS_MAX_SESSIONS", 2),
		mfaKey:         mfaKey,
		risk:           newRiskEngine(),
	}
	if err := a.prepareSetupState(filepath.Join(dataDir, "setup.token")); err != nil {
		db.Close()
		return nil, err
	}
	a.purgeExpiredAuthRows()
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

func (a *AuthStore) prepareSetupState(legacySetupFile string) error {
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
	if initialized != "1" && userCount > 0 {
		if err := setMeta(tx, "initialized", "1"); err != nil {
			return err
		}
	}
	_ = deleteMeta(tx, "setup_token_hash")
	_ = deleteMeta(tx, "setup_token_expires_at")
	_ = os.Remove(legacySetupFile)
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

func (a *AuthStore) Setup(username, password, confirm string) (*User, string, string, error) {
	initialized, err := a.Initialized()
	if err != nil {
		return nil, "", "", err
	}
	if initialized {
		return nil, "", "", common.NewAPIError(409, "系统已初始化")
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
	if _, err := tx.Exec(`INSERT INTO password_history(user_id, password_hash, created_at) VALUES(?, ?, ?)`, id, hash, now); err != nil {
		return nil, "", "", err
	}
	if err := setMeta(tx, "initialized", "1"); err != nil {
		return nil, "", "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", "", err
	}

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

func failureKey(ip, ua string) string {
	return ip + "|" + common.DeviceFingerprint(&http.Request{Header: http.Header{"User-Agent": []string{ua}}})
}

func (a *AuthStore) verifiedLogin(username, password, ip, ua string) (*User, *riskDecision, error) {
	userKey := loginKey(ip, username)
	if ok, _ := a.loginUserLimit.Allow(userKey); !ok {
		return nil, nil, common.NewAPIError(429, "尝试过于频繁，请稍后再试")
	}
	if ok, _ := a.loginIPLimit.Allow(ip); !ok {
		return nil, nil, common.NewAPIError(429, "尝试过于频繁，请稍后再试")
	}
	if distinct := common.RedisDistinctAdd(ip, strings.ToLower(strings.TrimSpace(username)), 15*time.Minute); distinct >= 5 {
		a.loginIPLimit.Fail(ip, 15*time.Minute)
		common.NotifySecurity("credential_stuffing", "critical", map[string]any{
			"ip": ip, "distinct_accounts": distinct,
		})
		return nil, nil, common.NewAPIError(429, "尝试过于频繁，请稍后再试")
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
		_, _ = a.failureLimit.Allow(failureKey(ip, ua))
		return nil, nil, common.NewAPIError(401, "用户名或密码错误")
	}
	if err != nil {
		return nil, nil, err
	}

	a.loginUserLimit.Reset(userKey)
	a.failureLimit.Reset(failureKey(ip, ua))
	decision := a.evaluateRisk(u.ID, ip, common.DeviceFingerprint(&http.Request{Header: http.Header{"User-Agent": []string{ua}}}))
	return &u, &decision, nil
}

func (a *AuthStore) Login(username, password, ip string) (*User, string, string, error) {
	outcome, err := a.LoginWithContext(username, password, ip, "", "", "", "")
	if err != nil {
		return nil, "", "", err
	}
	return outcome.User, outcome.Token, outcome.CSRF, nil
}

func (a *AuthStore) LoginWithContext(username, password, ip, ua, challengeID, challengeAnswer, turnstileToken string) (*LoginOutcome, error) {
	if a.challengeRequired(ip, ua, username) {
		answer := challengeAnswer
		if answer == "" {
			answer = turnstileToken
		}
		if !a.verifyChallenge(challengeID, answer, ip, ua) {
			return nil, common.NewAPIError(428, "需要人机验证")
		}
	}

	u, decision, err := a.verifiedLogin(username, password, ip, ua)
	if err != nil {
		return nil, err
	}
	out := &LoginOutcome{User: u, Stage: "authenticated", Risk: decision}
	device := common.DeviceFingerprint(&http.Request{Header: http.Header{"User-Agent": []string{ua}}})

	if decision.Action == "freeze" {
		_ = a.RevokeAllSessions(u.ID)
		a.loginUserLimit.Fail(loginKey(ip, username), 15*time.Minute)
		return nil, common.NewAPIError(423, "检测到异常登录，账号已临时冻结")
	}
	if decision.Action == "deny" {
		return nil, common.NewAPIError(403, "登录风险过高，已拒绝")
	}

	mfaRequired := common.EnvBool("OS_MFA_REQUIRED") || decision.Action == "challenge"
	if mfaRequired {
		enabled, err := a.mfaEnabled(u.ID)
		if err != nil {
			return nil, err
		}
		if !enabled {
			secret, err := generateTOTPSecret()
			if err != nil {
				return nil, err
			}
			enc, err := a.encryptSecret(secret)
			if err != nil {
				return nil, err
			}
			codes, hashes, err := generateRecoveryCodes()
			if err != nil {
				return nil, err
			}
			hashesJSON, _ := json.Marshal(hashes)
			ticket, err := a.issueTicket(u.ID, "mfa_enroll", ip, device, enc, string(hashesJSON))
			if err != nil {
				return nil, err
			}
			out.Stage = "mfa_enroll"
			out.Ticket = ticket
			out.EnrollSecret = secret
			out.EnrollURI = otpauthURI(u.Username, secret)
			out.RecoveryCodes = codes
			return out, nil
		}
		ticket, err := a.issueTicket(u.ID, "mfa_verify", ip, device, "", "")
		if err != nil {
			return nil, err
		}
		out.Stage = "mfa_verify"
		out.Ticket = ticket
		return out, nil
	}

	token, csrf, err := a.newSession(u.ID, ip, device)
	if err != nil {
		return nil, err
	}
	out.Token, out.CSRF = token, csrf
	return out, nil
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
	if a.maxSessions > 0 {
		rows, err := a.db.Query(`SELECT id FROM sessions WHERE user_id = ? AND revoked_at = ''
			ORDER BY CASE WHEN last_seen_at > '' THEN last_seen_at ELSE created_at END ASC`, userID)
		if err == nil {
			var ids []string
			for rows.Next() {
				var sid string
				if rows.Scan(&sid) == nil {
					ids = append(ids, sid)
				}
			}
			_ = rows.Close()
			for i := 0; i < len(ids)-a.maxSessions+1; i++ {
				_ = a.Revoke(ids[i])
			}
		}
	}
	_, err = a.db.Exec(`INSERT INTO sessions(id, user_id, token_hash, csrf_token, created_at, expires_at, last_seen_at, ip, ua)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, common.SHA256Hex(token), csrf,
		now.Format(time.RFC3339), now.Add(a.sessionIdle).Format(time.RFC3339), now.Format(time.RFC3339), ip, ua)
	if err != nil {
		return "", "", err
	}
	return token, csrf, nil
}

func (a *AuthStore) Authenticate(token string, r *http.Request) (*common.AuthContext, error) {
	if token == "" {
		return nil, common.NewAPIError(401, "未登录")
	}
	now := time.Now().UTC()
	var ctx common.AuthContext
	var expiresStr, createdStr, lastSeenStr, sessionIP, sessionUA string
	err := a.db.QueryRow(`SELECT s.id, s.user_id, u.username, u.role, s.csrf_token, s.expires_at, s.created_at, s.last_seen_at, s.ip, s.ua
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.revoked_at = ''`, common.SHA256Hex(token)).
		Scan(&ctx.SessionID, &ctx.UserID, &ctx.Username, &ctx.Role, &ctx.CSRF,
			&expiresStr, &createdStr, &lastSeenStr, &sessionIP, &sessionUA)
	if err != nil {
		return nil, common.NewAPIError(401, "登录已过期")
	}
	expires, err1 := time.Parse(time.RFC3339, expiresStr)
	created, err2 := time.Parse(time.RFC3339, createdStr)
	lastSeen, err3 := time.Parse(time.RFC3339, lastSeenStr)
	if err1 != nil || err2 != nil || err3 != nil ||
		!now.Before(expires) || !now.Before(created.Add(a.sessionMaxAge)) ||
		now.After(lastSeen.Add(a.sessionIdle)) {
		_ = a.Revoke(ctx.SessionID)
		return nil, common.NewAPIError(401, "登录已过期")
	}
	if r != nil {
		ua := common.DeviceFingerprint(r)
		if sessionUA != "" && ua != sessionUA {
			_ = a.Revoke(ctx.SessionID)
			common.NotifySecurity("session_device_mismatch", "warning", map[string]any{
				"user_id": ctx.UserID, "ip": common.ClientIP(r),
			})
			return nil, common.NewAPIError(401, "登录环境变化，请重新登录")
		}
		ip := common.ClientIP(r)
		if common.EnvBool("OS_SESSION_BIND_IP") && sessionIP != "" && common.IPPrefix(ip) != common.IPPrefix(sessionIP) {
			_ = a.Revoke(ctx.SessionID)
			common.NotifySecurity("session_ip_change", "warning", map[string]any{
				"user_id": ctx.UserID, "ip": ip, "previous_prefix": common.IPPrefix(sessionIP),
			})
			return nil, common.NewAPIError(401, "网络环境变化，请重新登录")
		}
	}
	newExpires := expires
	if expires.Sub(now) < a.sessionIdle/2 {
		maxEnd := created.Add(a.sessionMaxAge)
		candidate := now.Add(a.sessionIdle)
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

func (a *AuthStore) RevokeAllSessions(userID int64) error {
	_, err := a.db.Exec(`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`,
		time.Now().UTC().Format(time.RFC3339), userID)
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
	rows, err := a.db.Query(`SELECT password_hash FROM password_history WHERE user_id = ? ORDER BY id DESC LIMIT 5`, userID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var prev string
		if rows.Scan(&prev) == nil && verifyPassword(prev, newPassword) {
			_ = rows.Close()
			return common.NewAPIError(400, "新密码不能与最近使用过的密码相同")
		}
	}
	_ = rows.Close()

	newHash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = a.db.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, newHash, now, userID)
	if err != nil {
		return err
	}
	_, _ = a.db.Exec(`INSERT INTO password_history(user_id, password_hash, created_at) VALUES(?, ?, ?)`, userID, newHash, now)
	_, _ = a.db.Exec(`DELETE FROM password_history WHERE user_id = ? AND id NOT IN (
		SELECT id FROM password_history WHERE user_id = ? ORDER BY id DESC LIMIT 10)`, userID, userID)
	return nil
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

func (a *AuthStore) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := common.ClientIP(r)
		if ok, _ := a.globalLimit.Allow(ip); !ok {
			common.WriteJSON(w, http.StatusTooManyRequests, common.Result{OK: false, Error: "请求过于频繁"})
			return
		}
		cookie, err := r.Cookie(common.SessionCookieName)
		if err != nil || cookie.Value == "" {
			common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
			return
		}
		ctx, err := a.Authenticate(cookie.Value, r)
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
		next.ServeHTTP(w, common.WithAuthContext(r, ctx))
	}
}

func writeAuthError(w http.ResponseWriter, a *AuthStore, actor, action, ip string, err error) {
	status := http.StatusInternalServerError
	msg := err.Error()
	var ae *common.ApiError
	if errors.As(err, &ae) {
		status, msg = ae.Status, ae.Msg
	}
	a.Audit.Log(actor, action, "/api/auth", status, msg, ip)
	common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
}

func (a *AuthStore) HandleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	initialized, err := a.Initialized()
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
	ip := common.ClientIP(r)
	if !common.IsAllowedSetupIP(ip) {
		common.WriteJSON(w, http.StatusForbidden, common.Result{OK: false, Error: "仅允许本机或授权 IP 初始化"})
		return
	}
	var body struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	user, token, csrf, err := a.Setup(body.Username, body.Password, body.ConfirmPassword)
	if err != nil {
		status := http.StatusInternalServerError
		msg := err.Error()
		var ae *common.ApiError
		if errors.As(err, &ae) {
			status, msg = ae.Status, ae.Msg
		}
		a.Audit.Log(fmt.Sprintf("setup:%s", body.Username), "setup", "/api/auth/setup", status, msg, ip)
		common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
		return
	}
	writeSessionCookie(w, token, common.IsSecureRequest(r), int(a.sessionIdle.Seconds()))
	a.Audit.Log(fmt.Sprintf("%d:%s", user.ID, user.Username), "setup", "/api/auth/setup", 200, "", ip)
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: accountPayload(user, csrf)})
}

func (a *AuthStore) HandleChallenge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ip := common.ClientIP(r)
	if ok, _ := a.challengeLimit.Allow(ip); !ok {
		common.WriteJSON(w, http.StatusTooManyRequests, common.Result{OK: false, Error: "请求过于频繁"})
		return
	}
	challenge, err := a.issueChallenge(ip, r.UserAgent())
	if err != nil {
		common.WriteJSON(w, http.StatusInternalServerError, common.Result{OK: false, Error: "服务异常"})
		return
	}
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: challenge})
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
		Username        string `json:"username"`
		Password        string `json:"password"`
		ChallengeID     string `json:"challengeId"`
		ChallengeAnswer string `json:"challengeAnswer"`
		TurnstileToken  string `json:"turnstileToken"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	ip := common.ClientIP(r)
	outcome, err := a.LoginWithContext(body.Username, body.Password, ip, r.UserAgent(),
		body.ChallengeID, body.ChallengeAnswer, body.TurnstileToken)
	if err != nil {
		status := http.StatusInternalServerError
		msg := err.Error()
		var ae *common.ApiError
		if errors.As(err, &ae) {
			status, msg = ae.Status, ae.Msg
		}
		a.Audit.Log(fmt.Sprintf("login:%s", body.Username), "login_fail", "/api/auth/login", status, msg, ip)
		if status == http.StatusLocked || status == http.StatusForbidden {
			common.NotifySecurity("login_blocked", "critical", map[string]any{
				"username": body.Username, "ip": ip, "reason": msg,
			})
		}
		common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
		return
	}
	if outcome.Risk != nil && len(outcome.Risk.Reasons) > 0 {
		a.Audit.Log(fmt.Sprintf("%d:%s", outcome.User.ID, outcome.User.Username), "login_risk", "/api/auth/login", 200,
			strings.Join(outcome.Risk.Reasons, "; ")+" | score="+fmt.Sprint(outcome.Risk.Score), ip)
	}
	if outcome.Stage != "authenticated" {
		data := map[string]any{"stage": outcome.Stage, "ticket": outcome.Ticket}
		if outcome.Stage == "mfa_enroll" {
			data["secret"] = outcome.EnrollSecret
			data["otpauthUri"] = outcome.EnrollURI
			data["recoveryCodes"] = outcome.RecoveryCodes
		}
		common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: data})
		return
	}
	writeSessionCookie(w, outcome.Token, common.IsSecureRequest(r), int(a.sessionIdle.Seconds()))
	a.Audit.Log(fmt.Sprintf("%d:%s", outcome.User.ID, outcome.User.Username), "login", "/api/auth/login", 200, "", ip)
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: accountPayload(outcome.User, outcome.CSRF)})
}

func (a *AuthStore) HandleMFAVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	var body struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	ip := common.ClientIP(r)
	if ok, _ := a.globalLimit.Allow(ip); !ok {
		common.WriteJSON(w, http.StatusTooManyRequests, common.Result{OK: false, Error: "请求过于频繁"})
		return
	}
	device := common.DeviceFingerprint(r)
	userID, _, _, err := a.readTicket(body.Ticket, "mfa_verify", ip, device)
	if err != nil {
		writeAuthError(w, a, "mfa", "mfa_fail", ip, err)
		return
	}
	var u User
	var enc, recovery, lastCounterStr string
	var lastCounter int64
	err = a.db.QueryRow(`SELECT u.id, u.username, u.role, u.created_at, m.secret_enc, m.recovery_hashes, m.last_counter
		FROM mfa m JOIN users u ON u.id = m.user_id WHERE m.user_id = ? AND m.enabled = 1`, userID).
		Scan(&u.ID, &u.Username, &u.Role, &u.CreatedAt, &enc, &recovery, &lastCounterStr)
	if err != nil {
		writeAuthError(w, a, "mfa", "mfa_fail", ip, common.NewAPIError(401, "未启用两步验证"))
		return
	}
	_, _ = fmt.Sscanf(lastCounterStr, "%d", &lastCounter)
	secret, err := a.decryptSecret(enc)
	if err != nil {
		writeAuthError(w, a, "mfa", "mfa_fail", ip, common.NewAPIError(401, "验证失败"))
		return
	}
	usedRecovery := false
	newCounter, ok := verifyTOTP(secret, body.Code, lastCounter)
	if !ok {
		updated, consumed := consumeRecoveryCode(recovery, body.Code)
		if !consumed {
			writeAuthError(w, a, "mfa", "mfa_fail", ip, common.NewAPIError(401, "验证码不正确"))
			return
		}
		usedRecovery = true
		_, _ = a.db.Exec(`UPDATE mfa SET recovery_hashes = ? WHERE user_id = ?`, updated, userID)
	} else {
		_, _ = a.db.Exec(`UPDATE mfa SET last_counter = ? WHERE user_id = ?`, newCounter, userID)
	}
	a.deleteTicket(body.Ticket)
	token, csrf, err := a.newSession(userID, ip, device)
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", u.ID, u.Username), "mfa_fail", ip, err)
		return
	}
	writeSessionCookie(w, token, common.IsSecureRequest(r), int(a.sessionIdle.Seconds()))
	action := "mfa_verify"
	if usedRecovery {
		action = "mfa_recovery"
		common.NotifySecurity("mfa_recovery_used", "warning", map[string]any{"user_id": userID, "ip": ip})
	}
	a.Audit.Log(fmt.Sprintf("%d:%s", u.ID, u.Username), action, "/api/auth/mfa/verify", 200, "", ip)
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: accountPayload(&u, csrf)})
}

func (a *AuthStore) HandleMFAEnroll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	var body struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	ip := common.ClientIP(r)
	if ok, _ := a.globalLimit.Allow(ip); !ok {
		common.WriteJSON(w, http.StatusTooManyRequests, common.Result{OK: false, Error: "请求过于频繁"})
		return
	}
	device := common.DeviceFingerprint(r)
	userID, enc, recoveryJSON, err := a.readTicket(body.Ticket, "mfa_enroll", ip, device)
	if err != nil {
		writeAuthError(w, a, "mfa", "mfa_enroll_fail", ip, err)
		return
	}
	secret, err := a.decryptSecret(enc)
	if err != nil {
		writeAuthError(w, a, "mfa", "mfa_enroll_fail", ip, common.NewAPIError(400, "注册信息无效"))
		return
	}
	_, ok := verifyTOTP(secret, body.Code, 0)
	if !ok {
		writeAuthError(w, a, "mfa", "mfa_enroll_fail", ip, common.NewAPIError(400, "验证码不正确"))
		return
	}
	_, err = a.db.Exec(`INSERT INTO mfa(user_id, secret_enc, enabled, last_counter, recovery_hashes, created_at)
		VALUES(?, ?, 1, 0, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET secret_enc=excluded.secret_enc, enabled=1,
			last_counter=0, recovery_hashes=excluded.recovery_hashes`,
		userID, enc, recoveryJSON, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		writeAuthError(w, a, "mfa", "mfa_enroll_fail", ip, err)
		return
	}
	a.deleteTicket(body.Ticket)
	var u User
	if err := a.db.QueryRow(`SELECT id, username, role, created_at FROM users WHERE id = ?`, userID).
		Scan(&u.ID, &u.Username, &u.Role, &u.CreatedAt); err != nil {
		writeAuthError(w, a, "mfa", "mfa_enroll_fail", ip, err)
		return
	}
	token, csrf, err := a.newSession(userID, ip, device)
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", u.ID, u.Username), "mfa_enroll_fail", ip, err)
		return
	}
	writeSessionCookie(w, token, common.IsSecureRequest(r), int(a.sessionIdle.Seconds()))
	a.Audit.Log(fmt.Sprintf("%d:%s", u.ID, u.Username), "mfa_enroll", "/api/auth/mfa/enroll", 200, "", ip)
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: accountPayload(&u, csrf)})
}

func (a *AuthStore) HandleMFAStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ctx, ok := common.ContextFromRequest(r)
	if !ok {
		common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
		return
	}
	var enabled int
	var recoveryJSON string
	err := a.db.QueryRow(`SELECT enabled, recovery_hashes FROM mfa WHERE user_id = ?`, ctx.UserID).Scan(&enabled, &recoveryJSON)
	if errors.Is(err, sql.ErrNoRows) {
		common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"enabled": false, "recoveryRemaining": 0}})
		return
	}
	if err != nil {
		common.WriteJSON(w, http.StatusInternalServerError, common.Result{OK: false, Error: "服务异常"})
		return
	}
	var hashes []string
	_ = json.Unmarshal([]byte(recoveryJSON), &hashes)
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{
		"enabled": enabled == 1, "recoveryRemaining": len(hashes),
	}})
}

func (a *AuthStore) HandleMFASetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ctx, ok := common.ContextFromRequest(r)
	if !ok {
		common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
		return
	}
	secret, err := generateTOTPSecret()
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_setup_fail", common.ClientIP(r), err)
		return
	}
	enc, err := a.encryptSecret(secret)
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_setup_fail", common.ClientIP(r), err)
		return
	}
	codes, hashes, err := generateRecoveryCodes()
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_setup_fail", common.ClientIP(r), err)
		return
	}
	hashesJSON, _ := json.Marshal(hashes)
	_, err = a.db.Exec(`INSERT INTO mfa(user_id, secret_enc, enabled, last_counter, recovery_hashes, created_at)
		VALUES(?, ?, 0, 0, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET secret_enc=excluded.secret_enc, enabled=0, last_counter=0, recovery_hashes=excluded.recovery_hashes`,
		ctx.UserID, enc, string(hashesJSON), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_setup_fail", common.ClientIP(r), err)
		return
	}
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{
		"secret": secret, "otpauthUri": otpauthURI(ctx.Username, secret), "recoveryCodes": codes,
	}})
}

func (a *AuthStore) HandleMFAActivate(w http.ResponseWriter, r *http.Request) {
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
		Code string `json:"code"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	var enc string
	if err := a.db.QueryRow(`SELECT secret_enc FROM mfa WHERE user_id = ? AND enabled = 0`, ctx.UserID).Scan(&enc); err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_activate_fail", common.ClientIP(r),
			common.NewAPIError(400, "请先获取验证器密钥"))
		return
	}
	secret, err := a.decryptSecret(enc)
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_activate_fail", common.ClientIP(r), err)
		return
	}
	_, valid := verifyTOTP(secret, body.Code, 0)
	if !valid {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_activate_fail", common.ClientIP(r),
			common.NewAPIError(400, "验证码不正确"))
		return
	}
	_, _ = a.db.Exec(`UPDATE mfa SET enabled = 1, last_counter = 0 WHERE user_id = ?`, ctx.UserID)
	a.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_activate", "/api/auth/mfa/activate", 200, "", common.ClientIP(r))
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"ok": true}})
}

func (a *AuthStore) HandleMFADisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ctx, ok := common.ContextFromRequest(r)
	if !ok {
		common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
		return
	}
	if common.EnvBool("OS_MFA_REQUIRED") {
		common.WriteJSON(w, http.StatusForbidden, common.Result{OK: false, Error: "当前策略禁止关闭两步验证"})
		return
	}
	var body struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	var hash, enc, recovery string
	if err := a.db.QueryRow(`SELECT u.password_hash, m.secret_enc, m.recovery_hashes
		FROM users u JOIN mfa m ON m.user_id = u.id WHERE u.id = ? AND m.enabled = 1`, ctx.UserID).
		Scan(&hash, &enc, &recovery); err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_disable_fail", common.ClientIP(r),
			common.NewAPIError(400, "未启用两步验证"))
		return
	}
	if !verifyPassword(hash, body.Password) {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_disable_fail", common.ClientIP(r),
			common.NewAPIError(400, "密码不正确"))
		return
	}
	secret, err := a.decryptSecret(enc)
	if err != nil {
		writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_disable_fail", common.ClientIP(r), err)
		return
	}
	if _, valid := verifyTOTP(secret, body.Code, 0); !valid {
		if _, consumed := consumeRecoveryCode(recovery, body.Code); !consumed {
			writeAuthError(w, a, fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_disable_fail", common.ClientIP(r),
				common.NewAPIError(400, "验证码不正确"))
			return
		}
	}
	_, _ = a.db.Exec(`DELETE FROM mfa WHERE user_id = ?`, ctx.UserID)
	a.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "mfa_disable", "/api/auth/mfa/disable", 200, "", common.ClientIP(r))
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"ok": true}})
}

func (a *AuthStore) HandleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	ctx, ok := common.ContextFromRequest(r)
	if !ok {
		common.WriteJSON(w, http.StatusUnauthorized, common.Result{OK: false, Error: "未登录"})
		return
	}
	rows, err := a.db.Query(`SELECT id, ip, ua, created_at, last_seen_at FROM sessions
		WHERE user_id = ? AND revoked_at = '' ORDER BY last_seen_at DESC`, ctx.UserID)
	if err != nil {
		common.WriteJSON(w, http.StatusInternalServerError, common.Result{OK: false, Error: "服务异常"})
		return
	}
	defer rows.Close()
	list := make([]SessionInfo, 0)
	for rows.Next() {
		var s SessionInfo
		if rows.Scan(&s.ID, &s.IP, &s.UA, &s.CreatedAt, &s.LastSeen) == nil {
			s.Current = s.ID == ctx.SessionID
			list = append(list, s)
		}
	}
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: list})
}

func (a *AuthStore) HandleRevokeSessions(w http.ResponseWriter, r *http.Request) {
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
		SessionID string `json:"sessionId"`
		All       bool   `json:"all"`
	}
	if err := decodeAuthJSON(w, r, &body); err != nil {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: err.Error()})
		return
	}
	ip := common.ClientIP(r)
	if body.All {
		_ = a.RevokeAllSessions(ctx.UserID)
		a.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "sessions_revoke_all", "/api/auth/sessions/revoke", 200, "", ip)
	} else if body.SessionID != "" {
		var owner int64
		if err := a.db.QueryRow(`SELECT user_id FROM sessions WHERE id = ? AND revoked_at = ''`, body.SessionID).Scan(&owner); err != nil || owner != ctx.UserID {
			common.WriteJSON(w, http.StatusNotFound, common.Result{OK: false, Error: "会话不存在"})
			return
		}
		_ = a.Revoke(body.SessionID)
		a.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "sessions_revoke", "/api/auth/sessions/revoke", 200, body.SessionID, ip)
	} else {
		common.WriteJSON(w, 400, common.Result{OK: false, Error: "请指定会话"})
		return
	}
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"ok": true}})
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
		_ = a.Revoke(ctx.SessionID)
		a.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "logout", "/api/auth/logout", 200, "", common.ClientIP(r))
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
	if err := a.ChangePassword(ctx.UserID, body.OldPassword, body.NewPassword, body.ConfirmPassword); err != nil {
		status := http.StatusInternalServerError
		msg := err.Error()
		var ae *common.ApiError
		if errors.As(err, &ae) {
			status, msg = ae.Status, ae.Msg
		}
		a.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "password_fail", "/api/auth/password", status, msg, common.ClientIP(r))
		common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
		return
	}
	_ = a.RevokeOtherSessions(ctx.UserID, ctx.SessionID)
	a.Audit.Log(fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username), "password", "/api/auth/password", 200, "", common.ClientIP(r))
	common.WriteJSON(w, http.StatusOK, common.Result{OK: true, Data: map[string]any{"ok": true}})
}
