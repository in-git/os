package appmgr

import (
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
		Name: "示例前端", Kind: "static", Domain: "demo.example.com", SPA: true,
		Source: "https://github.com/example/demo.git", BuildCommand: "npm run build",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	app2, err := svc.CreateApp(AppInput{Name: "后端", Kind: "backend", Domain: "api.example.com", Port: 8080})
	if err != nil {
		t.Fatalf("create backend: %v", err)
	}
	if _, err := svc.CreateApp(AppInput{Name: "冲突", Kind: "static", Domain: "demo.example.com"}); err == nil {
		t.Fatal("expected duplicate domain error")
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

func TestInputValidation(t *testing.T) {
	_, data := t.TempDir(), t.TempDir()
	svc, err := NewService(data, data)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	cases := []AppInput{
		{Name: "bad", Kind: "static", Domain: "bad domain!.com"},
		{Name: "bad", Kind: "backend", Port: 70000},
		{Name: "bad", Kind: "static", PathPrefix: "/../etc"},
		{Name: "bad", Kind: "static", BuildCommand: "rm -rf /; echo hi"},
		{Name: "bad", Kind: "static", EnvVars: map[string]string{"1BAD": "x"}},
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
