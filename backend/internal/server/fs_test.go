package server

import (
	"os-backend/internal/audit"
	"os-backend/internal/auth"
	"os-backend/internal/fs"
)

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

type apiResponse struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error string          `json:"error"`
}

var (
	testAuthCookie *http.Cookie
	testAuthCSRF   string
)

func setupTest(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "home/dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "home/dev/hello.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	audit, err := audit.OpenAudit(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { audit.Close() })
	auth, err := auth.OpenAuth(filepath.Join(t.TempDir(), "auth.db"), "test-setup-token-for-fs-tests-123456", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { auth.Close() })
	srv := New(fs.NewFsService(root), auth, audit, nil, "")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	setupRes := postJSON(t, ts.URL+"/api/auth/setup", map[string]any{
		"username": "admin", "password": testPassword, "confirmPassword": testPassword, "setupKey": "test-setup-token-for-fs-tests-123456",
	}, nil)
	defer setupRes.Body.Close()
	if setupRes.StatusCode != 200 {
		t.Fatalf("auth setup: %d", setupRes.StatusCode)
	}
	testAuthCookie = cookieFrom(setupRes)
	meReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/auth/me", nil)
	meReq.AddCookie(testAuthCookie)
	meRes, err := http.DefaultClient.Do(meReq)
	if err != nil {
		t.Fatal(err)
	}
	defer meRes.Body.Close()
	var me struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := json.NewDecoder(meRes.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	testAuthCSRF = me.Data.CSRFToken
	return ts, root
}

func attachTestAuth(t *testing.T, req *http.Request, ts *httptest.Server) {
	t.Helper()
	req.Header.Set("Origin", ts.URL)
	if testAuthCSRF != "" {
		req.Header.Set("X-CSRF-Token", testAuthCSRF)
	}
	if testAuthCookie != nil {
		req.AddCookie(testAuthCookie)
	}
}

func doGet(t *testing.T, ts *httptest.Server, endpoint string) (int, apiResponse) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	attachTestAuth(t, req, ts)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out apiResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, out
}

func doPost(t *testing.T, ts *httptest.Server, endpoint string, payload any) (int, apiResponse) {
	t.Helper()
	buf, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, ts.URL+endpoint, bytes.NewReader(buf))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	attachTestAuth(t, req, ts)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out apiResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, out
}

