package server

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"os-backend/internal/appmgr"
	"os-backend/internal/audit"
	"os-backend/internal/auth"
	"os-backend/internal/common"
	"os-backend/internal/envpack"
	"os-backend/internal/firewall"
	"os-backend/internal/fs"
	"os-backend/internal/system"
	"os-backend/internal/terminal"
)

type Server struct {
	Fs     *fs.FsService
	Auth   *auth.AuthStore
	Audit  *audit.AuditStore
	Fw     *firewall.FirewallService
	Env    *envpack.Service
	AppMgr *appmgr.Service
	Dist   string
}

func New(f *fs.FsService, a *auth.AuthStore, au *audit.AuditStore, fw *firewall.FirewallService, dist string, env ...*envpack.Service) *Server {
	if a != nil {
		a.Audit = au
	}
	var envSvc *envpack.Service
	if len(env) > 0 {
		envSvc = env[0]
	}
	return &Server{Fs: f, Auth: a, Audit: au, Fw: fw, Env: envSvc, Dist: dist}
}

// WithAppMgr attaches the application manager service to the server.
func (s *Server) WithAppMgr(svc *appmgr.Service) *Server {
	s.AppMgr = svc
	return s
}

func isAuditedAction(action string) bool {
	switch action {
	case "write", "mkdir", "touch", "rename", "copy", "move", "delete", "chmod", "upload", "download",
		"fw_create", "fw_update", "fw_delete", "fw_toggle", "fw_policy", "fw_rollback",
		"env_install", "env_uninstall", "env_start", "env_stop", "env_bundle_install", "env_config_write",
		"app_create", "app_update", "app_delete", "app_deploy", "app_rollback", "app_start", "app_stop", "app_webhook":
		return true
	default:
		return false
	}
}

