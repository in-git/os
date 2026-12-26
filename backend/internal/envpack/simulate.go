package envpack

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"os-backend/internal/common"
)

type simulateProvider struct {
	root string
}

func newSimulateProvider(root string) *simulateProvider {
	return &simulateProvider{root: root}
}

func (p *simulateProvider) Name() string { return "simulate" }
func (p *simulateProvider) Host() string { return "linux-node-01" }
func (p *simulateProvider) Close() error { return nil }

func (p *simulateProvider) real(vp string) (string, error) {
	norm := common.NormalizeVirtualPath(vp)
	real := filepath.Join(p.root, strings.TrimPrefix(norm, "/"))
	if real != p.root && !strings.HasPrefix(real, p.root+string(os.PathSeparator)) {
		return "", common.NewAPIError(400, "路径超出虚拟根目录")
	}
	return real, nil
}

func (p *simulateProvider) writeFile(vp, content string, mode os.FileMode) error {
	real, err := p.real(vp)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		return err
	}
	return os.WriteFile(real, []byte(content), mode)
}

func (p *simulateProvider) appendLog(vp, line string) {
	real, err := p.real(vp)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(real, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(fmt.Sprintf("%s %s\n", time.Now().UTC().Format(time.RFC3339), line))
}

func (p *simulateProvider) markerPath(id string) string {
	return "/opt/dev-env/" + id + "/.installed"
}

func (p *simulateProvider) statePath(id string) string {
	return "/opt/dev-env/" + id + "/state"
}

func (p *simulateProvider) Apply(ctx context.Context, pkg Package, action string, log func(string)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch action {
	case "install":
		return p.install(pkg, log)
	case "uninstall":
		return p.uninstall(pkg, log)
	case "start":
		return p.setState(pkg, "running", log)
	case "stop":
		return p.setState(pkg, "stopped", log)
	default:
		return common.NewAPIError(400, "不支持的操作")
	}
}

func (p *simulateProvider) install(pkg Package, log func(string)) error {
	log("检查虚拟文件系统目录结构")
	dirs := []string{
		"/opt/dev-env/" + pkg.ID,
		filepath.ToSlash(filepath.Dir(pkg.ConfigPath)),
		filepath.ToSlash(filepath.Dir(pkg.LogPath)),
	}
	if pkg.DataPath != "" {
		dirs = append(dirs, pkg.DataPath)
	}
	for _, dir := range dirs {
		real, err := p.real(dir)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(real, 0o755); err != nil {
			return err
		}
	}
	if strings.HasPrefix(pkg.InstallDir, "/usr/lib/jvm/") || strings.HasPrefix(pkg.InstallDir, "/usr/local/lib/") {
		real, err := p.real(pkg.InstallDir)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(real, 0o755); err != nil {
			return err
		}
	}

	log("写入程序目录与环境变量配置")
	readme := fmt.Sprintf("# %s %s\n\n%s\n\n- 安装路径: %s\n- 配置文件: %s\n- 服务名称: %s\n- 端口: %v\n",
		pkg.Name, pkg.Version, pkg.Description, pkg.InstallDir, pkg.ConfigPath, pkg.ServiceName, pkg.Ports)
	if err := p.writeFile("/opt/dev-env/"+pkg.ID+"/README.md", readme, 0o644); err != nil {
		return err
	}
	for k, v := range pkg.Env {
		envFile := "/opt/dev-env/" + pkg.ID + "/env/" + k
		if err := p.writeFile(envFile, v+"\n", 0o644); err != nil {
			return err
		}
	}
	if pkg.ConfigTemplate != "" {
		real, err := p.real(pkg.ConfigPath)
		if err != nil {
			return err
		}
		if _, statErr := os.Stat(real); os.IsNotExist(statErr) {
			if err := p.writeFile(pkg.ConfigPath, pkg.ConfigTemplate, 0o644); err != nil {
				return err
			}
		}
	}
	p.appendLog(pkg.LogPath, fmt.Sprintf("installed %s %s (simulated)", pkg.ID, pkg.Version))
	p.appendLog("/var/log/syslog", fmt.Sprintf("envpack[%s]: Installed %s %s (simulated)", pkg.ID, pkg.Name, pkg.Version))

	state := "installed"
	if pkg.ServiceName != "" {
		state = "running"
	}
	if err := p.writeFile(p.statePath(pkg.ID), state+"\n", 0o644); err != nil {
		return err
	}
	marker, err := json.MarshalIndent(map[string]any{
		"id": pkg.ID, "version": pkg.Version, "backend": "simulate", "installedAt": time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := p.writeFile(p.markerPath(pkg.ID), string(marker), 0o644); err != nil {
		return err
	}
	log("完成安装，已解锁终端命令与相关服务")
	return nil
}

func (p *simulateProvider) uninstall(pkg Package, log func(string)) error {
	log("停止服务并移除程序文件（保留数据目录）")
	if pkg.ServiceName != "" {
		p.appendLog("/var/log/syslog", fmt.Sprintf("envpack[%s]: Stopped %s (simulated)", pkg.ID, pkg.ServiceName))
	}
	removePaths := []string{
		"/opt/dev-env/" + pkg.ID,
		pkg.ConfigPath,
		pkg.LogPath,
	}
	if strings.HasPrefix(pkg.InstallDir, "/usr/lib/jvm/") || strings.HasPrefix(pkg.InstallDir, "/usr/local/lib/") {
		removePaths = append(removePaths, pkg.InstallDir)
	}
	for _, vp := range removePaths {
		if vp == "" {
			continue
		}
		real, err := p.real(vp)
		if err != nil {
			continue
		}
		_ = os.RemoveAll(real)
	}
	if pkg.DataPath != "" {
		log("数据目录 " + pkg.DataPath + " 已保留")
	}
	p.appendLog("/var/log/syslog", fmt.Sprintf("envpack[%s]: Uninstalled %s (simulated)", pkg.ID, pkg.Name))
	log("卸载完成")
	return nil
}

func (p *simulateProvider) setState(pkg Package, state string, log func(string)) error {
	if pkg.ServiceName == "" {
		return common.NewAPIError(400, pkg.Name+" 无后台服务，无需启动或停止")
	}
	if err := p.writeFile(p.statePath(pkg.ID), state+"\n", 0o644); err != nil {
		return err
	}
	verb := "Started"
	if state == "stopped" {
		verb = "Stopped"
	}
	p.appendLog(pkg.LogPath, fmt.Sprintf("service %s %s (simulated)", pkg.ServiceName, state))
	p.appendLog("/var/log/syslog", fmt.Sprintf("envpack[%s]: %s %s (simulated)", pkg.ID, verb, pkg.ServiceName))
	log(pkg.ServiceName + " 已" + map[string]string{"running": "启动", "stopped": "停止"}[state])
	return nil
}

func (p *simulateProvider) Status(ctx context.Context, pkg Package) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	real, err := p.real(p.markerPath(pkg.ID))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(real); err != nil {
		return "not_installed", nil
	}
	stateReal, err := p.real(p.statePath(pkg.ID))
	if err == nil {
		if data, err := os.ReadFile(stateReal); err == nil {
			state := strings.TrimSpace(string(data))
			if state == "running" || state == "stopped" {
				return state, nil
			}
		}
	}
	if pkg.ServiceName != "" {
		return "running", nil
	}
	return "installed", nil
}

func (p *simulateProvider) Config(ctx context.Context, pkg Package) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if pkg.ConfigPath == "" {
		return "", common.NewAPIError(404, "该组件无配置文件")
	}
	real, err := p.real(pkg.ConfigPath)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(real)
	if os.IsNotExist(err) {
		return pkg.ConfigTemplate, nil
	}
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (p *simulateProvider) SaveConfig(ctx context.Context, pkg Package, content string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if pkg.ConfigPath == "" {
		return common.NewAPIError(404, "该组件无配置文件")
	}
	if len(content) > 128<<10 {
		return common.NewAPIError(400, "配置文件不能超过 128 KB")
	}
	if err := p.writeFile(pkg.ConfigPath, content, 0o644); err != nil {
		return err
	}
	p.appendLog(pkg.LogPath, "configuration updated (simulated)")
	return nil
}
