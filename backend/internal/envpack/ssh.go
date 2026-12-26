package envpack

import (
	"context"
	"fmt"
	"strings"

	"os-backend/internal/common"
	"os-backend/internal/sshclient"
)

type sshProvider struct {
	client *sshclient.Client
}

func newSSHProvider(rawHost string) (*sshProvider, error) {
	cfg, err := sshclient.FromEnv(rawHost)
	if err != nil {
		return nil, err
	}
	client := sshclient.New(cfg)
	if _, err := client.Connect(); err != nil {
		return nil, fmt.Errorf("连接远程 Linux (%s) 失败: %w", cfg.Host, err)
	}
	return &sshProvider{client: client}, nil
}

func (p *sshProvider) Name() string { return "ssh-apt" }
func (p *sshProvider) Host() string { return p.client.Host() }
func (p *sshProvider) Close() error { return p.client.Close() }

func (p *sshProvider) sudo(cmd string) string {
	if p.client.User() == "root" {
		return cmd
	}
	return "sudo -n " + cmd
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (p *sshProvider) Apply(ctx context.Context, pkg Package, action string, log func(string)) error {
	var lines []string
	switch action {
	case "install":
		log("更新远程 APT 索引")
		lines = append(lines, "export DEBIAN_FRONTEND=noninteractive", p.sudo("apt-get update -qq"))
		log("安装系统包 " + strings.Join(pkg.AptPackages, ", "))
		lines = append(lines, p.sudo("apt-get install -y --no-install-recommends "+strings.Join(pkg.AptPackages, " ")))
		for _, line := range pkg.Scripts {
			if strings.Contains(line, "sudo ") {
				lines = append(lines, line)
			} else {
				lines = append(lines, p.sudo(line))
			}
		}
		if len(pkg.Commands) > 0 {
			lines = append(lines, "command -v "+shellQuote(pkg.Commands[0])+" >/dev/null")
		}
		lines = append(lines, "echo ENVPACK_INSTALL_OK")
	case "uninstall":
		if pkg.ServiceName != "" {
			log("停止服务 " + pkg.ServiceName)
			lines = append(lines, p.sudo("systemctl stop "+shellQuote(pkg.ServiceName))+" || true")
		}
		log("卸载软件包（保留数据目录）")
		lines = append(lines, "export DEBIAN_FRONTEND=noninteractive",
			p.sudo("apt-get remove -y "+strings.Join(pkg.AptPackages, " ")))
		lines = append(lines, "echo ENVPACK_UNINSTALL_OK")
	case "start", "stop":
		if pkg.ServiceName == "" {
			return common.NewAPIError(400, pkg.Name+" 无后台服务，无需启动或停止")
		}
		verb := "start"
		if action == "stop" {
			verb = "stop"
		}
		log("执行 systemctl " + verb + " " + pkg.ServiceName)
		lines = append(lines, p.sudo("systemctl "+verb+" "+shellQuote(pkg.ServiceName)), "echo ENVPACK_SERVICE_OK")
	default:
		return common.NewAPIError(400, "不支持的操作")
	}
	script := "set -euo pipefail\n" + strings.Join(lines, "\n") + "\n"
	out, err := p.client.RunContext(ctx, "bash -s", script)
	if err != nil {
		return common.NewAPIError(502, "远程执行失败: "+strings.TrimSpace(out)+" "+err.Error())
	}
	log(strings.TrimSpace(out))
	return nil
}

func (p *sshProvider) Status(ctx context.Context, pkg Package) (string, error) {
	if pkg.ServiceName != "" {
		out, err := p.client.RunContext(ctx, "systemctl is-active "+shellQuote(pkg.ServiceName), "")
		if err == nil {
			state := strings.TrimSpace(out)
			if state == "active" {
				return "running", nil
			}
			if state == "inactive" || state == "failed" {
				return "stopped", nil
			}
		}
	}
	if len(pkg.AptPackages) > 0 {
		out, err := p.client.RunContext(ctx, "dpkg-query -W -f='${Status}' "+shellQuote(pkg.AptPackages[0])+" 2>/dev/null || true", "")
		if err == nil && strings.Contains(out, "install ok installed") {
			return "installed", nil
		}
	}
	return "not_installed", nil
}

func (p *sshProvider) Config(ctx context.Context, pkg Package) (string, error) {
	if pkg.ConfigPath == "" {
		return "", common.NewAPIError(404, "该组件无配置文件")
	}
	out, err := p.client.RunContext(ctx, "cat "+shellQuote(pkg.ConfigPath), "")
	if err != nil {
		return "", common.NewAPIError(502, "读取远程配置失败: "+err.Error())
	}
	return out, nil
}

func (p *sshProvider) SaveConfig(ctx context.Context, pkg Package, content string) error {
	if pkg.ConfigPath == "" {
		return common.NewAPIError(404, "该组件无配置文件")
	}
	if len(content) > 128<<10 {
		return common.NewAPIError(400, "配置文件不能超过 128 KB")
	}
	dir := pkg.ConfigPath[:strings.LastIndex(pkg.ConfigPath, "/")]
	cmd := p.sudo("mkdir -p "+shellQuote(dir)) + " && " + p.sudo("tee "+shellQuote(pkg.ConfigPath)+" >/dev/null")
	if _, err := p.client.RunContext(ctx, cmd, content); err != nil {
		return common.NewAPIError(502, "保存远程配置失败: "+err.Error())
	}
	return nil
}
