package appmgr

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"os-backend/internal/common"
	_ "modernc.org/sqlite"
)

type App struct {
	ID               string            `json:"id"`
	Title            string            `json:"title"`
	Runtime          string            `json:"runtime"`
	Kind             string            `json:"kind"`
	Environment      string            `json:"environment"`
	RootDir          string            `json:"rootDir"`
	Database         string            `json:"database"`
	Certificate      string            `json:"certificate"`
	CertFile         string            `json:"certFile"`
	KeyFile          string            `json:"keyFile"`
	Source           string            `json:"source"`
	BuildCommand     string            `json:"buildCommand"`
	StartCommand     string            `json:"startCommand"`
	RuntimeVersion   string            `json:"runtimeVersion"`
	JarPath          string            `json:"jarPath"`
	OutputDir        string            `json:"outputDir"`
	Dockerfile       string            `json:"dockerfile"`
	Port             int               `json:"port"`
	HealthPath       string            `json:"healthPath"`
	Domain           string            `json:"domain"`
	PathPrefix       string            `json:"pathPrefix"`
	HTTPS            bool              `json:"https"`
	WebSocket        bool              `json:"webSocket"`
	SPA              bool              `json:"spa"`
	EnvVars          map[string]string `json:"envVars"`
	Status           string            `json:"status"`
	CurrentReleaseID string            `json:"currentReleaseId"`
	CreatedAt        string            `json:"createdAt"`
	UpdatedAt        string            `json:"updatedAt"`
}

type AppInput struct {
	Title          string            `json:"title"`
	Runtime        string            `json:"runtime"`
	Kind           string            `json:"kind"`
	Environment    string            `json:"environment"`
	RootDir        string            `json:"rootDir"`
	Database       string            `json:"database"`
	Certificate    string            `json:"certificate"`
	CertFile       string            `json:"certFile"`
	KeyFile        string            `json:"keyFile"`
	Source         string            `json:"source"`
	BuildCommand   string            `json:"buildCommand"`
	StartCommand   string            `json:"startCommand"`
	RuntimeVersion string            `json:"runtimeVersion"`
	JarPath        string            `json:"jarPath"`
	OutputDir      string            `json:"outputDir"`
	Dockerfile     string            `json:"dockerfile"`
	Port           int               `json:"port"`
	HealthPath     string            `json:"healthPath"`
	Domain         string            `json:"domain"`
	PathPrefix     string            `json:"pathPrefix"`
	HTTPS          bool              `json:"https"`
	WebSocket      bool              `json:"webSocket"`
	SPA            bool              `json:"spa"`
	EnvVars        map[string]string `json:"envVars"`
}

type Release struct {
	ID        string `json:"id"`
	AppID     string `json:"appId"`
	Version   int    `json:"version"`
	Commit    string `json:"commit"`
	Image     string `json:"image"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
}

type Deployment struct {
	ID         string   `json:"id"`
	AppID      string   `json:"appId"`
	ReleaseID  string   `json:"releaseId"`
	Trigger    string   `json:"trigger"`
	Status     string   `json:"status"`
	Logs       []string `json:"logs"`
	Error      string   `json:"error"`
	CreatedAt  string   `json:"createdAt"`
	FinishedAt string   `json:"finishedAt"`
}

type ServiceStatus struct {
	Mode         string `json:"mode"`
	Host         string `json:"host"`
	AppCount     int    `json:"appCount"`
	RunningCount int    `json:"runningCount"`
	DeployCount  int    `json:"deployCount"`
	CanApply     bool   `json:"canApply"`
	UpdatedAt    string `json:"updatedAt"`
}

type Service struct {
	mu         sync.Mutex
	db         *sql.DB
	provider   Provider
	root       string
	dataDir    string
	secrets    *secretBox
	writeLimit *common.RateLimiter
	active     map[string]bool
	closed     bool
}

var (
	envKeyRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	buildCmdRe    = regexp.MustCompile(`^[a-zA-Z0-9 _./:=@+-]{0,256}$`)
	outputDirRe   = regexp.MustCompile(`^[a-zA-Z0-9_./-]{1,128}$`)
	healthPathRe  = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]{0,127}$`)
	sourceSafeRe     = regexp.MustCompile(`^https?://[a-zA-Z0-9._~:/?@#&=%+,-]+$|^git@[a-zA-Z0-9._-]+:[a-zA-Z0-9._~/-]+$|^/[a-zA-Z0-9._~/-]+$`)
	rootDirRe        = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]+$`)
	runtimeVersionRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,32}$`)
)

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