func (s *Server) wrap(action string, fn common.Handler) http.HandlerFunc {
	var hook common.AuditHook
	if isAuditedAction(action) {
		hook = func(actor, act, target string, status int, msg, ip string) {
			s.Audit.Log(actor, act, target, status, msg, ip)
		}
	}
	return common.Wrap(action, fn, hook)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		common.WriteJSON(w, http.StatusNotFound, common.Result{OK: false, Error: "接口不存在"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		common.WriteJSON(w, http.StatusMethodNotAllowed, common.Result{OK: false, Error: "不支持的请求方法"})
		return
	}
	if s.Dist == "" {
		common.WriteJSON(w, http.StatusNotFound, common.Result{OK: false, Error: "接口不存在"})
		return
	}
	clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	target := filepath.Join(s.Dist, clean)
	if target != s.Dist && !strings.HasPrefix(target, s.Dist+string(os.PathSeparator)) {
		http.NotFound(w, r)
		return
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		http.ServeFile(w, r, target)
		return
	}
	index := filepath.Join(s.Dist, "index.html")
	if _, err := os.Stat(index); err == nil {
		http.ServeFile(w, r, index)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) protectedMux() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/fs/list", s.wrap("list", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.Fs.List(r.URL.Query().Get("path"))
	}))
	mux.HandleFunc("GET /api/fs/stat", s.wrap("stat", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.Fs.Stat(r.URL.Query().Get("path"))
	}))
	mux.HandleFunc("GET /api/fs/read", s.wrap("read", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.Fs.Read(r.URL.Query().Get("path"))
	}))
	mux.HandleFunc("GET /api/fs/search", s.wrap("search", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		return s.Fs.Search(q.Get("path"), q.Get("q"))
	}))
	mux.HandleFunc("GET /api/fs/download", func(w http.ResponseWriter, r *http.Request) {
		info, err := s.Fs.Download(r.URL.Query().Get("path"))
		if err != nil {
			status, msg := common.StatusOf(err)
			common.WriteJSON(w, status, common.Result{OK: false, Error: msg})
			return
		}
		f, err := os.Open(info.RealPath)
		if err != nil {
			common.WriteJSON(w, http.StatusNotFound, common.Result{OK: false, Error: err.Error()})
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(info.FileName))
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size, 10))
		actor := common.ClientIP(r)
		if ctx, ok := common.ContextFromRequest(r); ok {
			actor = fmt.Sprintf("%d:%s", ctx.UserID, ctx.Username)
		}
		s.Audit.Log(actor, "download", r.URL.RequestURI(), 200, "", common.ClientIP(r))
		http.ServeContent(w, r, info.FileName, time.Time{}, f)
	})

	mux.HandleFunc("POST /api/fs/write", s.wrap("write", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Write(body.Path, body.Content)
	}))
	mux.HandleFunc("POST /api/fs/mkdir", s.wrap("mkdir", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ParentPath string `json:"parentPath"`
			Name       string `json:"name"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Mkdir(body.ParentPath, body.Name)
	}))
	mux.HandleFunc("POST /api/fs/touch", s.wrap("touch", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ParentPath string `json:"parentPath"`
			Name       string `json:"name"`
			Content    string `json:"content"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Touch(body.ParentPath, body.Name, body.Content)
	}))
	mux.HandleFunc("POST /api/fs/rename", s.wrap("rename", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Path    string `json:"path"`
			NewName string `json:"newName"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Rename(body.Path, body.NewName)
	}))
	mux.HandleFunc("POST /api/fs/copy", s.wrap("copy", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Sources   []string `json:"sources"`
			TargetDir string   `json:"targetDir"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Copy(body.Sources, body.TargetDir)
	}))
	mux.HandleFunc("POST /api/fs/move", s.wrap("move", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Sources   []string `json:"sources"`
			TargetDir string   `json:"targetDir"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Move(body.Sources, body.TargetDir)
	}))
	mux.HandleFunc("POST /api/fs/delete", s.wrap("delete", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Paths []string `json:"paths"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Remove(body.Paths)
	}))
	mux.HandleFunc("POST /api/fs/chmod", s.wrap("chmod", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Chmod(body.Path, body.Mode)
	}))
	mux.HandleFunc("POST /api/fs/upload", s.wrap("upload", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ParentPath string          `json:"parentPath"`
			Files      []fs.UploadFile `json:"files"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		return s.Fs.Upload(body.ParentPath, body.Files)
	}))

	mux.HandleFunc("GET /api/terminal/ws", terminal.NewHandler(s.Audit).HandleWS)

	mux.HandleFunc("GET /api/auth/me", s.Auth.HandleMe)
	mux.HandleFunc("POST /api/auth/logout", s.Auth.HandleLogout)
	mux.HandleFunc("POST /api/auth/password", s.Auth.HandleChangePassword)
	mux.HandleFunc("GET /api/auth/mfa/status", s.Auth.HandleMFAStatus)
	mux.HandleFunc("POST /api/auth/mfa/setup", s.Auth.HandleMFASetup)
	mux.HandleFunc("POST /api/auth/mfa/activate", s.Auth.HandleMFAActivate)
	mux.HandleFunc("POST /api/auth/mfa/disable", s.Auth.HandleMFADisable)
	mux.HandleFunc("GET /api/auth/sessions", s.Auth.HandleSessions)
	mux.HandleFunc("POST /api/auth/sessions/revoke", s.Auth.HandleRevokeSessions)
	system.Register(mux, s.Fs, s.Env)
	if s.Env != nil {
		s.Env.RegisterRoutes(mux, s.wrap)
	}
	if s.AppMgr != nil {
		s.AppMgr.RegisterRoutes(mux, s.wrap)
	}
	s.Fw.RegisterRoutes(mux)
	mux.HandleFunc("/", s.handleStatic)

	return s.Auth.RequireAuth(mux.ServeHTTP)
}
func (s *Server) Handler() http.Handler {
	protected := s.protectedMux()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; font-src 'self'; script-src 'self'; connect-src 'self' ws: wss:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if common.IsSecureRequest(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		switch {
		case r.URL.Path == "/api/auth/status":
			s.Auth.HandleStatus(w, r)
		case r.URL.Path == "/api/auth/setup":
			s.Auth.HandleSetup(w, r)
		case r.URL.Path == "/api/auth/login":
			s.Auth.HandleLogin(w, r)
		case r.URL.Path == "/api/auth/challenge":
			s.Auth.HandleChallenge(w, r)
		case r.URL.Path == "/api/auth/mfa/verify":
			s.Auth.HandleMFAVerify(w, r)
		case r.URL.Path == "/api/auth/mfa/enroll":
			s.Auth.HandleMFAEnroll(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/"):
			protected.ServeHTTP(w, r)
		default:
			s.handleStatic(w, r)
		}
	})
}
