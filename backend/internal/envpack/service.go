package envpack

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"os-backend/internal/common"
	_ "modernc.org/sqlite"
)

type InstalledPackage struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Status      string `json:"status"`
	InstalledAt string `json:"installedAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type Job struct {
	ID        int64    `json:"id"`
	PackageID string   `json:"packageId"`
	Action    string   `json:"action"`
	Status    string   `json:"status"`
	Progress  int      `json:"progress"`
	Message   string   `json:"message"`
	Logs      []string `json:"logs"`
	Error     string   `json:"error,omitempty"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

type Snapshot struct {
	Backend    string              `json:"backend"`
	Host       string              `json:"host"`
	Catalog    []Package           `json:"catalog"`
	Installed  []InstalledPackage  `json:"installed"`
	Jobs       []Job               `json:"jobs"`
	CoreBundle []string            `json:"coreBundle"`
}

type Service struct {
	mu       sync.Mutex
	db       *sql.DB
	root     string
	dataDir  string
	provider Provider
	rate     *common.RateLimiter
	busy     bool
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

func NewService(root, dataDir string) (*Service, error) {
	dbPath := common.EnvOrDefault("OS_ENV_DB", filepath.Join(dataDir, "envpack.db"))
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS installed_packages (
		id TEXT PRIMARY KEY,
		version TEXT NOT NULL,
		status TEXT NOT NULL,
		installed_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS env_jobs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		package_id TEXT NOT NULL,
		action TEXT NOT NULL,
		status TEXT NOT NULL,
		progress INTEGER NOT NULL DEFAULT 0,
		message TEXT NOT NULL DEFAULT '',
		logs TEXT NOT NULL DEFAULT '[]',
		error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, err
	}

	mode := common.EnvOrDefault("ENV_BACKEND", "auto")
	sshHost := strings.TrimSpace(os.Getenv("OS_SSH_HOST"))
	var provider Provider
	switch mode {
	case "simulate":
		provider = newSimulateProvider(root)
	case "ssh":
		provider, err = newSSHProvider(sshHost)
		if err != nil {
			db.Close()
			return nil, err
		}
	case "auto":
		if sshHost != "" {
			provider, err = newSSHProvider(sshHost)
			if err != nil {
				db.Close()
				return nil, err
			}
		} else {
			provider = newSimulateProvider(root)
		}
	default:
		db.Close()
		return nil, fmt.Errorf("不支持的 ENV_BACKEND: %s", mode)
	}

	s := &Service{
		db:       db,
		root:     root,
		dataDir:  dataDir,
		provider: provider,
		rate:     common.NewRateLimiter(60, time.Minute, time.Minute),
	}
	if provider.Name() == "simulate" {
		if err := s.syncPorts(); err != nil {
			provider.Close()
			db.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	if s.provider != nil {
		_ = s.provider.Close()
	}
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Service) Backend() string {
	if s.provider == nil {
		return "simulate"
	}
	return s.provider.Name()
}

func (s *Service) Host() string {
	if s.provider == nil {
		return ""
	}
	return s.provider.Host()
}

func (s *Service) installed() (map[string]InstalledPackage, error) {
	rows, err := s.db.Query(`SELECT id, version, status, installed_at, updated_at FROM installed_packages`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]InstalledPackage{}
	for rows.Next() {
		var p InstalledPackage
		if err := rows.Scan(&p.ID, &p.Version, &p.Status, &p.InstalledAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out[p.ID] = p
	}
	return out, rows.Err()
}

func (s *Service) jobs(limit int) ([]Job, error) {
	rows, err := s.db.Query(`SELECT id, package_id, action, status, progress, message, logs, error, created_at, updated_at FROM env_jobs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		var j Job
		var rawLogs string
		if err := rows.Scan(&j.ID, &j.PackageID, &j.Action, &j.Status, &j.Progress, &j.Message, &rawLogs, &j.Error, &j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(rawLogs), &j.Logs)
		if j.Logs == nil {
			j.Logs = []string{}
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Service) job(id int64) (Job, error) {
	var j Job
	var rawLogs string
	err := s.db.QueryRow(`SELECT id, package_id, action, status, progress, message, logs, error, created_at, updated_at FROM env_jobs WHERE id = ?`, id).
		Scan(&j.ID, &j.PackageID, &j.Action, &j.Status, &j.Progress, &j.Message, &rawLogs, &j.Error, &j.CreatedAt, &j.UpdatedAt)
	if err != nil {
		return Job{}, err
	}
	_ = json.Unmarshal([]byte(rawLogs), &j.Logs)
	if j.Logs == nil {
		j.Logs = []string{}
	}
	return j, nil
}

func (s *Service) Snapshot() (Snapshot, error) {
	installed, err := s.installed()
	if err != nil {
		return Snapshot{}, err
	}
	list := make([]InstalledPackage, 0, len(installed))
	for _, p := range installed {
		list = append(list, p)
	}
	jobs, err := s.jobs(20)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{
		Backend:    s.Backend(),
		Host:       s.Host(),
		Catalog:    Catalog(),
		Installed:  list,
		Jobs:       jobs,
		CoreBundle: CoreBundle(),
	}, nil
}

func (s *Service) Commands() map[string]string {
	installed, err := s.installed()
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, pkg := range Catalog() {
		if _, ok := installed[pkg.ID]; !ok || pkg.VersionOutput == "" {
			continue
		}
		for _, cmd := range pkg.Commands {
			if _, exists := out[cmd]; !exists {
				out[cmd] = pkg.VersionOutput
			}
		}
	}
	return out
}

func (s *Service) ServiceStates() map[string]string {
	installed, err := s.installed()
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, pkg := range Catalog() {
		inst, ok := installed[pkg.ID]
		if !ok {
			continue
		}
		out[pkg.ID] = inst.Status
		if pkg.ServiceName != "" {
			out[pkg.ServiceName] = inst.Status
		}
	}
	return out
}

func validAction(action string) bool {
	switch action {
	case "install", "uninstall", "start", "stop", "bundle":
		return true
	default:
		return false
	}
}

func (s *Service) Submit(pkgID, action string, keepData bool) (Job, error) {
	if !validAction(action) {
		return Job{}, common.NewAPIError(400, "不支持的操作")
	}
	var pkg Package
	if action != "bundle" {
		var ok bool
		pkg, ok = Get(pkgID)
		if !ok {
			return Job{}, common.NewAPIError(404, "组件不存在")
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return Job{}, common.NewAPIError(409, "已有任务执行中，请稍后重试")
	}
	installed, err := s.installed()
	if err != nil {
		return Job{}, err
	}
	if action == "install" {
		for _, dep := range pkg.DependsOn {
			if _, ok := installed[dep]; !ok {
				name := dep
				if d, found := Get(dep); found {
					name = d.Name
				}
				return Job{}, common.NewAPIError(422, "请先安装依赖: "+name)
			}
		}
		for _, conflict := range pkg.ConflictsWith {
			if _, ok := installed[conflict]; ok {
				name := conflict
				if c, found := Get(conflict); found {
					name = c.Name
				}
				return Job{}, common.NewAPIError(409, "与已安装组件冲突: "+name)
			}
		}
	} else if action == "start" || action == "stop" {
		if _, ok := installed[pkg.ID]; !ok {
			return Job{}, common.NewAPIError(409, "组件尚未安装")
		}
		if pkg.ServiceName == "" {
			return Job{}, common.NewAPIError(400, "该组件无后台服务")
		}
	} else if action == "uninstall" {
		if _, ok := installed[pkg.ID]; !ok {
			return Job{}, common.NewAPIError(409, "组件尚未安装")
		}
	}
	if action == "bundle" {
		for _, id := range CoreBundle() {
			p, ok := Get(id)
			if !ok {
				return Job{}, common.NewAPIError(500, "内置套件配置错误: "+id)
			}
			for _, conflict := range p.ConflictsWith {
				if _, exists := installed[conflict]; exists {
					return Job{}, common.NewAPIError(409, "内置套件与已安装组件冲突: "+conflict)
				}
			}
		}
	}

	now := nowRFC3339()
	initialLogs, _ := json.Marshal([]string{})
	res, err := s.db.Exec(`INSERT INTO env_jobs (package_id, action, status, progress, message, logs, error, created_at, updated_at)
		VALUES (?, ?, 'queued', 0, '等待执行', ?, '', ?, ?)`, pkgID, action, string(initialLogs), now, now)
	if err != nil {
		return Job{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Job{}, err
	}
	s.busy = true
	go s.runJob(id, pkgID, action, keepData)
	return s.job(id)
}

func (s *Service) updateJob(id int64, status string, progress int, message string, logs []string, errMsg string) {
	raw, _ := json.Marshal(logs)
	_, _ = s.db.Exec(`UPDATE env_jobs SET status = ?, progress = ?, message = ?, logs = ?, error = ?, updated_at = ? WHERE id = ?`,
		status, progress, message, string(raw), errMsg, nowRFC3339(), id)
}

func (s *Service) runJob(id int64, pkgID, action string, keepData bool) {
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	logs := []string{}
	appendLog := func(line string) {
		for _, part := range strings.Split(strings.TrimRight(line, "\n"), "\n") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				logs = append(logs, trimmed)
			}
		}
		if len(logs) > 200 {
			logs = logs[len(logs)-200:]
		}
		s.updateJob(id, "running", 30, logs[len(logs)-1], logs, "")
	}
	s.updateJob(id, "running", 5, "开始执行", logs, "")

	runOne := func(pkg Package, stepAction string) error {
		appendLog(fmt.Sprintf("==> %s %s (%s)", pkg.Name, pkg.Version, stepAction))
		if err := s.provider.Apply(ctx, pkg, stepAction, appendLog); err != nil {
			return err
		}
		status, err := s.provider.Status(ctx, pkg)
		if err != nil {
			return err
		}
		now := nowRFC3339()
		switch stepAction {
		case "install":
			if status == "not_installed" {
				status = "running"
			}
			_, err = s.db.Exec(`INSERT INTO installed_packages (id, version, status, installed_at, updated_at)
				VALUES (?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET version=excluded.version, status=excluded.status, updated_at=excluded.updated_at`,
				pkg.ID, pkg.Version, status, now, now)
		case "uninstall":
			if keepData && pkg.DataPath != "" {
				appendLog("已保留数据目录 " + pkg.DataPath)
			}
			_, err = s.db.Exec(`DELETE FROM installed_packages WHERE id = ?`, pkg.ID)
		case "start", "stop":
			_, err = s.db.Exec(`UPDATE installed_packages SET status = ?, updated_at = ? WHERE id = ?`, status, now, pkg.ID)
		}
		if err != nil {
			return err
		}
		if s.provider.Name() == "simulate" {
			_ = s.syncPorts()
		}
		return nil
	}

	var err error
	if action == "bundle" {
		ids := CoreBundle()
		for i, pkgID := range ids {
			pkg, ok := Get(pkgID)
			if !ok {
				err = fmt.Errorf("内置套件配置错误: %s", pkgID)
				break
			}
			s.updateJob(id, "running", 5+(i*90)/len(ids), "安装 "+pkg.Name, logs, "")
			if err = runOne(pkg, "install"); err != nil {
				break
			}
		}
	} else {
		pkg, ok := Get(pkgID)
		if !ok {
			err = fmt.Errorf("组件不存在: %s", pkgID)
		} else {
			err = runOne(pkg, action)
		}
	}

	if err != nil {
		appendLog("失败: " + err.Error())
		s.updateJob(id, "failed", 100, "执行失败", logs, err.Error())
		return
	}
	appendLog("任务完成")
	s.updateJob(id, "succeeded", 100, "执行成功", logs, "")
}

type portEntry struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Process  string `json:"process"`
	State    string `json:"state"`
	Exposed  bool   `json:"exposed"`
}

func (s *Service) syncPorts() error {
	installed, err := s.installed()
	if err != nil {
		return err
	}
	ports := []portEntry{
		{Port: 22, Protocol: "tcp", Address: "0.0.0.0", Process: "sshd", State: "LISTEN"},
		{Port: 80, Protocol: "tcp", Address: "0.0.0.0", Process: "nginx", State: "LISTEN"},
		{Port: 443, Protocol: "tcp", Address: "0.0.0.0", Process: "nginx", State: "LISTEN"},
		{Port: 47391, Protocol: "tcp", Address: "127.0.0.1", Process: "os-backend", State: "LISTEN"},
		{Port: 47392, Protocol: "tcp", Address: "0.0.0.0", Process: "node", State: "LISTEN"},
	}
	seen := map[int]bool{}
	for _, p := range ports {
		seen[p.Port] = true
	}
	for _, pkg := range Catalog() {
		inst, ok := installed[pkg.ID]
		if !ok || inst.Status == "stopped" || len(pkg.Ports) == 0 {
			continue
		}
		addr := "0.0.0.0"
		if pkg.Sensitive {
			addr = "127.0.0.1"
		}
		proc := pkg.ServiceName
		if proc == "" {
			proc = pkg.ID
		}
		for _, port := range pkg.Ports {
			if seen[port] {
				continue
			}
			seen[port] = true
			ports = append(ports, portEntry{Port: port, Protocol: "tcp", Address: addr, Process: proc, State: "LISTEN"})
		}
	}
	real, err := (&simulateProvider{root: s.root}).real("/etc/os-firewall/ports.json")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(real), 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ports, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(real, data, 0o640)
}

func requireAdmin(r *http.Request) *common.ApiError {
	ctx, ok := common.ContextFromRequest(r)
	if !ok || ctx.Role != "admin" {
		return common.NewAPIError(403, "仅管理员可执行开发环境变更")
	}
	return nil
}

func (s *Service) RegisterRoutes(mux *http.ServeMux, wrap func(string, common.Handler) http.HandlerFunc) {
	snapshot := wrap("env_status", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return s.Snapshot()
	})
	mux.HandleFunc("GET /api/env/status", snapshot)
	mux.HandleFunc("GET /api/env/jobs", wrap("env_jobs", func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		return s.jobs(30)
	}))
	mux.HandleFunc("GET /api/env/jobs/{id}", wrap("env_job", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			return nil, common.NewAPIError(400, "任务 ID 无效")
		}
		return s.job(id)
	}))

	submit := func(action string) common.Handler {
		return func(w http.ResponseWriter, r *http.Request) (any, error) {
			if ae := requireAdmin(r); ae != nil {
				return nil, ae
			}
			if ok, _ := s.rate.Allow(common.ClientIP(r)); !ok {
				return nil, common.NewAPIError(429, "操作过于频繁")
			}
			var body struct {
				Confirm  bool `json:"confirm"`
				KeepData bool `json:"keepData"`
			}
			if r.Body != nil && r.ContentLength != 0 {
				if err := common.DecodeJSON(w, r, &body); err != nil {
					return nil, err
				}
			}
			if action == "uninstall" && !body.Confirm {
				return nil, common.NewAPIError(422, "卸载需显式确认")
			}
			pkgID := r.PathValue("id")
			if action == "bundle" {
				pkgID = "core-bundle"
			}
			return s.Submit(pkgID, action, body.KeepData)
		}
	}
	mux.HandleFunc("POST /api/env/bundle/install", wrap("env_bundle_install", submit("bundle")))
	mux.HandleFunc("POST /api/env/packages/{id}/install", wrap("env_install", submit("install")))
	mux.HandleFunc("POST /api/env/packages/{id}/uninstall", wrap("env_uninstall", submit("uninstall")))
	mux.HandleFunc("POST /api/env/packages/{id}/start", wrap("env_start", submit("start")))
	mux.HandleFunc("POST /api/env/packages/{id}/stop", wrap("env_stop", submit("stop")))

	mux.HandleFunc("GET /api/env/packages/{id}/config", wrap("env_config_read", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		pkg, ok := Get(r.PathValue("id"))
		if !ok {
			return nil, common.NewAPIError(404, "组件不存在")
		}
		content, err := s.provider.Config(r.Context(), pkg)
		if err != nil {
			return nil, err
		}
		return map[string]string{"path": pkg.ConfigPath, "content": content}, nil
	}))
	mux.HandleFunc("POST /api/env/packages/{id}/config", wrap("env_config_write", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if ae := requireAdmin(r); ae != nil {
			return nil, ae
		}
		if ok, _ := s.rate.Allow(common.ClientIP(r)); !ok {
			return nil, common.NewAPIError(429, "操作过于频繁")
		}
		pkg, ok := Get(r.PathValue("id"))
		if !ok {
			return nil, common.NewAPIError(404, "组件不存在")
		}
		installed, err := s.installed()
		if err != nil {
			return nil, err
		}
		if _, ok := installed[pkg.ID]; !ok {
			return nil, common.NewAPIError(409, "组件尚未安装")
		}
		var body struct {
			Content string `json:"content"`
		}
		if err := common.DecodeJSON(w, r, &body); err != nil {
			return nil, err
		}
		if err := s.provider.SaveConfig(r.Context(), pkg, body.Content); err != nil {
			return nil, err
		}
		return map[string]string{"path": pkg.ConfigPath}, nil
	}))
}