func TestFsAPI(t *testing.T) {
	ts, _ := setupTest(t)

	status, res := doGet(t, ts, "/api/fs/list?path=/home/dev")
	if status != 200 || !res.OK {
		t.Fatalf("list: %d %s", status, res.Error)
	}
	var listed fs.ListResponse
	if err := json.Unmarshal(res.Data, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Entries) != 1 || listed.Entries[0].Name != "hello.txt" {
		t.Fatalf("unexpected list: %+v", listed)
	}

	status, res = doGet(t, ts, "/api/fs/stat?path=/home/dev/hello.txt")
	if status != 200 {
		t.Fatalf("stat: %d %s", status, res.Error)
	}
	var entry fs.FileEntry
	if err := json.Unmarshal(res.Data, &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Type != "file" || entry.Size != 6 || entry.Ext != ".txt" {
		t.Fatalf("unexpected stat: %+v", entry)
	}

	status, res = doPost(t, ts, "/api/fs/mkdir", map[string]any{"parentPath": "/home/dev", "name": "docs"})
	if status != 200 {
		t.Fatalf("mkdir: %d %s", status, res.Error)
	}
	if status, res = doPost(t, ts, "/api/fs/mkdir", map[string]any{"parentPath": "/home/dev", "name": "docs"}); status != 409 {
		t.Fatalf("mkdir duplicate: %d", status)
	}

	status, res = doPost(t, ts, "/api/fs/touch", map[string]any{"parentPath": "/home/dev/docs", "name": "note.md", "content": "# note"})
	if status != 200 {
		t.Fatalf("touch: %d %s", status, res.Error)
	}

	status, res = doGet(t, ts, "/api/fs/read?path=/home/dev/hello.txt")
	if status != 200 {
		t.Fatalf("read: %d %s", status, res.Error)
	}
	var read fs.ReadResponse
	if err := json.Unmarshal(res.Data, &read); err != nil {
		t.Fatal(err)
	}
	if read.Content != "hello\n" {
		t.Fatalf("unexpected content: %q", read.Content)
	}

	status, res = doPost(t, ts, "/api/fs/write", map[string]any{"path": "/home/dev/docs/note.md", "content": "# updated"})
	if status != 200 {
		t.Fatalf("write: %d %s", status, res.Error)
	}

	status, res = doPost(t, ts, "/api/fs/rename", map[string]any{"path": "/home/dev/docs/note.md", "newName": "readme.md"})
	if status != 200 {
		t.Fatalf("rename: %d %s", status, res.Error)
	}

	status, res = doPost(t, ts, "/api/fs/copy", map[string]any{"sources": []string{"/home/dev/docs/readme.md"}, "targetDir": "/home/dev"})
	if status != 200 {
		t.Fatalf("copy: %d %s", status, res.Error)
	}
	status, res = doPost(t, ts, "/api/fs/copy", map[string]any{"sources": []string{"/home/dev/docs/readme.md"}, "targetDir": "/home/dev"})
	if status != 200 {
		t.Fatalf("copy 2: %d %s", status, res.Error)
	}
	var copied fs.EntriesResponse
	if err := json.Unmarshal(res.Data, &copied); err != nil {
		t.Fatal(err)
	}
	if len(copied.Entries) != 1 || copied.Entries[0].Name != "readme-副本.md" {
		t.Fatalf("unexpected copy name: %+v", copied)
	}

	status, res = doPost(t, ts, "/api/fs/move", map[string]any{"sources": []string{"/home/dev/readme-副本.md"}, "targetDir": "/home/dev/docs"})
	if status != 200 {
		t.Fatalf("move: %d %s", status, res.Error)
	}

	status, res = doPost(t, ts, "/api/fs/chmod", map[string]any{"path": "/home/dev/docs/readme.md", "mode": "600"})
	if status != 200 {
		t.Fatalf("chmod: %d %s", status, res.Error)
	}

	status, res = doGet(t, ts, "/api/fs/search?path=/home/dev&q=readme")
	if status != 200 {
		t.Fatalf("search: %d %s", status, res.Error)
	}
	var found fs.EntriesResponse
	if err := json.Unmarshal(res.Data, &found); err != nil {
		t.Fatal(err)
	}
	if len(found.Entries) < 1 {
		t.Fatal("search returned nothing")
	}

	payload := []byte("binary-\x00-data")
	status, res = doPost(t, ts, "/api/fs/upload", map[string]any{
		"parentPath": "/home/dev/docs",
		"files":      []fs.UploadFile{{Name: "blob.bin", ContentBase64: base64.StdEncoding.EncodeToString(payload)}},
	})
	if status != 200 {
		t.Fatalf("upload: %d %s", status, res.Error)
	}

	dlReq, err := http.NewRequest(http.MethodGet, ts.URL+"/api/fs/download?path="+url.QueryEscape("/home/dev/docs/blob.bin"), nil)
	if err != nil {
		t.Fatal(err)
	}
	attachTestAuth(t, dlReq, ts)
	dl, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatal(err)
	}
	defer dl.Body.Close()
	got, err := io.ReadAll(dl.Body)
	if err != nil {
		t.Fatal(err)
	}
	if dl.StatusCode != 200 || !bytes.Equal(got, payload) {
		t.Fatalf("download: %d %q", dl.StatusCode, got)
	}

	status, res = doPost(t, ts, "/api/fs/delete", map[string]any{"paths": []string{"/home/dev/docs/blob.bin"}})
	if status != 200 {
		t.Fatalf("delete: %d %s", status, res.Error)
	}
}

func TestFsSafety(t *testing.T) {
	ts, _ := setupTest(t)

	if status, _ := doPost(t, ts, "/api/fs/delete", map[string]any{"paths": []string{"/"}}); status != 403 {
		t.Fatalf("delete root: %d", status)
	}
	if status, _ := doPost(t, ts, "/api/fs/touch", map[string]any{"parentPath": "/home/dev", "name": "../escape"}); status != 400 {
		t.Fatalf("invalid name: %d", status)
	}
	if status, _ := doPost(t, ts, "/api/fs/chmod", map[string]any{"path": "/home/dev/hello.txt", "mode": "999"}); status != 400 {
		t.Fatalf("invalid mode: %d", status)
	}
	if status, _ := doGet(t, ts, "/api/fs/list?path=/nonexistent"); status != 404 {
		t.Fatalf("missing dir: %d", status)
	}
	if status, _ := doGet(t, ts, "/api/fs/read?path=/home/dev"); status != 400 {
		t.Fatalf("read dir: %d", status)
	}
}
