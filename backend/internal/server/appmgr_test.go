package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"os-backend/internal/appmgr"
	"os-backend/internal/audit"
	"os-backend/internal/auth"
	"os-backend/internal/fs"
)

func TestAppManagerRoutes(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "files")
	if err := os.MkdirAll(root, 0o750); err != nil {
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
	svc, err := appmgr.NewService(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	srv := New(fs.NewFsService(root), authStore, auditStore, nil, "").WithAppMgr(svc)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	res := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword,
	}, nil)
	code, setup := readResult(t, res)
	if code != 200 {
		t.Fatalf("setup failed: %d %+v", code, setup)
	}
	cookie := cookieFrom(res)
	csrf, _ := setup["data"].(map[string]any)["csrfToken"].(string)
	if cookie == nil || csrf == "" {
		t.Fatalf("missing cookie or csrf: %v %q", cookie, csrf)
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/appmgr/status", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := readResult(t, resp); code != 200 || body["ok"] != true {
		t.Fatalf("status route failed: %d %+v", code, body)
	}

	payload, _ := json.Marshal(map[string]any{
		"title": "示例站点", "runtime": "static", "rootDir": "/home/dev/projects/site",
		"database": "none", "domain": "demo.example.com", "spa": true,
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/appmgr/apps", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", ts.URL)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(cookie)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	code, created := readResult(t, resp)
	if code != 200 || created["ok"] != true {
		t.Fatalf("create app failed: %d %+v", code, created)
	}
	appID, _ := created["data"].(map[string]any)["id"].(string)
	if appID == "" {
		t.Fatal("missing app id")
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/appmgr/apps/"+appID+"/nginx", nil)
	req.AddCookie(cookie)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		OK   bool   `json:"ok"`
		Data string `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !out.OK || !strings.Contains(out.Data, "server_name demo.example.com;") {
		t.Fatalf("nginx config route failed: %d %+v", resp.StatusCode, out)
	}
}
