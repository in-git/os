package appmgr

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderNginxConfig(t *testing.T) {
	app := App{ID: "app-test1", Kind: "backend", Domain: "api.example.com", PathPrefix: "/", Port: 8080, HTTPS: true, WebSocket: true, SPA: true}
	cfg := RenderNginxConfig(&app)
	if err := ValidateNginxConfig(cfg); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for _, want := range []string{"listen 443 ssl http2", "server_name api.example.com", "proxy_pass http://osapp_app-test1", "proxy_set_header Upgrade", "Strict-Transport-Security"} {
		if !strings.Contains(cfg, want) {
			t.Fatalf("missing %q in config:\n%s", want, cfg)
		}
	}
	static := App{ID: "app-web", Kind: "static", Domain: "web.example.com", PathPrefix: "/", SPA: true}
	scfg := RenderNginxConfig(&static)
	if !strings.Contains(scfg, "try_files $uri $uri/ /index.html;") || !strings.Contains(scfg, "root /var/www/os-apps/app-web/current;") {
		t.Fatalf("unexpected static config:\n%s", scfg)
	}
}

func TestValidateNginxConfigRejectsBrokenBraces(t *testing.T) {
	if err := ValidateNginxConfig("server { listen 80;"); err == nil {
		t.Fatal("expected unbalanced braces error")
	}
	if err := ValidateNginxConfig("server { } }"); err == nil {
		t.Fatal("expected extra closing brace error")
	}
}

