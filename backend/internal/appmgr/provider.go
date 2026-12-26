package appmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"os-backend/internal/common"
	"os-backend/internal/sshclient"
)

type Provider interface {
	Name() string
	Host() string
	ApplyConfig(app App, config string) error
	RemoveConfig(appID string) error
	Deploy(app App, release Release, log func(string)) error
	Activate(app App, release Release, log func(string)) error
	HealthCheck(app App) error
	Stop(app *App, log func(string)) error
	Purge(appID string) error
	Close() error
}

func newProvider(root string) (Provider, error) {
	host := strings.TrimSpace(os.Getenv("OS_APPMANAGER_SSH_HOST"))
	if host == "" {
		return &SimulateProvider{root: root}, nil
	}
	cfg := &sshclient.Config{
		Host:       host,
		Port:       appmgrEnv("OS_APPMANAGER_SSH_PORT", "OS_SSH_PORT", "22"),
		User:       appmgrEnv("OS_APPMANAGER_SSH_USER", "OS_SSH_USER", "root"),
		KeyPath:    appmgrEnv("OS_APPMANAGER_SSH_KEY", "OS_SSH_KEY", ""),
		Password:   appmgrEnv("OS_APPMANAGER_SSH_PASSWORD", "OS_SSH_PASSWORD", ""),
		KnownHosts: appmgrEnv("OS_APPMANAGER_SSH_KNOWN_HOSTS", "OS_SSH_KNOWN_HOSTS", ""),
		Insecure:   common.EnvBool("OS_APPMANAGER_SSH_INSECURE") || common.EnvBool("OS_SSH_INSECURE"),
		Timeout:    20 * time.Second,
	}
	return &SSHProvider{client: sshclient.New(cfg), host: host}, nil
}

func appmgrEnv(primary, fallback, def string) string {
	if v := strings.TrimSpace(os.Getenv(primary)); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv(fallback)); v != "" {
		return v
	}
	return def
}

// SimulateProvider materializes deployments and generated nginx configs inside
// the OS virtual filesystem, matching the simulation model used by other modules.
type SimulateProvider struct {
	root string
}

func (p *SimulateProvider) Name() string { return "simulate" }
func (p *SimulateProvider) Host() string { return "模拟主机" }
func (p *SimulateProvider) Close() error { return nil }

func (p *SimulateProvider) fullPath(rel string) string {
	return filepath.Join(p.root, filepath.FromSlash(rel))
}

func (p *SimulateProvider) confPath(appID string) string {
	return "etc/nginx/conf.d/osapp-" + appID + ".conf"
}

