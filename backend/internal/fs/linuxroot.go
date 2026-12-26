package fs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const SeededMarker = ".seeded"

func isHiddenMeta(name string) bool {
	return name == SeededMarker || name == modeMetaFile
}

var linuxRootDirs = []string{
	"home/dev/projects/linux-web-os/src",
	"home/dev/projects/api-service",
	"home/dev/documents",
	"home/dev/scripts",
	"etc/nginx/conf.d",
	"var/log",
	"opt/apps",
	"tmp",
}

var envRootDirs = []string{
	"opt/dev-env",
	"usr/lib/jvm",
	"usr/local/lib/nodejs",
	"etc/profile.d",
	"etc/mysql/mysql.conf.d",
	"etc/redis",
	"etc/postgresql/16/main",
	"etc/docker",
	"etc/os-firewall",
	"var/lib/mysql",
	"var/lib/redis",
	"var/lib/postgresql/16/main",
	"var/lib/docker",
}

var linuxRootFiles = map[string]string{
	"home/dev/projects/linux-web-os/package.json":  "{\n  \"name\": \"linux-web-os\",\n  \"version\": \"1.0.0\",\n  \"private\": true,\n  \"scripts\": {\n    \"dev\": \"vite\",\n    \"build\": \"vite build\",\n    \"start\": \"node server.js\"\n  }\n}\n",
	"home/dev/projects/linux-web-os/README.md":     "# linux-web-os\n\n基于 Linux 的轻量级 Web 管理工作区。\n\n## 目录结构\n\n- src/ 核心服务源码\n- /etc/nginx/ 反向代理配置\n- /var/log/ 运行日志目录\n- /home/dev/scripts/ 常用运维脚本\n",
	"home/dev/projects/linux-web-os/src/server.ts": "import http from 'node:http';\n\nconst PORT = Number(process.env.PORT ?? 8080);\n\nconst server = http.createServer((req, res) => {\n  if (req.url === '/health') {\n    res.writeHead(200, { 'Content-Type': 'application/json' });\n    res.end(JSON.stringify({ status: 'ok', uptime: process.uptime() }));\n    return;\n  }\n\n  res.writeHead(200, { 'Content-Type': 'text/plain; charset=utf-8' });\n  res.end('Linux Bridge Agent Ready');\n});\n\nserver.listen(PORT, '0.0.0.0', () => {\n  console.log('Agent listening on :' + PORT);\n});\n",
	"home/dev/projects/api-service/app.py":         "from dataclasses import dataclass\nfrom pathlib import Path\nimport json\n\n\n@dataclass\nclass HostSnapshot:\n    hostname: str\n    kernel: str\n    load_avg: tuple[float, float, float]\n\n\ndef export_snapshot(target: Path, snapshot: HostSnapshot) -> None:\n    payload = {\n        \"hostname\": snapshot.hostname,\n        \"kernel\": snapshot.kernel,\n        \"loadAvg\": list(snapshot.load_avg),\n    }\n    target.write_text(json.dumps(payload, indent=2, ensure_ascii=False), encoding=\"utf-8\")\n\n\nif __name__ == \"__main__\":\n    info = HostSnapshot(\"node-01\", \"6.8.0-generic\", (0.42, 0.38, 0.31))\n    export_snapshot(Path(\"snapshot.json\"), info)\n    print(\"Snapshot exported.\")\n",
	"home/dev/projects/api-service/schema.sql":     "CREATE TABLE IF NOT EXISTS audit_events (\n  id BIGSERIAL PRIMARY KEY,\n  actor VARCHAR(64) NOT NULL,\n  action VARCHAR(32) NOT NULL,\n  target_path TEXT NOT NULL,\n  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()\n);\n\nCREATE INDEX IF NOT EXISTS idx_audit_events_created_at\n  ON audit_events (created_at DESC);\n",
	"home/dev/scripts/deploy.sh":                   "#!/usr/bin/env bash\nset -euo pipefail\n\nAPP_DIR=\"/opt/apps/web\"\nBACKUP_DIR=\"/tmp/web-backup\"\n\necho \"Preparing release...\"\nmkdir -p \"$BACKUP_DIR\"\nls -la \"$APP_DIR\"\necho \"Done.\"\n",
	"home/dev/documents/hosts.yaml":                "clusters:\n  - name: primary-shanghai\n    host: 10.20.1.12\n    port: 22\n    user: dev\n  - name: backup-beijing\n    host: 10.20.2.18\n    port: 22\n    user: dev\n",
	"etc/nginx/conf.d/default.conf":                "server {\n    listen 80;\n    server_name localhost;\n\n    location /api/ {\n        proxy_pass http://127.0.0.1:3000;\n        proxy_set_header Host $host;\n        proxy_set_header X-Real-IP $remote_addr;\n    }\n\n    location / {\n        root /opt/apps/web/dist;\n        try_files $uri $uri/ /index.html;\n    }\n}\n",
	"etc/hostname":                                 "linux-node-01\n",
	"var/log/syslog":                               "2026-12-26T08:12:04Z node-01 systemd[1]: Started Nginx HTTP Server.\n2026-12-26T08:12:05Z node-01 sshd[842]: Server listening on 0.0.0.0 port 22.\n2026-12-26T08:15:19Z node-01 agent[1120]: Filesystem bridge mounted at /.\n2026-12-26T09:02:41Z node-01 agent[1120]: Snapshot check completed cleanly.\n",
	"var/log/nginx-access.log":                     "10.0.0.5 - - [26/Dec/2026:10:01:12 +0000] \"GET /api/system/ping HTTP/1.1\" 200 42\n10.0.0.5 - - [26/Dec/2026:10:01:15 +0000] \"GET /api/fs/list?path=/home/dev HTTP/1.1\" 200 518\n10.0.0.8 - - [26/Dec/2026:10:04:03 +0000] \"GET /index.html HTTP/1.1\" 200 1024\n",
	"opt/apps/index.html":                          "<!doctype html>\n<html lang=\"zh-CN\">\n  <head>\n    <meta charset=\"UTF-8\" />\n    <title>Linux Service</title>\n  </head>\n  <body>\n    <main>\n      <h1>Service Running</h1>\n    </main>\n  </body>\n</html>\n",
	"opt/apps/style.css":                           ":root {\n  color-scheme: light dark;\n  --accent: #0067c0;\n}\n\nbody {\n  margin: 0;\n  font-family: system-ui, sans-serif;\n}\n",
}

func ensureEnvDirs(root string) error {
	for _, dir := range envRootDirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func SeedLinuxRoot(root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if err := ensureEnvDirs(root); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, SeededMarker)); err == nil {
		return nil
	}
	for _, dir := range linuxRootDirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			return err
		}
	}
	for rel, content := range linuxRootFiles {
		target := filepath.Join(root, filepath.FromSlash(rel))
		mode := os.FileMode(0o644)
		if filepath.Ext(rel) == ".sh" {
			mode = 0o755
		}
		if err := os.WriteFile(target, []byte(content), mode); err != nil {
			return err
		}
	}
	modes := map[string]string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if p == root || isHiddenMeta(info.Name()) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		vp := "/" + filepath.ToSlash(rel)
		mode := "644"
		if info.IsDir() {
			mode = "755"
		} else if filepath.Ext(info.Name()) == ".sh" {
			mode = "755"
		}
		modes[vp] = mode
		return nil
	})
	if err != nil {
		return err
	}
	data, err := json.Marshal(modes)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, modeMetaFile), data, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, SeededMarker), []byte(time.Now().UTC().Format(time.RFC3339Nano)), 0o644)
}