func TestServiceDeployAndRollback(t *testing.T) {
	root := t.TempDir()
	data := t.TempDir()
	for _, dir := range []string{"etc/nginx/conf.d", "opt/apps"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := NewService(root, data)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	app, err := svc.CreateApp(AppInput{
		Title: "示例前端", Runtime: "static", RootDir: "/home/dev/projects/demo", Database: "none",
		Domain: "demo.example.com", SPA: true, Certificate: "letsencrypt",
		Source: "https://github.com/example/demo.git", BuildCommand: "npm run build",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	app2, err := svc.CreateApp(AppInput{
		Title: "后端", Runtime: "nodejs", RootDir: "/home/dev/projects/api", Database: "postgres",
		Domain: "api.example.com", Port: 8080, StartCommand: "npm start",
	})
	if err != nil {
		t.Fatalf("create backend: %v", err)
	}
	got2, err := svc.GetApp(app2.ID)
	if err != nil || got2.EnvVars["DB_TYPE"] != "postgres" || got2.StartCommand != "npm start" {
		t.Fatalf("expected injected DB_TYPE and start command, got %+v (%v)", got2, err)
	}
	got1, err := svc.GetApp(app.ID)
	if err != nil || !got1.HTTPS || got1.Certificate != "letsencrypt" {
		t.Fatalf("expected letsencrypt certificate, got %+v (%v)", got1, err)
	}
	if _, err := svc.CreateApp(AppInput{Title: "冲突", Runtime: "static", RootDir: "/home/dev/projects/x", Database: "none", Domain: "demo.example.com"}); err == nil {
		t.Fatal("expected duplicate domain error")
	}
	staticDB, err := svc.CreateApp(AppInput{
		Title: "静态带库", Runtime: "static", RootDir: "/home/dev/projects/static-db", Database: "mysql",
		BuildCommand: "npm run build", EnvVars: map[string]string{"FOO": "bar"},
	})
	if err != nil || len(staticDB.EnvVars) != 0 || staticDB.BuildCommand != "" {
		t.Fatalf("static app should ignore build command and env vars: %+v (%v)", staticDB, err)
	}

	dep, err := svc.Deploy(app.ID, "manual")
	if err != nil {
		t.Fatalf("deploy: %v", err)
	}
	done := waitDeployment(t, svc, dep.ID)
	if done.Status != "success" {
		t.Fatalf("deploy failed: %s, logs: %v", done.Error, done.Logs)
	}
	confPath := filepath.Join(root, "etc", "nginx", "conf.d", "osapp-"+app.ID+".conf")
	if _, err := os.Stat(confPath); err != nil {
		t.Fatalf("nginx config not written: %v", err)
	}
	first := done.ReleaseID

	dep2, err := svc.Deploy(app.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if done2 := waitDeployment(t, svc, dep2.ID); done2.Status != "success" {
		t.Fatalf("second deploy failed: %s", done2.Error)
	}

	rb, err := svc.Rollback(app.ID, first)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if done := waitDeployment(t, svc, rb.ID); done.Status != "success" {
		t.Fatalf("rollback failed: %s", done.Error)
	}
	got, err := svc.GetApp(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	releases, err := svc.ListReleases(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	var firstImage, currentImage string
	for _, r := range releases {
		if r.ID == first {
			firstImage = r.Image
		}
		if r.ID == got.CurrentReleaseID {
			currentImage = r.Image
		}
	}
	if firstImage == "" || currentImage != firstImage {
		t.Fatalf("expected rollback to image %s, got %s", firstImage, currentImage)
	}

	bdep, err := svc.Deploy(app2.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if done := waitDeployment(t, svc, bdep.ID); done.Status != "success" {
		t.Fatalf("backend deploy failed: %s", done.Error)
	}
	if err := svc.Stop(app2.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := svc.Start(app2.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := svc.DeleteApp(app2.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "etc", "nginx", "conf.d", "osapp-"+app2.ID+".conf")); !os.IsNotExist(err) {
		t.Fatal("nginx config should be removed on delete")
	}
}

func TestLegacySchemaMigration(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	dbPath := filepath.Join(data, "apps.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE apps (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL,
		environment TEXT NOT NULL DEFAULT 'prod', source TEXT NOT NULL DEFAULT '',
		build_command TEXT NOT NULL DEFAULT '', output_dir TEXT NOT NULL DEFAULT 'dist',
		dockerfile TEXT NOT NULL DEFAULT 'Dockerfile', port INTEGER NOT NULL DEFAULT 3000,
		health_path TEXT NOT NULL DEFAULT '/health', domain TEXT NOT NULL DEFAULT '',
		path_prefix TEXT NOT NULL DEFAULT '/', https INTEGER NOT NULL DEFAULT 0,
		websocket INTEGER NOT NULL DEFAULT 0, spa INTEGER NOT NULL DEFAULT 1,
		env_vars TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL DEFAULT 'stopped',
		current_release_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO apps (id, name, kind, created_at, updated_at) VALUES ('app-old', '旧应用', 'static', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	svc, err := NewService(root, data)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer svc.Close()
	app, err := svc.GetApp("app-old")
	if err != nil || app.Title != "旧应用" || app.Database != "none" || app.Certificate != "none" {
		t.Fatalf("unexpected migrated app: %+v (%v)", app, err)
	}
}

func TestInputValidation(t *testing.T) {
	_, data := t.TempDir(), t.TempDir()
	svc, err := NewService(data, data)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	base := AppInput{Title: "bad", Runtime: "static", RootDir: "/home/dev/projects/x", Database: "none"}
	with := func(change func(*AppInput)) AppInput {
		in := base
		change(&in)
		return in
	}
	cases := []AppInput{
		{},
		with(func(i *AppInput) { i.Domain = "bad domain!.com" }),
		with(func(i *AppInput) { i.Runtime, i.Port = "nodejs", 70000 }),
		with(func(i *AppInput) { i.RootDir = "../etc" }),
		with(func(i *AppInput) { i.PathPrefix = "/../etc" }),
		with(func(i *AppInput) { i.Runtime, i.BuildCommand = "nodejs", "rm -rf /; echo hi" }),
		with(func(i *AppInput) { i.Runtime, i.EnvVars = "nodejs", map[string]string{"1BAD": "x"} }),
		with(func(i *AppInput) { i.Certificate = "letsencrypt" }),
		with(func(i *AppInput) { i.Certificate = "custom" }),
	}
	for _, in := range cases {
		if _, err := svc.CreateApp(in); err == nil {
			t.Fatalf("expected validation error for %+v", in)
		}
	}
}

func waitDeployment(t *testing.T, svc *Service, id string) Deployment {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		d, err := svc.GetDeployment(id)
		if err == nil && (d.Status == "success" || d.Status == "failed") {
			return d
		}
		lastErr = err
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("deployment %s timed out (last error: %v)", id, lastErr)
	return Deployment{}
}