func (p *SimulateProvider) ApplyConfig(app App, config string) error {
	if err := ValidateNginxConfig(config); err != nil {
		return err
	}
	target := p.fullPath(p.confPath(app.ID))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, []byte(config), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func (p *SimulateProvider) RemoveConfig(appID string) error {
	err := os.Remove(p.fullPath(p.confPath(appID)))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (p *SimulateProvider) Deploy(app App, release Release, log func(string)) error {
	if err := ValidateAppID(app.ID); err != nil {
		return err
	}
	base := "opt/apps/" + app.ID
	releaseDir := base + "/" + release.ID
	if err := os.MkdirAll(p.fullPath(releaseDir), 0o755); err != nil {
		return err
	}
	log("准备构建目录 " + releaseDir + "（根目录 " + app.RootDir + "）")
	if app.Kind == "static" {
		page := fmt.Sprintf("<!doctype html>\n<html lang=\"zh-CN\"><head><meta charset=\"utf-8\"><title>%s</title></head>\n<body><main><h1>%s</h1><p>Release %s</p></main></body></html>\n",
			html.EscapeString(app.Title), html.EscapeString(app.Title), html.EscapeString(release.Image))
		if err := os.WriteFile(p.fullPath(releaseDir+"/index.html"), []byte(page), 0o644); err != nil {
			return err
		}
		log("生成静态产物 index.html")
	} else {
		meta := map[string]any{
			"app":        app.ID,
			"title":      app.Title,
			"runtime":    app.Runtime,
			"rootDir":    app.RootDir,
			"database":   app.Database,
			"certificate": app.Certificate,
			"version":    app.RuntimeVersion,
			"start":      app.StartCommand,
			"jar":        app.JarPath,
			"image":      release.Image,
			"port":       app.Port,
			"health":     app.HealthPath,
			"env":        sortedEnvPairs(app.EnvVars),
		}
		raw, _ := json.MarshalIndent(meta, "", "  ")
		if err := os.WriteFile(p.fullPath(releaseDir+"/service.json"), append(raw, '\n'), 0o644); err != nil {
			return err
		}
		log("构建 " + app.Runtime + " 镜像 " + release.Image)
	}
	imageFile := "opt/apps/" + app.ID + "/images/" + safeFileName(release.Image) + ".txt"
	if err := os.MkdirAll(p.fullPath(filepath.Dir(imageFile)), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p.fullPath(imageFile), []byte(releaseDir+"\n"), 0o644); err != nil {
		return err
	}
	return p.activate(app, releaseDir)
}

func (p *SimulateProvider) Activate(app App, release Release, log func(string)) error {
	imageFile := "opt/apps/" + app.ID + "/images/" + safeFileName(release.Image) + ".txt"
	raw, err := os.ReadFile(p.fullPath(imageFile))
	if err != nil {
		return fmt.Errorf("发布产物不存在: %s", release.Image)
	}
	releaseDir := strings.TrimSpace(string(raw))
	if _, err := os.Stat(p.fullPath(releaseDir)); err != nil {
		return fmt.Errorf("发布产物不存在: %s", releaseDir)
	}
	log("切换至版本 " + release.Image)
	return p.activate(app, releaseDir)
}

func (p *SimulateProvider) activate(app App, releaseDir string) error {
	if _, err := os.Stat(p.fullPath(releaseDir)); err != nil {
		return err
	}
	return os.WriteFile(p.fullPath("opt/apps/"+app.ID+"/current.txt"), []byte(releaseDir+"\n"), 0o644)
}

func (p *SimulateProvider) HealthCheck(app App) error {
	base := "opt/apps/" + app.ID
	raw, err := os.ReadFile(p.fullPath(base + "/current.txt"))
	if err != nil {
		return fmt.Errorf("健康检查失败: 未找到当前发布版本")
	}
	releaseDir := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(releaseDir, base+"/") || strings.Contains(releaseDir, "..") {
		return fmt.Errorf("健康检查失败: 当前发布路径无效")
	}
	if app.Kind == "static" {
		if _, err := os.Stat(p.fullPath(releaseDir + "/index.html")); err != nil {
			return fmt.Errorf("健康检查失败: 静态入口缺失")
		}
		return nil
	}
	if _, err := os.Stat(p.fullPath(releaseDir + "/service.json")); err != nil {
		return fmt.Errorf("健康检查失败: 后端运行描述缺失")
	}
	return ValidatePort(app.Port)
}

func (p *SimulateProvider) Stop(app *App, log func(string)) error {
	if app == nil {
		return nil
	}
	path := p.fullPath("opt/apps/" + app.ID + "/stopped")
	return os.WriteFile(path, []byte(nowRFC3339()+"\n"), 0o644)
}

func (p *SimulateProvider) Purge(appID string) error {
	if err := p.RemoveConfig(appID); err != nil {
		return err
	}
	err := os.RemoveAll(p.fullPath("opt/apps/" + appID))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// SSHProvider applies the same deployment model to a real Linux host with
// nginx + Docker over SSH.
type SSHProvider struct {
	client *sshclient.Client
	host   string
}

func (p *SSHProvider) Name() string { return "ssh-nginx" }
func (p *SSHProvider) Host() string { return p.host }
func (p *SSHProvider) Close() error { return p.client.Close() }

func (p *SSHProvider) run(cmd, stdin string) (string, error) {
	return p.client.RunContext(context.Background(), cmd, stdin)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

var unsafeFileChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func safeFileName(s string) string {
	return unsafeFileChars.ReplaceAllString(s, "_")
}

func (p *SSHProvider) ApplyConfig(app App, config string) error {
	if err := ValidateAppID(app.ID); err != nil {
		return err
	}
	if err := ValidateNginxConfig(config); err != nil {
		return err
	}
	conf := "/etc/nginx/conf.d/osapp-" + app.ID + ".conf"
	script := fmt.Sprintf(`set -e
if [ -f %s ]; then cp %s %s.bak; fi
cat > %s.tmp
mv %s.tmp %s
if ! sudo nginx -t >/tmp/osapp-nginx-test.log 2>&1; then
  if [ -f %s.bak ]; then mv %s.bak %s; else rm -f %s; fi
  cat /tmp/osapp-nginx-test.log
  exit 1
fi
sudo systemctl reload nginx`,
		shellQuote(conf), shellQuote(conf), shellQuote(conf),
		shellQuote(conf), shellQuote(conf), shellQuote(conf),
		shellQuote(conf), shellQuote(conf), shellQuote(conf), shellQuote(conf))
	_, err := p.run(script, config)
	return err
}

func (p *SSHProvider) RemoveConfig(appID string) error {
	if err := ValidateAppID(appID); err != nil {
		return err
	}
	conf := "/etc/nginx/conf.d/osapp-" + appID + ".conf"
	_, err := p.run(fmt.Sprintf(`set -e
if [ -f %s ]; then
  rm -f %s
  sudo nginx -t >/dev/null 2>&1 && sudo systemctl reload nginx || true
fi`, shellQuote(conf), shellQuote(conf)), "")
	return err
}

func (p *SSHProvider) prepareSource(app App, release Release, log func(string)) (string, error) {
	srcDir := "/opt/os-apps/" + app.ID + "/src"
	origin := app.Source
	if origin == "" {
		origin = app.RootDir
	}
	if origin == "" {
		return "", fmt.Errorf("未配置根目录或部署来源")
	}
	if strings.HasPrefix(origin, "/") {
		log("同步目录 " + origin)
		if _, err := p.run(fmt.Sprintf(`set -e
sudo mkdir -p %s
sudo rsync -a --delete %s/ %s/`, shellQuote(srcDir), shellQuote(origin), shellQuote(srcDir)), ""); err != nil {
			return "", err
		}
	} else {
		log("拉取代码 " + origin)
		if _, err := p.run(fmt.Sprintf(`set -e
sudo mkdir -p %s
if [ -d %s/.git ]; then
  sudo git -C %s fetch --depth 1 origin HEAD
  sudo git -C %s reset --hard FETCH_HEAD
else
  sudo rm -rf %s
  sudo git clone --depth 1 %s %s
fi`, shellQuote(srcDir), shellQuote(srcDir), shellQuote(srcDir), shellQuote(srcDir),
			shellQuote(srcDir), shellQuote(origin), shellQuote(srcDir)), ""); err != nil {
			return "", err
		}
	}
	if app.BuildCommand != "" {
		log("执行构建命令")
		if _, err := p.run(fmt.Sprintf(`set -e
cd %s && bash -lc %s`, shellQuote(srcDir), shellQuote(app.BuildCommand)), ""); err != nil {
			return "", err
		}
	}
	return srcDir, nil
}

func generateDockerfile(app App) string {
	version := app.RuntimeVersion
	var b strings.Builder
	switch app.Runtime {
	case "nodejs":
		if version == "" {
			version = "22-alpine"
		}
		b.WriteString("FROM node:" + version + "\nWORKDIR /app\n")
		b.WriteString("COPY package*.json ./\nRUN [ -f package.json ] && npm install --omit=dev || true\n")
		b.WriteString("COPY . .\n")
		if app.BuildCommand != "" {
			b.WriteString("RUN " + app.BuildCommand + "\n")
		}
		cmd := app.StartCommand
		if cmd == "" {
			cmd = "npm start"
		}
		b.WriteString(fmt.Sprintf("EXPOSE %d\nCMD [%s]\n", app.Port, strconv.Quote(cmd)))
	case "java":
		if version == "" {
			version = "17-jdk"
		}
		b.WriteString("FROM eclipse-temurin:" + version + "\nWORKDIR /app\nCOPY . .\n")
		build := app.BuildCommand
		if build == "" {
			build = "[ -f pom.xml ] && mvn -q package -DskipTests || true"
		}
		b.WriteString("RUN " + build + "\n")
		cmd := app.StartCommand
		if cmd == "" {
			jar := app.JarPath
			if jar == "" {
				jar = "app.jar"
			}
			cmd = "java -jar " + jar
		}
		b.WriteString(fmt.Sprintf("EXPOSE %d\nCMD [%s]\n", app.Port, strconv.Quote(cmd)))
	case "python":
		if version == "" {
			version = "3.12-slim"
		}
		b.WriteString("FROM python:" + version + "\nWORKDIR /app\nCOPY . .\n")
		b.WriteString("RUN [ -f requirements.txt ] && pip install --no-cache-dir -r requirements.txt || true\n")
		cmd := app.StartCommand
		if cmd == "" {
			cmd = "python app.py"
		}
		b.WriteString(fmt.Sprintf("EXPOSE %d\nCMD [%s]\n", app.Port, strconv.Quote(cmd)))
	case "go":
		if version == "" {
			version = "1.23-alpine"
		}
		b.WriteString("FROM golang:" + version + " AS build\nWORKDIR /src\nCOPY . .\n")
		build := app.BuildCommand
		if build == "" {
			build = "go build -o /app/server ."
		}
		b.WriteString("RUN " + build + "\nFROM alpine:3.20\nWORKDIR /app\nCOPY --from=build /app/server /app/server\n")
		cmd := app.StartCommand
		if cmd == "" {
			cmd = "./server"
		}
		b.WriteString(fmt.Sprintf("EXPOSE %d\nCMD [%s]\n", app.Port, strconv.Quote(cmd)))
	default:
		return ""
	}
	return b.String()
}

func (p *SSHProvider) Deploy(app App, release Release, log func(string)) error {
	if err := ValidateAppID(app.ID); err != nil {
		return err
	}
	srcDir, err := p.prepareSource(app, release, log)
	if err != nil {
		return err
	}
	if app.Kind == "static" {
		target := "/var/www/os-apps/" + app.ID + "/" + release.ID
		log("发布静态产物 " + target)
		mapPath := "/opt/os-apps/" + app.ID + "/images/" + safeFileName(release.Image) + ".txt"
		_, err := p.run(fmt.Sprintf(`set -e
sudo mkdir -p %s
sudo cp -a %s/. %s/
sudo ln -sfn %s /var/www/os-apps/%s/current
sudo mkdir -p %s
printf '%%s\n' %s | sudo tee %s >/dev/null`,
			shellQuote(target), shellQuote(srcDir+"/"+app.OutputDir), shellQuote(target),
			shellQuote(target), shellQuote(app.ID), shellQuote(filepath.Dir(mapPath)),
			shellQuote(target), shellQuote(mapPath)), "")
		return err
	}
	log("构建镜像 " + release.Image)
	dockerfile := app.Dockerfile
	if generated := generateDockerfile(app); generated != "" {
		dockerfile = ".osapp.Dockerfile"
		if _, err := p.run(fmt.Sprintf(`cat > %s`, shellQuote(srcDir+"/"+dockerfile)), generated); err != nil {
			return err
		}
		log("按 " + app.Runtime + " 运行时生成 Dockerfile")
	}
	envArgs := ""
	for _, pair := range sortedEnvPairs(app.EnvVars) {
		envArgs += " -e " + shellQuote(pair)
	}
	cmd := fmt.Sprintf(`set -e
cd %s
sudo docker build -f %s -t %s .
sudo docker rm -f %s >/dev/null 2>&1 || true
sudo docker run -d --name %s --network proxy-net --restart unless-stopped -p 127.0.0.1:%d:%d %s %s`,
		shellQuote(srcDir), shellQuote(dockerfile), shellQuote(release.Image),
		shellQuote("osapp-"+app.ID), shellQuote("osapp-"+app.ID),
		app.Port, app.Port, envArgs, shellQuote(release.Image))
	_, err = p.run(cmd, "")
	return err
}

func (p *SSHProvider) Activate(app App, release Release, log func(string)) error {
	if err := ValidateAppID(app.ID); err != nil {
		return err
	}
	if app.Kind == "static" {
		mapPath := "/opt/os-apps/" + app.ID + "/images/" + safeFileName(release.Image) + ".txt"
		log("切换静态版本 " + release.Image)
		_, err := p.run(fmt.Sprintf(`set -e
target=$(sudo cat %s)
test -f "$target/index.html"
sudo ln -sfn "$target" /var/www/os-apps/%s/current`, shellQuote(mapPath), shellQuote(app.ID)), "")
		return err
	}
	log("切换后端镜像 " + release.Image)
	envArgs := ""
	for _, pair := range sortedEnvPairs(app.EnvVars) {
		envArgs += " -e " + shellQuote(pair)
	}
	cmd := fmt.Sprintf(`set -e
sudo docker rm -f %s >/dev/null 2>&1 || true
sudo docker run -d --name %s --network proxy-net --restart unless-stopped -p 127.0.0.1:%d:%d %s %s`,
		shellQuote("osapp-"+app.ID), shellQuote("osapp-"+app.ID), app.Port, app.Port,
		envArgs, shellQuote(release.Image))
	_, err := p.run(cmd, "")
	return err
}

func (p *SSHProvider) HealthCheck(app App) error {
	if app.Kind == "static" {
		_, err := p.run(fmt.Sprintf(`test -f %s`, shellQuote("/var/www/os-apps/"+app.ID+"/current/index.html")), "")
		if err != nil {
			return fmt.Errorf("健康检查失败: 静态入口缺失")
		}
		return nil
	}
	_, err := p.run(fmt.Sprintf(`curl -fsS --max-time 5 %s`, shellQuote("http://127.0.0.1:"+fmt.Sprintf("%d", app.Port)+app.HealthPath)), "")
	if err != nil {
		return fmt.Errorf("健康检查失败: %w", err)
	}
	return nil
}

func (p *SSHProvider) Stop(app *App, log func(string)) error {
	if app == nil {
		return nil
	}
	if err := ValidateAppID(app.ID); err != nil {
		return err
	}
	if app.Kind == "backend" {
		_, err := p.run(fmt.Sprintf(`sudo docker rm -f %s >/dev/null 2>&1 || true`, shellQuote("osapp-"+app.ID)), "")
		return err
	}
	return nil
}

func (p *SSHProvider) Purge(appID string) error {
	if err := ValidateAppID(appID); err != nil {
		return err
	}
	_, err := p.run(fmt.Sprintf(`set -e
sudo docker rm -f %s >/dev/null 2>&1 || true
sudo rm -rf %s %s`,
		shellQuote("osapp-"+appID), shellQuote("/opt/os-apps/"+appID), shellQuote("/var/www/os-apps/"+appID)), "")
	return err
}
