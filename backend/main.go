package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const maxBodyBytes = 15 << 20

type apiResult struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

type Server struct {
	fs    *FsService
	auth  *AuthStore
	audit *AuditStore
	fw    *FirewallService
	dist  string
}

type apiHandler func(http.ResponseWriter, *http.Request) (any, error)

func writeJSON(w http.ResponseWriter, status int, payload apiResult) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer body.Close()
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		return apiErr(400, "请求格式无效")
	}
	return nil
}

func isAuditedAction(action string) bool {
	switch action {
	case "write", "mkdir", "touch", "rename", "copy", "move", "delete", "chmod", "upload", "download",
		"fw_create", "fw_update", "fw_delete", "fw_toggle", "fw_policy", "fw_rollback":
		return true
	default:
		return false
	}
}

func (s *Server) wrap(action string, fn apiHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fn(w, r)
		status := http.StatusOK
		msg := ""
		if err != nil {
			status = http.StatusInternalServerError
			msg = err.Error()
			var ae *ApiError
			if errors.As(err, &ae) {
				status = ae.Status
				msg = ae.Msg
			} else if errors.Is(err, os.ErrNotExist) {
				status = http.StatusNotFound
			}
			writeJSON(w, status, apiResult{OK: false, Error: msg})
		} else {
			writeJSON(w, status, apiResult{OK: true, Data: data})
		}
		if isAuditedAction(action) {
			actor := clientIP(r)
			if ctx, ok := authFromRequest(r); ok {
				actor = fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username)
			}
			s.audit.Log(actor, action, r.URL.RequestURI(), status, msg, clientIP(r))
		}
	}
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, apiResult{OK: false, Error: "接口不存在"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSON(w, http.StatusMethodNotAllowed, apiResult{OK: false, Error: "不支持的请求方法"})
		return
	}
	if s.dist == "" {
		writeJSON(w, http.StatusNotFound, apiResult{OK: false, Error: "接口不存在"})
		return
	}
	clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	target := filepath.Join(s.dist, clean)
	if target != s.dist && !strings.HasPrefix(target, s.dist+string(os.PathSeparator)) {
		http.NotFound(w, r)
		return
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		http.ServeFile(w, r, target)
		return
	}
	index := filepath.Join(s.dist, "index.html")
	if _, err := os.Stat(index); err == nil {
		http.ServeFile(w, r, index)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) protectedMux() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/fs/list", s.wrap("list", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.fs.List(r.URL.Query().Get("path"))
	}))
	mux.HandleFunc("GET /api/fs/stat", s.wrap("stat", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.fs.Stat(r.URL.Query().Get("path"))
	}))
	mux.HandleFunc("GET /api/fs/read", s.wrap("read", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.fs.Read(r.URL.Query().Get("path"))
	}))
	mux.HandleFunc("GET /api/fs/search", s.wrap("search", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return s.fs.Search(q.Get("path"), q.Get("q"))
	}))
	mux.HandleFunc("GET /api/fs/download", func(w http.ResponseWriter, r *http.Request) {
		info, err := s.fs.Download(r.URL.Query().Get("path"))
		if err != nil {
			status := http.StatusInternalServerError
			msg := err.Error()
			var ae *ApiError
			if errors.As(err, &ae) {
				status = ae.Status
				msg = ae.Msg
			} else if errors.Is(err, os.ErrNotExist) {
				status = http.StatusNotFound
			}
			writeJSON(w, status, apiResult{OK: false, Error: msg})
			return
		}
		f, err := os.Open(info.RealPath)
		if err != nil {
			writeJSON(w, http.StatusNotFound, apiResult{OK: false, Error: err.Error()})
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(info.FileName))
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size, 10))
		actor := clientIP(r)
		if ctx, ok := authFromRequest(r); ok {
			actor = fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username)
		}
		s.audit.Log(actor, "download", r.URL.RequestURI(), 200, "", clientIP(r))
		http.ServeContent(w, r, info.FileName, time.Time{}, f)
	})

	mux.HandleFunc("POST /api/fs/write", s.wrap("write", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Write(body.Path, body.Content)
	}))
	mux.HandleFunc("POST /api/fs/mkdir", s.wrap("mkdir", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ParentPath string `json:"parentPath"`
			Name       string `json:"name"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Mkdir(body.ParentPath, body.Name)
	}))
	mux.HandleFunc("POST /api/fs/touch", s.wrap("touch", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ParentPath string `json:"parentPath"`
			Name       string `json:"name"`
			Content    string `json:"content"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Touch(body.ParentPath, body.Name, body.Content)
	}))
	mux.HandleFunc("POST /api/fs/rename", s.wrap("rename", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Path    string `json:"path"`
			NewName string `json:"newName"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Rename(body.Path, body.NewName)
	}))
	mux.HandleFunc("POST /api/fs/copy", s.wrap("copy", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Sources   []string `json:"sources"`
			TargetDir string   `json:"targetDir"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Copy(body.Sources, body.TargetDir)
	}))
	mux.HandleFunc("POST /api/fs/move", s.wrap("move", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Sources   []string `json:"sources"`
			TargetDir string   `json:"targetDir"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Move(body.Sources, body.TargetDir)
	}))
	mux.HandleFunc("POST /api/fs/delete", s.wrap("delete", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Paths []string `json:"paths"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Remove(body.Paths)
	}))
	mux.HandleFunc("POST /api/fs/chmod", s.wrap("chmod", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Chmod(body.Path, body.Mode)
	}))
	mux.HandleFunc("POST /api/fs/upload", s.wrap("upload", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ParentPath string       `json:"parentPath"`
			Files      []UploadFile `json:"files"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.fs.Upload(body.ParentPath, body.Files)
	}))

	mux.HandleFunc("GET /api/auth/me", s.handleMe)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("POST /api/auth/password", s.handleChangePassword)
	s.registerSystemAndTerminal(mux)
	s.fw.registerFirewall(mux)
	mux.HandleFunc("/", s.handleStatic)

	return s.requireAuth(mux.ServeHTTP)
}

func (s *Server) handler() http.Handler {
	protected := s.protectedMux()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; font-src 'self'; script-src 'self'; connect-src 'self' ws: wss:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if isSecureRequest(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		switch {
		case r.URL.Path == "/api/auth/status":
			s.handleAuthStatus(w, r)
		case r.URL.Path == "/api/auth/setup":
			s.handleSetup(w, r)
		case r.URL.Path == "/api/auth/login":
			s.handleLogin(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/"):
			protected.ServeHTTP(w, r)
		default:
			s.handleStatic(w, r)
		}
	})
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	dataDir := envOrDefault("OS_DATA_DIR", "data")
	root := strings.TrimSpace(os.Getenv("OS_ROOT"))
	if root == "" {
		root = filepath.Join(dataDir, "files")
	}
	if err := SeedLinuxRoot(root); err != nil {
		log.Fatalf("seed linux root: %v", err)
	}
	host := envOrDefault("HOST", "127.0.0.1")
	port := envOrDefault("PORT", "47391")
	dbPath := envOrDefault("OS_DB", filepath.Join(dataDir, "audit.db"))
	authDBPath := envOrDefault("OS_AUTH_DB", filepath.Join(dataDir, "auth.db"))
	setupToken := strings.TrimSpace(os.Getenv("OS_SETUP_TOKEN"))
	dist := filepath.Clean(envOrDefault("OS_DIST", filepath.Join("..", "frontend", "dist")))
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		dist = ""
	}

	audit, err := OpenAudit(dbPath)
	if err != nil {
		log.Fatalf("open audit db: %v", err)
	}
	defer audit.Close()

	auth, err := OpenAuth(authDBPath, setupToken, dataDir)
	if err != nil {
		log.Fatalf("open auth db: %v", err)
	}
	defer auth.Close()

	fw, err := NewFirewallService(root, dataDir, port)
	if err != nil {
		log.Fatalf("open firewall service: %v", err)
	}
	defer fw.Close()

	srv := &Server{fs: NewFsService(root), auth: auth, audit: audit, fw: fw, dist: dist}
	log.Printf("OS backend listening on http://%s:%s (root: %s)", host, port, root)
	log.Fatal(http.ListenAndServe(host+":"+port, srv.handler()))
}