func randomID(prefix string) string {
	var b [6]byte
	_, _ = io.ReadFull(rand.Reader, b[:])
	return prefix + hex.EncodeToString(b[:])
}

type secretBox struct {
	aead cipher.AEAD
}

func newSecretBox(dataDir string) (*secretBox, error) {
	keyPath := common.EnvOrDefault("OS_APPMANAGER_KEY", filepath.Join(dataDir, "appmgr.key"))
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		return nil, err
	}
	var key []byte
	if raw, err := os.ReadFile(keyPath); err == nil {
		key, err = hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("密钥文件损坏")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, key); err != nil {
			return nil, err
		}
		if err := os.WriteFile(keyPath, []byte(hex.EncodeToString(key)), 0o600); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &secretBox{aead: aead}, nil
}

func (s *secretBox) encrypt(plain string) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (s *secretBox) decrypt(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	if len(raw) < s.aead.NonceSize() {
		return "", fmt.Errorf("密文无效")
	}
	nonce, data := raw[:s.aead.NonceSize()], raw[s.aead.NonceSize():]
	plain, err := s.aead.Open(nil, nonce, data, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func NewService(root, dataDir string) (*Service, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := common.EnvOrDefault("OS_APPMANAGER_DB", filepath.Join(dataDir, "apps.db"))
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := initSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	box, err := newSecretBox(dataDir)
	if err != nil {
		db.Close()
		return nil, err
	}
	provider, err := newProvider(root)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Service{
		db:         db,
		provider:   provider,
		root:       root,
		dataDir:    dataDir,
		secrets:    box,
		writeLimit: common.NewRateLimiter(30, time.Minute, time.Minute),
		active:     map[string]bool{},
	}, nil
}

func initSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS apps (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			runtime TEXT NOT NULL DEFAULT 'static',
			kind TEXT NOT NULL,
			environment TEXT NOT NULL DEFAULT 'prod',
			root_dir TEXT NOT NULL DEFAULT '',
			database TEXT NOT NULL DEFAULT 'none',
			certificate TEXT NOT NULL DEFAULT 'none',
			cert_file TEXT NOT NULL DEFAULT '',
			key_file TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			build_command TEXT NOT NULL DEFAULT '',
			start_command TEXT NOT NULL DEFAULT '',
			runtime_version TEXT NOT NULL DEFAULT '',
			jar_path TEXT NOT NULL DEFAULT '',
			output_dir TEXT NOT NULL DEFAULT 'dist',
			dockerfile TEXT NOT NULL DEFAULT 'Dockerfile',
			port INTEGER NOT NULL DEFAULT 3000,
			health_path TEXT NOT NULL DEFAULT '/health',
			domain TEXT NOT NULL DEFAULT '',
			path_prefix TEXT NOT NULL DEFAULT '/',
			https INTEGER NOT NULL DEFAULT 0,
			websocket INTEGER NOT NULL DEFAULT 0,
			spa INTEGER NOT NULL DEFAULT 1,
			env_vars TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'stopped',
			current_release_id TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS releases (
			id TEXT PRIMARY KEY,
			app_id TEXT NOT NULL,
			version INTEGER NOT NULL,
			commit_hash TEXT NOT NULL DEFAULT '',
			image TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS deployments (
			id TEXT PRIMARY KEY,
			app_id TEXT NOT NULL,
			release_id TEXT NOT NULL,
			trigger TEXT NOT NULL,
			status TEXT NOT NULL,
			logs TEXT NOT NULL DEFAULT '[]',
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			finished_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_releases_app ON releases(app_id, version DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_deployments_app ON deployments(app_id, created_at DESC)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	return ensureColumns(db, map[string]string{
		"runtime":          "TEXT NOT NULL DEFAULT 'static'",
		"root_dir":         "TEXT NOT NULL DEFAULT ''",
		"database":         "TEXT NOT NULL DEFAULT 'none'",
		"certificate":      "TEXT NOT NULL DEFAULT 'none'",
		"cert_file":        "TEXT NOT NULL DEFAULT ''",
		"key_file":         "TEXT NOT NULL DEFAULT ''",
		"start_command":    "TEXT NOT NULL DEFAULT ''",
		"runtime_version":  "TEXT NOT NULL DEFAULT ''",
		"jar_path":         "TEXT NOT NULL DEFAULT ''",
	})
}

func ensureColumns(db *sql.DB, columns map[string]string) error {
	rows, err := db.Query(`PRAGMA table_info(apps)`)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	rows.Close()
	for name, def := range columns {
		if !existing[name] {
			if _, err := db.Exec(`ALTER TABLE apps ADD COLUMN ` + name + ` ` + def); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	_ = s.provider.Close()
	return s.db.Close()
}

func (s *Service) Status() ServiceStatus {
	apps, _ := s.listAppsLocked(false)
	deployCount := 0
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM deployments`).Scan(&deployCount)
	running := 0
	for _, a := range apps {
		if a.Status == "running" {
			running++
		}
	}
	return ServiceStatus{
		Mode:         s.provider.Name(),
		Host:         s.provider.Host(),
		AppCount:     len(apps),
		RunningCount: running,
		DeployCount:  deployCount,
		CanApply:     true,
		UpdatedAt:    nowRFC3339(),
	}
}

func (s *Service) ListApps() ([]App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listAppsLocked(true)
}

const appColumns = `id, name, runtime, kind, environment, root_dir, database, certificate, cert_file, key_file,
	source, build_command, start_command, runtime_version, jar_path, output_dir, dockerfile, port, health_path,
	domain, path_prefix, https, websocket, spa, env_vars, status, current_release_id, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Service) scanApp(row rowScanner, decrypt bool) (App, error) {
	var a App
	var https, ws, spa int
	var envJSON string
	err := row.Scan(&a.ID, &a.Title, &a.Runtime, &a.Kind, &a.Environment, &a.RootDir, &a.Database,
		&a.Certificate, &a.CertFile, &a.KeyFile, &a.Source, &a.BuildCommand, &a.StartCommand,
		&a.RuntimeVersion, &a.JarPath, &a.OutputDir, &a.Dockerfile, &a.Port, &a.HealthPath,
		&a.Domain, &a.PathPrefix, &https, &ws, &spa, &envJSON, &a.Status, &a.CurrentReleaseID,
		&a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return a, err
	}
	a.HTTPS, a.WebSocket, a.SPA = https == 1, ws == 1, spa == 1
	enc := map[string]string{}
	_ = json.Unmarshal([]byte(envJSON), &enc)
	a.EnvVars = map[string]string{}
	for k, v := range enc {
		if decrypt {
			if plain, err := s.secrets.decrypt(v); err == nil {
				a.EnvVars[k] = plain
			}
		} else {
			a.EnvVars[k] = ""
		}
	}
	return a, nil
}

func (s *Service) listAppsLocked(decrypt bool) ([]App, error) {
	rows, err := s.db.Query(`SELECT ` + appColumns + ` FROM apps ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		a, err := s.scanApp(rows, decrypt)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Service) GetApp(id string) (App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	apps, err := s.listAppsLocked(true)
	if err != nil {
		return App{}, err
	}
	for _, a := range apps {
		if a.ID == id {
			return a, nil
		}
	}
	return App{}, common.NewAPIError(404, "应用不存在")
}

var supportedRuntimes = map[string]bool{
	"static": true, "nodejs": true, "java": true, "python": true, "go": true, "docker": true, "backend": true,
}

var supportedDatabases = map[string]bool{
	"none": true, "mysql": true, "postgres": true, "redis": true, "mongodb": true, "sqlite": true,
}

var supportedCertificates = map[string]bool{
	"none": true, "letsencrypt": true, "custom": true,
}

func validateInput(in AppInput, existing *App) (AppInput, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len([]rune(in.Title)) > 48 || strings.ContainsAny(in.Title, "\r\n\x00<>") {
		return in, common.NewAPIError(400, "标题不能为空且不超过 48 字符")
	}
	if !supportedRuntimes[in.Runtime] {
		if in.Kind == "static" {
			in.Runtime = "static"
		} else if in.Kind == "backend" {
			in.Runtime = "docker"
		} else {
			return in, common.NewAPIError(400, "请选择应用类型")
		}
	}
	in.Kind = "backend"
	if in.Runtime == "static" {
		in.Kind = "static"
		in.BuildCommand = ""
		in.StartCommand = ""
		in.EnvVars = map[string]string{}
	}
	if in.Environment != "prod" && in.Environment != "staging" {
		in.Environment = "prod"
	}
	in.RootDir = strings.TrimSpace(in.RootDir)
	if in.RootDir == "" || !rootDirRe.MatchString(in.RootDir) || strings.Contains(in.RootDir, "..") || strings.Contains(in.RootDir, "//") {
		return in, common.NewAPIError(400, "根目录不能为空且必须为有效的绝对路径")
	}
	if in.Database == "" {
		in.Database = "none"
	}
	if !supportedDatabases[in.Database] {
		return in, common.NewAPIError(400, "不支持的数据库类型")
	}
	if in.Certificate == "" {
		in.Certificate = "none"
	}
	if !supportedCertificates[in.Certificate] {
		return in, common.NewAPIError(400, "不支持的证书类型")
	}
	in.CertFile = strings.TrimSpace(in.CertFile)
	in.KeyFile = strings.TrimSpace(in.KeyFile)
	if in.Certificate == "letsencrypt" && strings.TrimSpace(in.Domain) == "" {
		return in, common.NewAPIError(400, "Let's Encrypt 证书需要绑定域名")
	}
	if in.Certificate == "custom" {
		if !rootDirRe.MatchString(in.CertFile) || !rootDirRe.MatchString(in.KeyFile) ||
			strings.Contains(in.CertFile, "..") || strings.Contains(in.KeyFile, "..") {
			return in, common.NewAPIError(400, "自有证书需填写有效的证书与私钥路径")
		}
	}
	in.HTTPS = in.Certificate != "none"
	in.Source = strings.TrimSpace(in.Source)
	if in.Source != "" && !sourceSafeRe.MatchString(in.Source) {
		return in, common.NewAPIError(400, "来源仅支持 http(s) Git 地址或虚拟文件系统绝对路径")
	}
	in.BuildCommand = strings.TrimSpace(in.BuildCommand)
	if in.BuildCommand != "" && !buildCmdRe.MatchString(in.BuildCommand) {
		return in, common.NewAPIError(400, "构建命令包含不允许的字符")
	}
	in.StartCommand = strings.TrimSpace(in.StartCommand)
	if in.StartCommand != "" && !buildCmdRe.MatchString(in.StartCommand) {
		return in, common.NewAPIError(400, "启动命令包含不允许的字符")
	}
	in.RuntimeVersion = strings.TrimSpace(in.RuntimeVersion)
	if in.RuntimeVersion != "" && !runtimeVersionRe.MatchString(in.RuntimeVersion) {
		return in, common.NewAPIError(400, "运行时版本格式无效")
	}
	in.JarPath = strings.TrimSpace(in.JarPath)
	if in.JarPath != "" && (!outputDirRe.MatchString(in.JarPath) || strings.Contains(in.JarPath, "..")) {
		return in, common.NewAPIError(400, "Jar 路径无效")
	}
	in.OutputDir = strings.TrimSpace(in.OutputDir)
	if in.OutputDir == "" {
		in.OutputDir = "dist"
	}
	if !outputDirRe.MatchString(in.OutputDir) || strings.Contains(in.OutputDir, "..") {
		return in, common.NewAPIError(400, "产物目录无效")
	}
	in.Dockerfile = strings.TrimSpace(in.Dockerfile)
	if in.Dockerfile == "" {
		in.Dockerfile = "Dockerfile"
	}
	if !outputDirRe.MatchString(in.Dockerfile) || strings.Contains(in.Dockerfile, "..") {
		return in, common.NewAPIError(400, "Dockerfile 路径无效")
	}
	if in.Kind == "backend" {
		if in.Port == 0 {
			in.Port = defaultPort(in.Runtime)
		}
		if err := ValidatePort(in.Port); err != nil {
			return in, common.NewAPIError(400, err.Error())
		}
	} else {
		in.Port = 0
	}
	in.HealthPath = strings.TrimSpace(in.HealthPath)
	if in.HealthPath == "" {
		in.HealthPath = "/health"
	}
	if !healthPathRe.MatchString(in.HealthPath) || strings.Contains(in.HealthPath, "..") {
		return in, common.NewAPIError(400, "健康检查路径无效")
	}
	in.Domain = strings.TrimSpace(in.Domain)
	if in.Domain != "" {
		if err := ValidateDomain(in.Domain); err != nil {
			return in, common.NewAPIError(400, err.Error())
		}
	}
	in.PathPrefix = strings.TrimSpace(in.PathPrefix)
	if in.PathPrefix == "" {
		in.PathPrefix = "/"
	}
	if err := ValidatePathPrefix(in.PathPrefix); err != nil {
		return in, common.NewAPIError(400, err.Error())
	}
	if in.EnvVars == nil {
		in.EnvVars = map[string]string{}
	}
	if in.Kind == "backend" && in.Database != "none" {
		if _, exists := in.EnvVars["DB_TYPE"]; !exists {
			in.EnvVars["DB_TYPE"] = in.Database
		}
	}
	if len(in.EnvVars) > 64 {
		return in, common.NewAPIError(400, "环境变量最多 64 项")
	}
	for k, v := range in.EnvVars {
		if !envKeyRe.MatchString(k) || len(v) > 1024 {
			return in, common.NewAPIError(400, "环境变量名称或长度无效")
		}
	}
	return in, nil
}

func defaultPort(runtime string) int {
	switch runtime {
	case "nodejs":
		return 3000
	case "java":
		return 8080
	case "python":
		return 8000
	case "go":
		return 8080
	default:
		return 3000
	}
}

func (s *Service) encryptEnv(env map[string]string) (string, error) {
	out := map[string]string{}
	for k, v := range env {
		enc, err := s.secrets.encrypt(v)
		if err != nil {
			return "", err
		}
		out[k] = enc
	}
	raw, err := json.Marshal(out)
	return string(raw), err
}

func (s *Service) CreateApp(in AppInput) (App, error) {
	in, err := validateInput(in, nil)
	if err != nil {
		return App{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	apps, err := s.listAppsLocked(false)
	if err != nil {
		return App{}, err
	}
	for _, a := range apps {
		if a.Domain != "" && a.Domain == in.Domain && a.PathPrefix == in.PathPrefix {
			return App{}, common.NewAPIError(409, "域名与路径已被其他应用占用")
		}
	}
	id := randomID("app-")
	envJSON, err := s.encryptEnv(in.EnvVars)
	if err != nil {
		return App{}, err
	}
	ts := nowRFC3339()
	_, err = s.db.Exec(`INSERT INTO apps (id, name, runtime, kind, environment, root_dir, database,
		certificate, cert_file, key_file, source, build_command, start_command, runtime_version, jar_path,
		output_dir, dockerfile, port, health_path, domain, path_prefix, https, websocket, spa, env_vars,
		status, current_release_id, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'stopped','',?,?)`,
		id, in.Title, in.Runtime, in.Kind, in.Environment, in.RootDir, in.Database,
		in.Certificate, in.CertFile, in.KeyFile, in.Source, in.BuildCommand, in.StartCommand,
		in.RuntimeVersion, in.JarPath, in.OutputDir, in.Dockerfile, in.Port, in.HealthPath,
		in.Domain, in.PathPrefix, boolInt(in.HTTPS), boolInt(in.WebSocket), boolInt(in.SPA), envJSON, ts, ts)
	if err != nil {
		return App{}, err
	}
	return s.getAppLocked(id)
}

func (s *Service) UpdateApp(id string, in AppInput) (App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.getAppLocked(id)
	if err != nil {
		return App{}, err
	}
	in, err = validateInput(in, &old)
	if err != nil {
		return App{}, err
	}
	apps, err := s.listAppsLocked(false)
	if err != nil {
		return App{}, err
	}
	for _, a := range apps {
		if a.ID != id && a.Domain != "" && a.Domain == in.Domain && a.PathPrefix == in.PathPrefix {
			return App{}, common.NewAPIError(409, "域名与路径已被其他应用占用")
		}
	}
	envJSON, err := s.encryptEnv(in.EnvVars)
	if err != nil {
		return App{}, err
	}
	_, err = s.db.Exec(`UPDATE apps SET name=?, runtime=?, kind=?, environment=?, root_dir=?, database=?,
		certificate=?, cert_file=?, key_file=?, source=?, build_command=?, start_command=?, runtime_version=?,
		jar_path=?, output_dir=?, dockerfile=?, port=?, health_path=?, domain=?, path_prefix=?, https=?,
		websocket=?, spa=?, env_vars=?, updated_at=? WHERE id=?`,
		in.Title, in.Runtime, in.Kind, in.Environment, in.RootDir, in.Database,
		in.Certificate, in.CertFile, in.KeyFile, in.Source, in.BuildCommand, in.StartCommand,
		in.RuntimeVersion, in.JarPath, in.OutputDir, in.Dockerfile, in.Port, in.HealthPath,
		in.Domain, in.PathPrefix, boolInt(in.HTTPS), boolInt(in.WebSocket), boolInt(in.SPA),
		envJSON, nowRFC3339(), id)
	if err != nil {
		return App{}, err
	}
	updated, err := s.getAppLocked(id)
	if err != nil {
		return App{}, err
	}
	if old.Status == "running" {
		if err := s.provider.ApplyConfig(updated, RenderNginxConfig(&updated)); err != nil {
			return App{}, err
		}
	}
	return updated, nil
}

func (s *Service) DeleteApp(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[id] {
		return common.NewAPIError(409, "应用正在部署，无法删除")
	}
	if _, err := s.getAppLocked(id); err != nil {
		return err
	}
	if err := s.provider.RemoveConfig(id); err != nil {
		return err
	}
	if err := s.provider.Purge(id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM deployments WHERE app_id=?`, id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM releases WHERE app_id=?`, id); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM apps WHERE id=?`, id)
	return err
}

func (s *Service) GetNginxConfig(id string) (string, error) {
	app, err := s.GetApp(id)
	if err != nil {
		return "", err
	}
	return RenderNginxConfig(&app), nil
}

func (s *Service) ListReleases(appID string) ([]Release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.getAppLocked(appID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id, app_id, version, commit_hash, image, status, created_at FROM releases WHERE app_id=? ORDER BY version DESC`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Release{}
	for rows.Next() {
		var r Release
		if err := rows.Scan(&r.ID, &r.AppID, &r.Version, &r.Commit, &r.Image, &r.Status, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) ListDeployments(appID string) ([]Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if appID != "" {
		if _, err := s.getAppLocked(appID); err != nil {
			return nil, err
		}
	}
	query := `SELECT id, app_id, release_id, trigger, status, logs, error, created_at, finished_at FROM deployments`
	args := []any{}
	if appID != "" {
		query += ` WHERE app_id=?`
		args = append(args, appID)
	}
	query += ` ORDER BY created_at DESC LIMIT 50`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Deployment{}
	for rows.Next() {
		var d Deployment
		var logsJSON string
		if err := rows.Scan(&d.ID, &d.AppID, &d.ReleaseID, &d.Trigger, &d.Status, &logsJSON, &d.Error, &d.CreatedAt, &d.FinishedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(logsJSON), &d.Logs)
		if d.Logs == nil {
			d.Logs = []string{}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Service) GetDeployment(id string) (Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var d Deployment
	var logsJSON string
	err := s.db.QueryRow(`SELECT id, app_id, release_id, trigger, status, logs, error, created_at, finished_at FROM deployments WHERE id=?`, id).
		Scan(&d.ID, &d.AppID, &d.ReleaseID, &d.Trigger, &d.Status, &logsJSON, &d.Error, &d.CreatedAt, &d.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return d, common.NewAPIError(404, "部署记录不存在")
	}
	if err != nil {
		return d, err
	}
	_ = json.Unmarshal([]byte(logsJSON), &d.Logs)
	if d.Logs == nil {
		d.Logs = []string{}
	}
	return d, nil
}

func (s *Service) Deploy(appID, trigger string) (Deployment, error) {
	app, err := s.GetApp(appID)
	if err != nil {
		return Deployment{}, err
	}
	if trigger == "" {
		trigger = "manual"
	}
	s.mu.Lock()
	if s.active[appID] {
		s.mu.Unlock()
		return Deployment{}, common.NewAPIError(409, "该应用正在部署")
	}
	s.active[appID] = true
	s.mu.Unlock()

	depID := randomID("dep-")
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.active, appID)
			s.mu.Unlock()
		}()
		_, _ = s.runDeploy(app, trigger, "", depID)
	}()
	return Deployment{ID: depID, AppID: appID, Status: "queued"}, nil
}

func (s *Service) Rollback(appID, releaseID string) (Deployment, error) {
	app, err := s.GetApp(appID)
	if err != nil {
		return Deployment{}, err
	}
	s.mu.Lock()
	if s.active[appID] {
		s.mu.Unlock()
		return Deployment{}, common.NewAPIError(409, "该应用正在部署")
	}
	var target Release
	err = s.db.QueryRow(`SELECT id, app_id, version, commit_hash, image, status, created_at FROM releases
		WHERE app_id=? AND id=? AND status='success'`, appID, releaseID).
		Scan(&target.ID, &target.AppID, &target.Version, &target.Commit, &target.Image, &target.Status, &target.CreatedAt)
	s.mu.Unlock()
	if errors.Is(err, sql.ErrNoRows) {
		return Deployment{}, common.NewAPIError(404, "目标版本不存在或尚未成功部署")
	}
	if err != nil {
		return Deployment{}, err
	}
	s.mu.Lock()
	s.active[appID] = true
	s.mu.Unlock()
	depID := randomID("dep-")
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.active, appID)
			s.mu.Unlock()
		}()
		_, _ = s.runDeploy(app, "rollback", target.ID, depID)
	}()
	return Deployment{ID: depID, AppID: appID, ReleaseID: target.ID, Status: "queued"}, nil
}

func (s *Service) runDeploy(app App, trigger, pinnedReleaseID, depID string) (Deployment, error) {
	s.mu.Lock()
	version := 1
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) + 1 FROM releases WHERE app_id=?`, app.ID).Scan(&version)
	prevRelease := app.CurrentReleaseID
	var commit, pinnedImage string
	if pinnedReleaseID != "" {
		_ = s.db.QueryRow(`SELECT commit_hash, image FROM releases WHERE id=?`, pinnedReleaseID).Scan(&commit, &pinnedImage)
	}
	image := "osapp/" + app.ID + ":v" + fmt.Sprintf("%d", version)
	if pinnedImage != "" {
		image = pinnedImage
	}
	release := Release{
		ID:        randomID("rel-"),
		AppID:     app.ID,
		Version:   version,
		Commit:    commit,
		Image:     image,
		Status:    "running",
		CreatedAt: nowRFC3339(),
	}
	dep := Deployment{
		ID:        depID,
		AppID:     app.ID,
		ReleaseID: release.ID,
		Trigger:   trigger,
		Status:    "running",
		Logs:      []string{},
		CreatedAt: nowRFC3339(),
	}
	_, err := s.db.Exec(`INSERT INTO releases (id, app_id, version, commit_hash, image, status, created_at) VALUES (?,?,?,?,?,?,?)`,
		release.ID, release.AppID, release.Version, release.Commit, release.Image, release.Status, release.CreatedAt)
	if err != nil {
		s.mu.Unlock()
		return dep, err
	}
	_, err = s.db.Exec(`INSERT INTO deployments (id, app_id, release_id, trigger, status, logs, error, created_at, finished_at)
		VALUES (?,?,?,?,'running','[]','',?, '')`, dep.ID, dep.AppID, dep.ReleaseID, dep.Trigger, dep.CreatedAt)
	if err != nil {
		s.mu.Unlock()
		return dep, err
	}
	_, err = s.db.Exec(`UPDATE apps SET status='deploying', updated_at=? WHERE id=?`, nowRFC3339(), app.ID)
	s.mu.Unlock()

	logs := []string{}
	appendLog := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		logs = append(logs, line)
		if len(logs) > 200 {
			logs = logs[len(logs)-200:]
		}
		raw, _ := json.Marshal(logs)
		s.mu.Lock()
		_, _ = s.db.Exec(`UPDATE deployments SET logs=? WHERE id=?`, string(raw), dep.ID)
		s.mu.Unlock()
	}

	var deployErr error
	appendLog(fmt.Sprintf("[%s] 开始部署 %s (%s)", trigger, app.Title, release.Image))
	if pinnedReleaseID != "" {
		deployErr = s.provider.Activate(app, release, appendLog)
	} else {
		deployErr = s.provider.Deploy(app, release, appendLog)
	}
	if deployErr == nil {
		appendLog("执行健康检查")
		deployErr = s.provider.HealthCheck(app)
	}
	if deployErr == nil {
		cfg := RenderNginxConfig(&app)
		if err := ValidateNginxConfig(cfg); err != nil {
			deployErr = err
		} else {
			appendLog("写入 Nginx 代理配置并重载")
			deployErr = s.provider.ApplyConfig(app, cfg)
		}
	}

	finish := nowRFC3339()
	if deployErr != nil {
		appendLog("部署失败: " + deployErr.Error())
		if prevRelease == "" {
			_ = s.provider.RemoveConfig(app.ID)
		}
	} else {
		appendLog("部署完成，流量已切换")
	}
	raw, _ := json.Marshal(logs)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.active, app.ID)
	if deployErr != nil {
		_, _ = s.db.Exec(`UPDATE releases SET status='failed' WHERE id=?`, release.ID)
		_, _ = s.db.Exec(`UPDATE apps SET status='failed', updated_at=? WHERE id=?`, finish, app.ID)
		_, _ = s.db.Exec(`UPDATE deployments SET status='failed', error=?, logs=?, finished_at=? WHERE id=?`,
			deployErr.Error(), string(raw), finish, dep.ID)
		dep.Status, dep.Error, dep.FinishedAt, dep.Logs = "failed", deployErr.Error(), finish, logs
		return dep, deployErr
	}
	_, _ = s.db.Exec(`UPDATE releases SET status='success' WHERE id=?`, release.ID)
	_, _ = s.db.Exec(`UPDATE apps SET status='running', current_release_id=?, updated_at=? WHERE id=?`, release.ID, finish, app.ID)
	_, _ = s.db.Exec(`UPDATE deployments SET status='success', logs=?, finished_at=? WHERE id=?`, string(raw), finish, dep.ID)
	dep.Status, dep.FinishedAt, dep.Logs = "success", finish, logs
	return dep, nil
}

func (s *Service) Stop(appID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	app, err := s.getAppLocked(appID)
	if err != nil {
		return err
	}
	if err := s.provider.Stop(&app, func(string) {}); err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE apps SET status='stopped', updated_at=? WHERE id=?`, nowRFC3339(), appID)
	return err
}

func (s *Service) Start(appID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	app, err := s.getAppLocked(appID)
	if err != nil {
		return err
	}
	if app.CurrentReleaseID == "" {
		return common.NewAPIError(400, "请先部署应用")
	}
	cfg := RenderNginxConfig(&app)
	if err := ValidateNginxConfig(cfg); err != nil {
		return err
	}
	if err := s.provider.ApplyConfig(app, cfg); err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE apps SET status='running', updated_at=? WHERE id=?`, nowRFC3339(), appID)
	return err
}

func (s *Service) getAppLocked(id string) (App, error) {
	a, err := s.scanApp(s.db.QueryRow(`SELECT `+appColumns+` FROM apps WHERE id=?`, id), true)
	if errors.Is(err, sql.ErrNoRows) {
		return a, common.NewAPIError(404, "应用不存在")
	}
	return a, err
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func sortedEnvPairs(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+env[k])
	}
	return out
}
