package auth

import (
	"crypto/rand"
	"encoding/json"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"os-backend/internal/common"
)

func (a *AuthStore) botMode() string {
	if strings.TrimSpace(os.Getenv("OS_TURNSTILE_SECRET")) != "" {
		return "turnstile"
	}
	return "puzzle"
}

func (a *AuthStore) challengeAnswerHash(answer, target string) string {
	return common.SHA256Hex(string(a.mfaKey) + "|" + target + "|" + answer)
}

func challengeTarget(ip, ua string) string {
	return ip + "|" + common.DeviceFingerprint(&http.Request{Header: http.Header{"User-Agent": []string{ua}}})
}

func (a *AuthStore) issueChallenge(ip, ua string) (map[string]any, error) {
	if a.botMode() == "turnstile" {
		return map[string]any{
			"provider": "turnstile",
			"siteKey":  strings.TrimSpace(os.Getenv("OS_TURNSTILE_SITE_KEY")),
		}, nil
	}
	x, err := rand.Int(rand.Reader, big.NewInt(9))
	if err != nil {
		return nil, err
	}
	y, err := rand.Int(rand.Reader, big.NewInt(9))
	if err != nil {
		return nil, err
	}
	aNum, bNum := int(x.Int64())+1, int(y.Int64())+1
	answer := strconv.Itoa(aNum + bNum)
	target := challengeTarget(ip, ua)
	id, err := randomToken(16)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	_, err = a.db.Exec(`INSERT INTO login_challenges(id, target, answer_hash, expires_at, used_at)
		VALUES(?, ?, ?, ?, '')`, id, target, a.challengeAnswerHash(answer, target), now.Add(3*time.Minute).Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"provider":    "puzzle",
		"challengeId": id,
		"question":    strconv.Itoa(aNum) + " + " + strconv.Itoa(bNum),
	}, nil
}

func (a *AuthStore) verifyChallenge(id, answer, ip, ua string) bool {
	if a.botMode() == "turnstile" {
		return a.verifyTurnstile(answer, ip)
	}
	if id == "" || answer == "" {
		return false
	}
	target := challengeTarget(ip, ua)
	var storedTarget, hash, expiresStr, usedAt string
	err := a.db.QueryRow(`SELECT target, answer_hash, expires_at, used_at FROM login_challenges WHERE id = ?`, id).
		Scan(&storedTarget, &hash, &expiresStr, &usedAt)
	if err != nil {
		return false
	}
	_, _ = a.db.Exec(`DELETE FROM login_challenges WHERE id = ?`, id)
	expires, err := time.Parse(time.RFC3339, expiresStr)
	if err != nil || usedAt != "" || time.Now().UTC().After(expires) || storedTarget != target {
		return false
	}
	return common.ConstantTimeEqualHex(hash, a.challengeAnswerHash(strings.TrimSpace(answer), target))
}

func (a *AuthStore) verifyTurnstile(token, ip string) bool {
	secret := strings.TrimSpace(os.Getenv("OS_TURNSTILE_SECRET"))
	if secret == "" || token == "" {
		return false
	}
	form := url.Values{}
	form.Set("secret", secret)
	form.Set("response", token)
	if ip != "" {
		form.Set("remoteip", ip)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.PostForm("https://challenges.cloudflare.com/turnstile/v0/siteverify", form)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var body struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return false
	}
	return body.Success
}

func (a *AuthStore) challengeRequired(ip, ua, username string) bool {
	threshold := common.EnvInt("OS_BOT_CHALLENGE_AFTER", 6)
	if threshold <= 0 {
		return false
	}
	return a.failureLimit.Count(failureKey(ip, ua)) >= threshold
}

func (a *AuthStore) purgeExpiredAuthRows() {
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = a.db.Exec(`DELETE FROM auth_tickets WHERE expires_at < ?`, now)
	_, _ = a.db.Exec(`DELETE FROM login_challenges WHERE expires_at < ?`, now)
}
