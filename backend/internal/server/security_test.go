package server

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testTOTP(t *testing.T, secret string) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(time.Now().Unix()/30))
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(buf)
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1000000)
}

func TestTrustedProxySetupProtection(t *testing.T) {
	_, ts, _ := newAuthTestServer(t)
	t.Setenv("OS_TRUSTED_PROXIES", "127.0.0.1/32")
	res := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword,
	}, map[string]string{"X-Forwarded-For": "127.0.0.1, 203.0.113.9"})
	if code, _ := readResult(t, res); code != 403 {
		t.Fatalf("spoofed loopback XFF must not allow setup, got %d", code)
	}
}

func TestBruteForceChallenge(t *testing.T) {
	_, ts, _ := newAuthTestServer(t)
	t.Setenv("OS_BOT_CHALLENGE_AFTER", "4")
	res := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword,
	}, nil)
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("setup failed: %d", code)
	}
	for i := 0; i < 4; i++ {
		res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
			"username": fmt.Sprintf("user%d", i), "password": "WrongPassword#123",
		}, nil)
		if code, _ := readResult(t, res); code != 401 {
			t.Fatalf("attempt %d expected 401, got %d", i+1, code)
		}
	}
	res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
		"username": "admin", "password": testPassword,
	}, nil)
	if code, _ := readResult(t, res); code != 428 {
		t.Fatalf("expected bot challenge 428, got %d", code)
	}
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/auth/challenge", nil)
	chRes, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, ch := readResult(t, chRes)
	data := ch["data"].(map[string]any)
	var a, b int
	if _, err := fmt.Sscanf(data["question"].(string), "%d + %d", &a, &b); err != nil {
		t.Fatalf("bad challenge question: %v", err)
	}
	res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
		"username": "admin", "password": testPassword,
		"challengeId": data["challengeId"], "challengeAnswer": fmt.Sprint(a + b),
	}, nil)
	if code, body := readResult(t, res); code != 200 || body["ok"] != true {
		t.Fatalf("challenge login failed: %d %+v", code, body)
	}
}

func TestMFAEnrollmentRequired(t *testing.T) {
	_, ts, _ := newAuthTestServer(t)
	t.Setenv("OS_MFA_REQUIRED", "1")
	res := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword,
	}, nil)
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("setup failed: %d", code)
	}
	res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
		"username": "admin", "password": testPassword,
	}, nil)
	code, body := readResult(t, res)
	if code != 200 {
		t.Fatalf("login failed: %d", code)
	}
	data := body["data"].(map[string]any)
	if data["stage"] != "mfa_enroll" || data["ticket"] == "" || data["secret"] == "" {
		t.Fatalf("unexpected mfa stage: %+v", data)
	}
	res = postJSON(t, ts.URL+"/api/auth/mfa/enroll", map[string]any{
		"ticket": data["ticket"], "code": "000000",
	}, nil)
	if code, _ := readResult(t, res); code != 400 {
		t.Fatalf("bad code should fail, got %d", code)
	}
	res = postJSON(t, ts.URL+"/api/auth/mfa/enroll", map[string]any{
		"ticket": data["ticket"], "code": testTOTP(t, data["secret"].(string)),
	}, nil)
	code, body = readResult(t, res)
	if code != 200 || body["ok"] != true {
		t.Fatalf("mfa enroll failed: %d %+v", code, body)
	}
}

func TestRiskyRegionRequiresMFA(t *testing.T) {
	dir := t.TempDir()
	geoPath := filepath.Join(dir, "geo.csv")
	writeGeo := func(content string) {
		if err := os.WriteFile(geoPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeGeo("127.0.0.0/8,中国,北京,39.9,116.4\n")
	t.Setenv("OS_GEO_MAP", geoPath)
	t.Setenv("OS_RISK_MODE", "enforce")

	_, ts, _ := newAuthTestServer(t)
	res := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword,
	}, nil)
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("setup failed: %d", code)
	}
	res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
		"username": "admin", "password": testPassword,
	}, nil)
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("baseline login failed: %d", code)
	}
	cookie := cookieFrom(res)
	meReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/auth/me", nil)
	meReq.AddCookie(cookie)
	meRes, err := http.DefaultClient.Do(meReq)
	if err != nil {
		t.Fatal(err)
	}
	_, me := readResult(t, meRes)
	csrf := me["data"].(map[string]any)["csrfToken"].(string)

	res = postJSON(t, ts.URL+"/api/auth/mfa/setup", map[string]any{}, map[string]string{
		"Origin": ts.URL, "X-CSRF-Token": csrf, "Cookie": cookie.Name + "=" + cookie.Value,
	})
	code, body := readResult(t, res)
	if code != 200 {
		t.Fatalf("mfa setup failed: %d", code)
	}
	secret := body["data"].(map[string]any)["secret"].(string)
	res = postJSON(t, ts.URL+"/api/auth/mfa/activate", map[string]any{"code": testTOTP(t, secret)}, map[string]string{
		"Origin": ts.URL, "X-CSRF-Token": csrf, "Cookie": cookie.Name + "=" + cookie.Value,
	})
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("mfa activate failed: %d", code)
	}

	writeGeo("127.0.0.0/8,中国,北京,39.9,116.4\n203.0.113.0/24,美国,纽约,40.7,-74.0\n")
	t.Setenv("OS_TRUSTED_PROXIES", "127.0.0.1/32")
	res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
		"username": "admin", "password": testPassword,
	}, map[string]string{"X-Forwarded-For": "203.0.113.5"})
	code, body = readResult(t, res)
	if code != 200 {
		t.Fatalf("risky login failed: %d %+v", code, body)
	}
	data := body["data"].(map[string]any)
	if data["stage"] != "mfa_verify" || data["ticket"] == "" {
		t.Fatalf("expected mfa_verify for new region, got %+v", data)
	}
	res = postJSON(t, ts.URL+"/api/auth/mfa/verify", map[string]any{
		"ticket": data["ticket"], "code": testTOTP(t, secret),
	}, map[string]string{"X-Forwarded-For": "203.0.113.5"})
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("mfa verify failed: %d", code)
	}
}
