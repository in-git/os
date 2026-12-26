package server

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"os-backend/internal/audit"
	"os-backend/internal/auth"
	"os-backend/internal/envpack"
	"os-backend/internal/firewall"
	"os-backend/internal/fs"
	_ "modernc.org/sqlite"
)

func requestWithAuth(t *testing.T, method, endpoint, csrf string, cookie *http.Cookie, payload any) (int, string) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = strings.NewReader(string(data))
	}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		t.Fatal(err)
	}
	if parsed, err := url.Parse(endpoint); err == nil {
		req.Header.Set("Origin", parsed.Scheme+"://"+parsed.Host)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(raw)
}

func TestEnvPackHTTPLifecycle(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := fs.SeedLinuxRoot(root); err != nil {
		t.Fatal(err)
	}
	auditStore, err := audit.OpenAudit(filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = auditStore.Close() })
	authStore, err := auth.OpenAuth(filepath.Join(dir, "auth.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = authStore.Close() })
	t.Setenv("ENV_BACKEND", "simulate")
	t.Setenv("FIREWALL_BACKEND", "simulate")
	t.Setenv("OS_ENV_DB", filepath.Join(dir, "envpack.db"))
	envSvc, err := envpack.NewService(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = envSvc.Close() })
	fw, err := firewall.NewFirewallService(root, dir, "47391")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fw.Close() })

	srv := New(fs.NewFsService(root), authStore, auditStore, fw, "", envSvc)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	res := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword,
	}, nil)
	if code, _ := readResult(t, res); code != 200 {
		t.Fatal("setup failed")
	}
	cookie := cookieFrom(res)
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/auth/me", nil)
	req.AddCookie(cookie)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, me := readResult(t, res)
	csrf, _ := me["data"].(map[string]any)["csrfToken"].(string)
	if csrf == "" {
		t.Fatal("missing csrf")
	}

	waitInstalled := func(id string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			code, body := requestWithAuth(t, http.MethodGet, ts.URL+"/api/env/status", "", cookie, nil)
			if code == 200 {
				var out struct {
					OK   bool               `json:"ok"`
					Data envpack.Snapshot   `json:"data"`
				}
				_ = json.Unmarshal([]byte(body), &out)
				for _, p := range out.Data.Installed {
					if p.ID == id {
						return
					}
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("package %s was not installed in time", id)
	}
	waitUninstalled := func(id string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			code, body := requestWithAuth(t, http.MethodGet, ts.URL+"/api/env/status", "", cookie, nil)
			if code == 200 {
				var out struct {
					OK   bool             `json:"ok"`
					Data envpack.Snapshot `json:"data"`
				}
				_ = json.Unmarshal([]byte(body), &out)
				present := false
				for _, p := range out.Data.Installed {
					if p.ID == id {
						present = true
					}
				}
				if !present {
					return
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("package %s was not uninstalled in time", id)
	}

	code, body := requestWithAuth(t, http.MethodGet, ts.URL+"/api/env/status", "", cookie, nil)
	if code != 200 || !strings.Contains(body, `"backend":"simulate"`) || !strings.Contains(body, `"openjdk-21"`) {
		t.Fatalf("env status unexpected: %d %s", code, body)
	}

	code, body = requestWithAuth(t, http.MethodPost, ts.URL+"/api/env/packages/openjdk-21/install", csrf, cookie, map[string]any{})
	if code != 200 || !strings.Contains(body, `"queued"`) {
		t.Fatalf("install submit failed: %d %s", code, body)
	}
	waitInstalled("openjdk-21")

	code, body = requestWithAuth(t, http.MethodPost, ts.URL+"/api/terminal/exec", csrf, cookie, map[string]any{
		"command": "java -version", "cwd": "/home/dev",
	})
	if code != 200 || !strings.Contains(body, "openjdk 21") {
		t.Fatalf("terminal java -version failed: %d %s", code, body)
	}

	code, body = requestWithAuth(t, http.MethodPost, ts.URL+"/api/env/packages/mysql-8.4/install", csrf, cookie, map[string]any{})
	if code != 200 {
		t.Fatalf("mysql submit failed: %d %s", code, body)
	}
	waitInstalled("mysql-8.4")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		code, body = requestWithAuth(t, http.MethodGet, ts.URL+"/api/firewall/ports", "", cookie, nil)
		if code == 200 && strings.Contains(body, `"port":3306`) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !strings.Contains(body, `"port":3306`) {
		t.Fatalf("firewall should show mysql 3306: %d %s", code, body)
	}

	code, body = requestWithAuth(t, http.MethodGet, ts.URL+"/api/env/packages/mysql-8.4/config", "", cookie, nil)
	if code != 200 || !strings.Contains(body, "bind-address = 127.0.0.1") {
		t.Fatalf("config read failed: %d %s", code, body)
	}
	code, body = requestWithAuth(t, http.MethodPost, ts.URL+"/api/env/packages/mysql-8.4/config", csrf, cookie, map[string]any{
		"content": "bind-address = 127.0.0.1\nport = 3307\n",
	})
	if code != 200 {
		t.Fatalf("config write failed: %d %s", code, body)
	}

	code, body = requestWithAuth(t, http.MethodPost, ts.URL+"/api/env/packages/mysql-8.4/uninstall", csrf, cookie, map[string]any{})
	if code != 422 {
		t.Fatalf("uninstall without confirm should be 422, got %d %s", code, body)
	}
	code, body = requestWithAuth(t, http.MethodPost, ts.URL+"/api/env/packages/mysql-8.4/uninstall", csrf, cookie, map[string]any{
		"confirm": true, "keepData": true,
	})
	if code != 200 {
		t.Fatalf("uninstall failed: %d %s", code, body)
	}
	waitUninstalled("mysql-8.4")

	db, err := sql.Open("sqlite", filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT action FROM audit_logs WHERE action LIKE 'env_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	actions := map[string]bool{}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions[a] = true
	}
	for _, want := range []string{"env_install", "env_uninstall", "env_config_write"} {
		if !actions[want] {
			t.Fatalf("missing audit action %s, got %+v", want, actions)
		}
	}
}
