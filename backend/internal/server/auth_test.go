package server

import (
	"os-backend/internal/audit"
	"os-backend/internal/auth"
	"os-backend/internal/common"
	"os-backend/internal/fs"
)

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testPassword = "Admin#2026Secure!"

func newAuthTestServer(t *testing.T, setupToken string) (*Server, *httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	audit, err := audit.OpenAudit(filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = audit.Close() })
	auth, err := auth.OpenAuth(filepath.Join(dir, "auth.db"), setupToken, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = auth.Close() })
	srv := New(fs.NewFsService(root), auth, audit, nil, "")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, dir
}

func postJSON(t *testing.T, url string, payload any, headers map[string]string) *http.Response {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func cookieFrom(res *http.Response) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == common.SessionCookieName {
			return c
		}
	}
	return nil
}

func readResult(t *testing.T, res *http.Response) (int, map[string]any) {
	t.Helper()
	defer res.Body.Close()
	var out struct {
		OK    bool           `json:"ok"`
		Data  map[string]any `json:"data"`
		Error string         `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, map[string]any{
		"ok": out.OK, "data": out.Data, "error": out.Error,
	}
}

func TestAuthLifecycle(t *testing.T) {
	const setupKey = "setup-key-for-unit-test-123456"
	_, ts, _ := newAuthTestServer(t, setupKey)

	res, err := http.Get(ts.URL + "/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	code, status := readResult(t, res)
	if code != 200 || status["ok"] != true || status["data"].(map[string]any)["initialized"] != false {
		t.Fatalf("status: %d %+v", code, status)
	}

	res = postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword, "setupKey": "wrong",
	}, nil)
	if code, _ := readResult(t, res); code != 401 {
		t.Fatalf("wrong setup key: got %d", code)
	}

	res = postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword, "setupKey": setupKey,
	}, nil)
	defer res.Body.Close()
	code, setup := readResult(t, res)
	if code != 200 || setup["ok"] != true {
		t.Fatalf("setup failed: %d %+v", code, setup)
	}
	cookie := cookieFrom(res)
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Value == "" {
		t.Fatalf("bad session cookie: %+v", cookie)
	}

	res = postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin2", "password": testPassword, "confirmPassword": testPassword, "setupKey": setupKey,
	}, nil)
	if code, _ := readResult(t, res); code != 409 {
		t.Fatalf("second setup should be 409, got %d", code)
	}

	res, err = http.Get(ts.URL + "/api/fs/list?path=/")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 401 {
		t.Fatalf("unauthenticated fs/list should be 401, got %d", res.StatusCode)
	}
	if res.Header.Get("Access-Control-Allow-Origin") == "*" {
		t.Fatal("wildcard CORS still set")
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatal("missing CSP")
	}
	_ = res.Body.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/auth/me", nil)
	req.AddCookie(cookie)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	code, me := readResult(t, res)
	if code != 200 || me["ok"] != true {
		t.Fatalf("me failed: %d %+v", code, me)
	}
	csrf, _ := me["data"].(map[string]any)["csrfToken"].(string)
	if csrf == "" {
		t.Fatal("missing csrfToken")
	}

	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/fs/write", strings.NewReader(`{"path":"/hello.txt","content":"abc"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := readResult(t, res); code != 403 {
		t.Fatalf("write without CSRF/Origin should be 403, got %d", code)
	}

	res = postJSON(t, ts.URL+"/api/fs/write", map[string]any{"path": "/hello.txt", "content": "abc"}, map[string]string{
		"Origin":       ts.URL,
		"X-CSRF-Token": csrf,
		"Cookie":       cookie.Name + "=" + cookie.Value,
	})
	if code, written := readResult(t, res); code != 200 || written["ok"] != true {
		t.Fatalf("authorized write failed: %d %+v", code, written)
	}

	res = postJSON(t, ts.URL+"/api/auth/logout", map[string]any{}, map[string]string{
		"Origin":       ts.URL,
		"X-CSRF-Token": csrf,
		"Cookie":       cookie.Name + "=" + cookie.Value,
	})
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("logout failed: %d", code)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/auth/me", nil)
	req.AddCookie(cookie)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 401 {
		t.Fatalf("revoked session should be 401, got %d", res.StatusCode)
	}
	_ = res.Body.Close()
}

func TestLoginLockout(t *testing.T) {
	const setupKey = "setup-key-for-lockout-test-1234"
	_, ts, _ := newAuthTestServer(t, setupKey)

	res := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword, "setupKey": setupKey,
	}, nil)
	if code, _ := readResult(t, res); code != 200 {
		t.Fatalf("setup failed: %d", code)
	}

	for i := 0; i < 5; i++ {
		res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
			"username": "admin", "password": "WrongPassword#123",
		}, nil)
		if code, _ := readResult(t, res); code != 401 {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, code)
		}
	}
	res = postJSON(t, ts.URL+"/api/auth/login", map[string]any{
		"username": "admin", "password": testPassword,
	}, nil)
	if code, _ := readResult(t, res); code != 429 {
		t.Fatalf("expected 429 lockout, got %d", code)
	}
}
