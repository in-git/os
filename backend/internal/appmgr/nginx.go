package appmgr

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	domainRe = regexp.MustCompile(`^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$`)
	labelRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)
	pathRe   = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]*$`)
)

func ValidateAppID(id string) error {
	if !labelRe.MatchString(id) {
		return fmt.Errorf("应用标识仅支持字母、数字、下划线和连字符，最长 48 字符")
	}
	return nil
}

func ValidateDomain(host string) error {
	host = strings.TrimSpace(host)
	if host == "localhost" {
		return nil
	}
	if len(host) > 253 || !domainRe.MatchString(host) {
		return fmt.Errorf("域名格式无效")
	}
	return nil
}

func ValidatePathPrefix(p string) error {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return nil
	}
	if !pathRe.MatchString(p) || strings.Contains(p, "..") || strings.Contains(p, "//") {
		return fmt.Errorf("路径前缀无效")
	}
	return nil
}

func ValidatePort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("端口需在 1-65535 之间")
	}
	return nil
}

// RenderNginxConfig builds a server block from validated application fields.
func RenderNginxConfig(app *App) string {
	host := app.Domain
	if host == "" {
		host = "localhost"
	}
	prefix := strings.TrimSuffix(strings.TrimSpace(app.PathPrefix), "/")
	if prefix == "" {
		prefix = "/"
	}
	id := app.ID
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# os-appmgr:%s\n", id))
	b.WriteString("server {\n")
	b.WriteString("    listen 80;\n")
	b.WriteString("    server_name " + host + ";\n")
	if app.HTTPS {
		b.WriteString("    return 301 https://$host$request_uri;\n")
	}
	b.WriteString("}\n")
	if app.HTTPS {
		b.WriteString("\nserver {\n")
		b.WriteString("    listen 443 ssl http2;\n")
		b.WriteString("    server_name " + host + ";\n")
		certFile := app.CertFile
		keyFile := app.KeyFile
		if certFile == "" {
			certFile = "/etc/nginx/certs/" + id + ".fullchain.pem"
		}
		if keyFile == "" {
			keyFile = "/etc/nginx/certs/" + id + ".privkey.pem"
		}
		b.WriteString("    ssl_certificate     " + certFile + ";\n")
		b.WriteString("    ssl_certificate_key " + keyFile + ";\n")
		b.WriteString("    ssl_protocols TLSv1.2 TLSv1.3;\n")
		b.WriteString("    add_header Strict-Transport-Security \"max-age=31536000\" always;\n")
	} else {
		b.WriteString("\nserver {\n")
		b.WriteString("    listen 80;\n")
		b.WriteString("    server_name " + host + ";\n")
	}
	b.WriteString("    gzip on;\n")
	b.WriteString("    gzip_types text/css application/javascript application/json;\n")
	b.WriteString("    client_max_body_size 20m;\n")

	if app.Kind == "static" {
		root := "/var/www/os-apps/" + id + "/current"
		b.WriteString("    location " + prefix + " {\n")
		b.WriteString("        root " + root + ";\n")
		if app.SPA {
			b.WriteString("        try_files $uri $uri/ /index.html;\n")
		} else {
			b.WriteString("        try_files $uri $uri/ =404;\n")
		}
		b.WriteString("    }\n")
		b.WriteString("    location ~* \\.(js|css|png|jpg|jpeg|svg|woff2?)$ {\n")
		b.WriteString("        root " + root + ";\n")
		b.WriteString("        expires 30d;\n")
		b.WriteString("        add_header Cache-Control \"public, immutable\";\n")
		b.WriteString("    }\n")
	} else {
		b.WriteString("    upstream osapp_" + id + " {\n")
		b.WriteString("        server 127.0.0.1:" + fmt.Sprintf("%d", app.Port) + ";\n")
		b.WriteString("        keepalive 16;\n")
		b.WriteString("    }\n")
		b.WriteString("    location " + prefix + " {\n")
		b.WriteString("        proxy_pass http://osapp_" + id + ";\n")
		b.WriteString("        proxy_http_version 1.1;\n")
		b.WriteString("        proxy_set_header Host $host;\n")
		b.WriteString("        proxy_set_header X-Real-IP $remote_addr;\n")
		b.WriteString("        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n")
		b.WriteString("        proxy_set_header X-Forwarded-Proto $scheme;\n")
		b.WriteString("        proxy_connect_timeout 5s;\n")
		b.WriteString("        proxy_read_timeout 60s;\n")
		if app.WebSocket {
			b.WriteString("        proxy_set_header Upgrade $http_upgrade;\n")
			b.WriteString("        proxy_set_header Connection \"upgrade\";\n")
			b.WriteString("        proxy_buffering off;\n")
		}
		b.WriteString("    }\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// ValidateNginxConfig performs structural checks equivalent to a safe pre-flight
// before handing the generated file to nginx -t on a remote host.
func ValidateNginxConfig(cfg string) error {
	if !strings.Contains(cfg, "server {") || !strings.Contains(cfg, "server_name") {
		return fmt.Errorf("Nginx 配置缺少 server 块")
	}
	open := 0
	for _, line := range strings.Split(cfg, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, ch := range trimmed {
			switch ch {
			case '{':
				open++
			case '}':
				open--
				if open < 0 {
					return fmt.Errorf("Nginx 配置括号不匹配")
				}
			case '\r', '\x00':
				return fmt.Errorf("Nginx 配置包含非法控制字符")
			}
		}
	}
	if open != 0 {
		return fmt.Errorf("Nginx 配置括号不匹配")
	}
	return nil
}
