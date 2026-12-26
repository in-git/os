package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"os-backend/internal/common"
)

const totpStep = 30

func generateTOTPSecret() (string, error) {
	b, err := randomBytes(20)
	if err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

func totpAt(secret string, counter int64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", err
	}
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(counter))
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(buf)
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", code%1000000), nil
}

func verifyTOTP(secret, code string, lastCounter int64) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return lastCounter, false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return lastCounter, false
		}
	}
	now := time.Now().Unix() / totpStep
	for _, counter := range []int64{now, now - 1, now + 1} {
		if counter <= lastCounter {
			continue
		}
		want, err := totpAt(secret, counter)
		if err != nil {
			return lastCounter, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return counter, true
		}
	}
	return lastCounter, false
}

func generateRecoveryCodes() ([]string, []string, error) {
	codes := make([]string, 0, 8)
	hashes := make([]string, 0, 8)
	for i := 0; i < 8; i++ {
		b, err := randomBytes(6)
		if err != nil {
			return nil, nil, err
		}
		s := strings.ToUpper(hex.EncodeToString(b))
		code := s[:4] + "-" + s[4:8] + "-" + s[8:12]
		codes = append(codes, code)
		hashes = append(hashes, common.SHA256Hex(strings.ToUpper(strings.ReplaceAll(code, "-", ""))))
	}
	return codes, hashes, nil
}

func normalizeRecoveryCode(code string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
}

func consumeRecoveryCode(hashesJSON, code string) (string, bool) {
	var hashes []string
	if err := json.Unmarshal([]byte(hashesJSON), &hashes); err != nil {
		return "", false
	}
	want := common.SHA256Hex(normalizeRecoveryCode(code))
	remaining := make([]string, 0, len(hashes))
	found := false
	for _, h := range hashes {
		if !found && subtle.ConstantTimeCompare([]byte(h), []byte(want)) == 1 {
			found = true
			continue
		}
		remaining = append(remaining, h)
	}
	if !found {
		return "", false
	}
	out, err := json.Marshal(remaining)
	if err != nil {
		return "", false
	}
	return string(out), true
}

func (a *AuthStore) encryptSecret(plain string) (string, error) {
	block, err := aes.NewCipher(a.mfaKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce, err := randomBytes(gcm.NonceSize())
	if err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (a *AuthStore) decryptSecret(encoded string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(a.mfaKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("invalid secret")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func initMFAKey(db *sql.DB, tx *sql.Tx) ([]byte, error) {
	if envKey := strings.TrimSpace(os.Getenv("OS_MFA_MASTER_KEY")); envKey != "" {
		sum := sha256.Sum256([]byte(envKey))
		return sum[:], nil
	}
	query := func(q interface {
		QueryRow(string, ...any) *sql.Row
	}, sqlStr string, args ...any) (string, error) {
		var v string
		err := q.QueryRow(sqlStr, args...).Scan(&v)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return v, err
	}
	stored, err := query(tx, `SELECT value FROM meta WHERE key = 'mfa_key'`)
	if err != nil {
		return nil, err
	}
	if stored != "" {
		raw, err := hex.DecodeString(stored)
		if err == nil && len(raw) == 32 {
			return raw, nil
		}
	}
	raw, err := randomBytes(32)
	if err != nil {
		return nil, err
	}
	if err := setMeta(tx, "mfa_key", hex.EncodeToString(raw)); err != nil {
		return nil, err
	}
	return raw, nil
}

func otpauthURI(username, secret string) string {
	issuer := common.EnvOrDefault("OS_MFA_ISSUER", "OS")
	label := url.PathEscape(issuer + ":" + username)
	return fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=%d",
		label, secret, url.QueryEscape(issuer), totpStep)
}

func (a *AuthStore) mfaEnabled(userID int64) (bool, error) {
	var enabled int
	err := a.db.QueryRow(`SELECT enabled FROM mfa WHERE user_id = ?`, userID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return enabled == 1, err
}

func (a *AuthStore) mfaSecret(userID int64) (string, error) {
	var enc string
	err := a.db.QueryRow(`SELECT secret_enc FROM mfa WHERE user_id = ? AND enabled = 1`, userID).Scan(&enc)
	if err != nil {
		return "", err
	}
	return a.decryptSecret(enc)
}

func (a *AuthStore) issueTicket(userID int64, scope, ip, ua, secretEnc, recoveryJSON string) (string, error) {
	ticket, err := randomToken(32)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	_, err = a.db.Exec(`INSERT INTO auth_tickets(ticket_hash, user_id, scope, secret_enc, recovery_hashes, ip, ua, created_at, expires_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		common.SHA256Hex(ticket), userID, scope, secretEnc, recoveryJSON, ip, ua,
		now.Format(time.RFC3339), now.Add(5*time.Minute).Format(time.RFC3339))
	return ticket, err
}

func (a *AuthStore) readTicket(ticket, scope, ip, ua string) (int64, string, string, error) {
	var userID int64
	var storedScope, secretEnc, recoveryJSON, ticketIP, ticketUA, expiresStr string
	err := a.db.QueryRow(`SELECT user_id, scope, secret_enc, recovery_hashes, ip, ua, expires_at
		FROM auth_tickets WHERE ticket_hash = ?`, common.SHA256Hex(ticket)).
		Scan(&userID, &storedScope, &secretEnc, &recoveryJSON, &ticketIP, &ticketUA, &expiresStr)
	if err != nil {
		return 0, "", "", common.NewAPIError(401, "验证已过期，请重新登录")
	}
	expires, err := time.Parse(time.RFC3339, expiresStr)
	if err != nil || time.Now().UTC().After(expires) || storedScope != scope {
		return 0, "", "", common.NewAPIError(401, "验证已过期，请重新登录")
	}
	if ticketIP != ip || ticketUA != ua {
		return 0, "", "", common.NewAPIError(401, "验证环境已变化，请重新登录")
	}
	return userID, secretEnc, recoveryJSON, nil
}

func (a *AuthStore) deleteTicket(ticket string) {
	_, _ = a.db.Exec(`DELETE FROM auth_tickets WHERE ticket_hash = ?`, common.SHA256Hex(ticket))
}
