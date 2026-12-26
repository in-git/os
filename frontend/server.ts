import express from 'express';
import http from 'node:http';
import fs from 'node:fs/promises';
import fsSync from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { createServer as createViteServer } from 'vite';

const PORT = Number(process.env.PORT || 47392);
const HOST = String(process.env.HOST || '127.0.0.1');
const DEV_SERVER_TOKEN = String(process.env.OS_DEV_SERVER_TOKEN || '');
const LOOPBACK = HOST === '127.0.0.1' || HOST === '::1' || HOST === 'localhost';
if (!LOOPBACK && !DEV_SERVER_TOKEN) {
  throw new Error('非本机监听必须设置 OS_DEV_SERVER_TOKEN，否则拒绝启动');
}
const BACKEND_URL = new URL(String(process.env.OS_BACKEND_URL || 'http://127.0.0.1:47391'));
const SANDBOX_ROOT = path.resolve(process.cwd(), '.linux-root');
const MAX_READ_BYTES = 2 * 1024 * 1024;
const MAX_UPLOAD_BYTES = 10 * 1024 * 1024;
const MAX_SEARCH_RESULTS = 120;

interface ApiResult<T> {
  ok: boolean;
  data?: T;
  error?: string;
}

function sendOk<T>(res: express.Response, data: T): void {
  const payload: ApiResult<T> = { ok: true, data };
  res.json(payload);
}

function sendErr(res: express.Response, status: number, message: string): void {
  const payload: ApiResult<never> = { ok: false, error: message };
  res.status(status).json(payload);
}

function forwardedHeaders(headers: http.IncomingHttpHeaders, clientIP: string): http.OutgoingHttpHeaders {
  const out: http.OutgoingHttpHeaders = { ...headers };
  const remote = String(headers['x-forwarded-for'] || '').trim();
  out['x-forwarded-for'] = (remote ? `${remote}, ` : '') + clientIP;
  return out;
}

function proxyApi(req: express.Request, res: express.Response): void {
  const upstream = http.request(
    {
      hostname: BACKEND_URL.hostname,
      port: BACKEND_URL.port || 80,
      path: req.originalUrl,
      method: req.method,
      headers: forwardedHeaders(req.headers, req.socket.remoteAddress || '127.0.0.1'),
    },
    (response) => {
      res.writeHead(response.statusCode || 502, response.headers);
      response.pipe(res);
    }
  );
  upstream.on('error', () => {
    if (!res.headersSent) sendErr(res, 502, '后端服务不可用');
    else res.end();
  });
  req.pipe(upstream);
}

function proxyUpgrade(req: http.IncomingMessage, socket: import('node:stream').Duplex, head: Buffer): void {
  const upstream = http.request({
    hostname: BACKEND_URL.hostname,
    port: BACKEND_URL.port || 80,
    path: req.url || '/',
    method: 'GET',
    headers: forwardedHeaders(req.headers, req.socket?.remoteAddress || '127.0.0.1'),
  });
  upstream.on('upgrade', (response, upSocket, upHead) => {
    const lines = [`HTTP/1.1 ${response.statusCode || 101} ${response.statusMessage || 'Switching Protocols'}`];
    for (const [key, value] of Object.entries(response.headers)) {
      if (value !== undefined) lines.push(`${key}: ${Array.isArray(value) ? value.join(', ') : value}`);
    }
    socket.write(lines.join('\r\n') + '\r\n\r\n');
    if (upHead.length) socket.write(upHead);
    upSocket.pipe(socket);
    socket.pipe(upSocket);
  });
  upstream.on('error', () => socket.destroy());
  upstream.end();
}

function normalizeVirtualPath(input?: string): string {
  const raw = (input || '/').replace(/\\/g, '/').trim();
  const collapsed = raw.startsWith('/') ? raw : `/${raw}`;
  const normalized = path.posix.normalize(collapsed);
  if (!normalized.startsWith('/')) return '/';
  return normalized.length > 1 && normalized.endsWith('/')
    ? normalized.slice(0, -1)
    : normalized;
}

function resolveSafePath(virtualPath?: string): { vpath: string; realPath: string } {
  const vpath = normalizeVirtualPath(virtualPath);
  const relative = vpath.replace(/^\/+/, '');
  const realPath = path.resolve(SANDBOX_ROOT, relative);
  if (realPath !== SANDBOX_ROOT && !realPath.startsWith(SANDBOX_ROOT + path.sep)) {
    throw new Error('路径超出允许范围');
  }
  return { vpath, realPath };
}

function isValidEntryName(name: string): boolean {
  if (!name || name === '.' || name === '..') return false;
  if (name.includes('/') || name.includes('\\') || name.includes('\0')) return false;
  return name.length <= 255;
}

function formatOctalMode(mode: number): string {
  return (mode & 0o777).toString(8).padStart(3, '0');
}

async function seedSandbox(): Promise<void> {
  const marker = path.join(SANDBOX_ROOT, '.seeded');
  if (fsSync.existsSync(marker)) return;

  const dirs = [
    'home/dev/projects/linux-web-os',
    'home/dev/projects/linux-web-os/src',
    'home/dev/projects/api-service',
    'home/dev/documents',
    'home/dev/scripts',
    'etc/nginx/conf.d',
    'var/log',
    'opt/apps',
    'tmp',
  ];

  for (const dir of dirs) {
    await fs.mkdir(path.join(SANDBOX_ROOT, dir), { recursive: true });
  }

  const files: Record<string, string> = {
    'home/dev/projects/linux-web-os/package.json': JSON.stringify(
      {
        name: 'linux-web-os',
        version: '1.0.0',
        private: true,
        scripts: {
          dev: 'vite',
          build: 'vite build',
          start: 'node server.js',
        },
      },
      null,
      2
    ),
    'home/dev/projects/linux-web-os/README.md': `# linux-web-os

基于 Linux 的轻量级 Web 管理工作区。

## 目录结构

- \`src/\` 核心服务源码
- \`/etc/nginx/\` 反向代理配置
- \`/var/log/\` 运行日志目录
- \`/home/dev/scripts/\` 常用运维脚本
`,
    'home/dev/projects/linux-web-os/src/server.ts': `import http from 'node:http';

const PORT = Number(process.env.PORT ?? 8080);

const server = http.createServer((req, res) => {
  if (req.url === '/health') {
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify({ status: 'ok', uptime: process.uptime() }));
    return;
  }

  res.writeHead(200, { 'Content-Type': 'text/plain; charset=utf-8' });
  res.end('Linux Bridge Agent Ready');
});

server.listen(PORT, '0.0.0.0', () => {
  console.log(\`Agent listening on :\${PORT}\`);
});
`,
    'home/dev/projects/api-service/app.py': `from dataclasses import dataclass
from pathlib import Path
import json


@dataclass
class HostSnapshot:
    hostname: str
    kernel: str
    load_avg: tuple[float, float, float]


def export_snapshot(target: Path, snapshot: HostSnapshot) -> None:
    payload = {
        "hostname": snapshot.hostname,
        "kernel": snapshot.kernel,
        "loadAvg": list(snapshot.load_avg),
    }
    target.write_text(json.dumps(payload, indent=2, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    info = HostSnapshot("node-01", "6.8.0-generic", (0.42, 0.38, 0.31))
    export_snapshot(Path("snapshot.json"), info)
    print("Snapshot exported.")
`,
    'home/dev/projects/api-service/schema.sql': `CREATE TABLE IF NOT EXISTS audit_events (
  id BIGSERIAL PRIMARY KEY,
  actor VARCHAR(64) NOT NULL,
  action VARCHAR(32) NOT NULL,
  target_path TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_events_created_at
  ON audit_events (created_at DESC);
`,
    'home/dev/scripts/deploy.sh': `#!/usr/bin/env bash
set -euo pipefail

APP_DIR="/opt/apps/web"
BACKUP_DIR="/tmp/web-backup"

echo "Preparing release..."
mkdir -p "$BACKUP_DIR"
ls -la "$APP_DIR"
echo "Done."
`,
    'home/dev/documents/hosts.yaml': `clusters:
  - name: primary-shanghai
    host: 10.20.1.12
    port: 22
    user: dev
  - name: backup-beijing
    host: 10.20.2.18
    port: 22
    user: dev
`,
    'etc/nginx/conf.d/default.conf': `server {
    listen 80;
    server_name localhost;

    location /api/ {
        proxy_pass http://127.0.0.1:47391;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
    }

    location / {
        root /opt/apps/web/dist;
        try_files $uri $uri/ /index.html;
    }
}
`,
    'etc/hostname': 'linux-node-01\n',
    'var/log/syslog': `2026-12-26T08:12:04Z node-01 systemd[1]: Started Nginx HTTP Server.
2026-12-26T08:12:05Z node-01 sshd[842]: Server listening on 0.0.0.0 port 22.
2026-12-26T08:15:19Z node-01 agent[1120]: Filesystem bridge mounted at /.
2026-12-26T09:02:41Z node-01 agent[1120]: Snapshot check completed cleanly.
`,
    'var/log/nginx-access.log': `10.0.0.5 - - [26/Dec/2026:10:01:12 +0000] "GET /api/system/ping HTTP/1.1" 200 42
10.0.0.5 - - [26/Dec/2026:10:01:15 +0000] "GET /api/fs/list?path=/home/dev HTTP/1.1" 200 518
10.0.0.8 - - [26/Dec/2026:10:04:03 +0000] "GET /index.html HTTP/1.1" 200 1024
`,
    'opt/apps/index.html': `<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="UTF-8" />
    <title>Linux Service</title>
  </head>
  <body>
    <main>
      <h1>Service Running</h1>
    </main>
  </body>
</html>
`,
    'opt/apps/style.css': `:root {
  color-scheme: light dark;
  --accent: #0067c0;
}

body {
  margin: 0;
  font-family: system-ui, sans-serif;
}
`,
    '.seeded': new Date().toISOString(),
  };

  for (const [rel, content] of Object.entries(files)) {
    const target = path.join(SANDBOX_ROOT, rel);
    await fs.mkdir(path.dirname(target), { recursive: true });
    await fs.writeFile(target, content, 'utf-8');
  }
}

async function buildEntryInfo(vpath: string, realPath: string, name: string) {
  const stat = await fs.lstat(realPath);
  const type = stat.isDirectory() ? 'directory' : stat.isSymbolicLink() ? 'symlink' : 'file';
  return {
    name,
    path: vpath,
    type,
    size: stat.isDirectory() ? 0 : stat.size,
    modifiedAt: stat.mtime.toISOString(),
    createdAt: stat.birthtime.toISOString(),
    mode: formatOctalMode(stat.mode),
    owner: 'dev',
    group: 'dev',
    ext: type === 'file' ? path.posix.extname(name).toLowerCase() : '',
  };
}

function tokenizeArgs(line: string): string[] {
  const tokens: string[] = [];
  let current = '';
  let quote: '"' | "'" | null = null;
  for (let i = 0; i < line.length; i += 1) {
    const ch = line[i];
    if (quote) {
      if (ch === quote) {
        quote = null;
      } else {
        current += ch;
      }
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      continue;
    }
    if (/\s/.test(ch)) {
      if (current) {
        tokens.push(current);
        current = '';
      }
      continue;
    }
    current += ch;
  }
  if (current) tokens.push(current);
  return tokens;
}

function resolveTerminalPath(cwd: string, target?: string): string {
  if (!target || target === '~') return '/home/dev';
  if (target.startsWith('/')) return normalizeVirtualPath(target);
  return normalizeVirtualPath(path.posix.join(cwd, target));
}

async function runSafeCommand(
  rawCommand: string,
  cwdInput: string
): Promise<{ stdout: string; stderr: string; exitCode: number; cwd: string }> {
  const cwd = normalizeVirtualPath(cwdInput || '/home/dev');
  const trimmed = rawCommand.trim();
  if (!trimmed) {
    return { stdout: '', stderr: '', exitCode: 0, cwd };
  }

  const tokens = tokenizeArgs(trimmed);
  const cmd = tokens[0];
  const args = tokens.slice(1);

  try {
    switch (cmd) {
      case 'pwd':
        return { stdout: cwd, stderr: '', exitCode: 0, cwd };

      case 'whoami':
        return { stdout: 'dev', stderr: '', exitCode: 0, cwd };

      case 'hostname':
        return { stdout: 'linux-node-01', stderr: '', exitCode: 0, cwd };

      case 'uname': {
        if (args.includes('-a')) {
          return {
            stdout: 'Linux linux-node-01 6.8.0-generic #42-Ubuntu SMP x86_64 GNU/Linux',
            stderr: '',
            exitCode: 0,
            cwd,
          };
        }
        return { stdout: 'Linux', stderr: '', exitCode: 0, cwd };
      }

      case 'date':
        return { stdout: new Date().toLocaleString('zh-CN', { hour12: false }), stderr: '', exitCode: 0, cwd };

      case 'echo':
        return { stdout: args.join(' '), stderr: '', exitCode: 0, cwd };

      case 'help':
        return {
          stdout: '可用命令: ls, cd, pwd, cat, head, tail, mkdir, touch, rm, cp, mv, echo, find, grep, stat, uname, whoami, hostname, date, df, free, clear',
          stderr: '',
          exitCode: 0,
          cwd,
        };

      case 'df':
        return {
          stdout: [
            'Filesystem      Size  Used Avail Use% Mounted on',
            '/dev/vda1        80G   24G   56G  30% /',
            '/dev/vdb1       200G   62G  138G  31% /home',
            'tmpfs           7.8G  128M  7.7G   2% /tmp',
          ].join('\n'),
          stderr: '',
          exitCode: 0,
          cwd,
        };

      case 'free':
        return {
          stdout: [
            '              total        used        free      shared  buff/cache   available',
            'Mem:           16Gi       4.2Gi       8.9Gi       240Mi       2.9Gi        11Gi',
            'Swap:         4.0Gi          0B       4.0Gi',
          ].join('\n'),
          stderr: '',
          exitCode: 0,
          cwd,
        };

      case 'cd': {
        const nextV = resolveTerminalPath(cwd, args[0]);
        const { realPath } = resolveSafePath(nextV);
        const st = await fs.stat(realPath);
        if (!st.isDirectory()) {
          return { stdout: '', stderr: `cd: ${args[0]}: 不是目录`, exitCode: 1, cwd };
        }
        return { stdout: '', stderr: '', exitCode: 0, cwd: nextV };
      }

      case 'ls': {
        const flags = args.filter((a) => a.startsWith('-')).join('');
        const targetArg = args.find((a) => !a.startsWith('-'));
        const showAll = flags.includes('a');
        const longFmt = flags.includes('l');
        const targetV = resolveTerminalPath(cwd, targetArg || '.');
        const { realPath } = resolveSafePath(targetV);
        const names = await fs.readdir(realPath);
        const filtered = names.filter((n) => (showAll ? true : !n.startsWith('.'))).sort();
        if (!longFmt) {
          return { stdout: filtered.join('  '), stderr: '', exitCode: 0, cwd };
        }
        const rows: string[] = [];
        for (const name of filtered) {
          const itemReal = path.join(realPath, name);
          const st = await fs.lstat(itemReal);
          const typeChar = st.isDirectory() ? 'd' : st.isSymbolicLink() ? 'l' : '-';
          const mode = formatOctalMode(st.mode);
          const sizeStr = String(st.size).padStart(8, ' ');
          const mtime = st.mtime.toISOString().slice(0, 16).replace('T', ' ');
          rows.push(`${typeChar} ${mode} dev dev ${sizeStr} ${mtime} ${name}`);
        }
        return { stdout: rows.join('\n'), stderr: '', exitCode: 0, cwd };
      }

      case 'cat':
      case 'head':
      case 'tail': {
        const fileArg = args.find((a) => !a.startsWith('-'));
        if (!fileArg) {
          return { stdout: '', stderr: `${cmd}: 缺少文件路径`, exitCode: 1, cwd };
        }
        const { realPath } = resolveSafePath(resolveTerminalPath(cwd, fileArg));
        const st = await fs.stat(realPath);
        if (st.isDirectory()) {
          return { stdout: '', stderr: `${cmd}: ${fileArg}: 是一个目录`, exitCode: 1, cwd };
        }
        const text = await fs.readFile(realPath, 'utf-8');
        if (cmd === 'cat') {
          return { stdout: text.slice(0, 16000), stderr: '', exitCode: 0, cwd };
        }
        const lines = text.split('\n');
        const count = 10;
        const sliced = cmd === 'head' ? lines.slice(0, count) : lines.slice(-count);
        return { stdout: sliced.join('\n'), stderr: '', exitCode: 0, cwd };
      }

      case 'mkdir': {
        const targets = args.filter((a) => !a.startsWith('-'));
        if (!targets.length) {
          return { stdout: '', stderr: 'mkdir: 缺少目录名', exitCode: 1, cwd };
        }
        for (const t of targets) {
          const { realPath } = resolveSafePath(resolveTerminalPath(cwd, t));
          await fs.mkdir(realPath, { recursive: true });
        }
        return { stdout: '', stderr: '', exitCode: 0, cwd };
      }

      case 'touch': {
        const targets = args.filter((a) => !a.startsWith('-'));
        if (!targets.length) {
          return { stdout: '', stderr: 'touch: 缺少文件名', exitCode: 1, cwd };
        }
        for (const t of targets) {
          const { realPath } = resolveSafePath(resolveTerminalPath(cwd, t));
          await fs.mkdir(path.dirname(realPath), { recursive: true });
          const handle = await fs.open(realPath, 'a');
          await handle.close();
        }
        return { stdout: '', stderr: '', exitCode: 0, cwd };
      }

      case 'rm': {
        const recursive = args.some((a) => a.includes('r') || a.includes('R'));
        const targets = args.filter((a) => !a.startsWith('-'));
        if (!targets.length) {
          return { stdout: '', stderr: 'rm: 缺少目标路径', exitCode: 1, cwd };
        }
        for (const t of targets) {
          const { vpath, realPath } = resolveSafePath(resolveTerminalPath(cwd, t));
          if (vpath === '/') {
            return { stdout: '', stderr: 'rm: 不能删除根目录', exitCode: 1, cwd };
          }
          await fs.rm(realPath, { recursive, force: false });
        }
        return { stdout: '', stderr: '', exitCode: 0, cwd };
      }

      case 'mv':
      case 'cp': {
        const targets = args.filter((a) => !a.startsWith('-'));
        if (targets.length < 2) {
          return { stdout: '', stderr: `${cmd}: 需要源路径与目标路径`, exitCode: 1, cwd };
        }
        const src = resolveSafePath(resolveTerminalPath(cwd, targets[0]));
        const dst = resolveSafePath(resolveTerminalPath(cwd, targets[1]));
        if (src.vpath === '/') {
          return { stdout: '', stderr: `${cmd}: 不能操作根目录`, exitCode: 1, cwd };
        }
        if (cmd === 'mv') {
          await fs.rename(src.realPath, dst.realPath);
        } else {
          await fs.cp(src.realPath, dst.realPath, { recursive: true });
        }
        return { stdout: '', stderr: '', exitCode: 0, cwd };
      }

      case 'stat': {
        const targetArg = args[0];
        if (!targetArg) {
          return { stdout: '', stderr: 'stat: 缺少目标路径', exitCode: 1, cwd };
        }
        const { vpath, realPath } = resolveSafePath(resolveTerminalPath(cwd, targetArg));
        const info = await buildEntryInfo(vpath, realPath, path.posix.basename(vpath) || '/');
        return {
          stdout: [
            `  Path: ${info.path}`,
            `  Type: ${info.type}`,
            `  Size: ${info.size} bytes`,
            `  Mode: ${info.mode} (${info.owner}:${info.group})`,
            `Modify: ${info.modifiedAt}`,
          ].join('\n'),
          stderr: '',
          exitCode: 0,
          cwd,
        };
      }

      case 'find': {
        const baseV = resolveTerminalPath(cwd, args[0] && !args[0].startsWith('-') ? args[0] : '.');
        const { realPath } = resolveSafePath(baseV);
        const found: string[] = [];
        const walk = async (dirReal: string, dirV: string) => {
          if (found.length >= 60) return;
          const entries = await fs.readdir(dirReal, { withFileTypes: true });
          for (const entry of entries) {
            if (entry.name === '.seeded') continue;
            const childV = dirV === '/' ? `/${entry.name}` : `${dirV}/${entry.name}`;
            found.push(childV);
            if (found.length >= 60) return;
            if (entry.isDirectory()) {
              await walk(path.join(dirReal, entry.name), childV);
            }
          }
        };
        await walk(realPath, baseV);
        return { stdout: found.join('\n'), stderr: '', exitCode: 0, cwd };
      }

      case 'grep': {
        const pattern = args[0];
        const fileArg = args[1];
        if (!pattern || !fileArg) {
          return { stdout: '', stderr: 'grep: 用法 grep <关键词> <文件>', exitCode: 1, cwd };
        }
        const { realPath } = resolveSafePath(resolveTerminalPath(cwd, fileArg));
        const text = await fs.readFile(realPath, 'utf-8');
        const matched = text
          .split('\n')
          .map((line, idx) => ({ line, num: idx + 1 }))
          .filter((item) => item.line.includes(pattern))
          .map((item) => `${item.num}: ${item.line}`);
        return { stdout: matched.join('\n'), stderr: '', exitCode: matched.length ? 0 : 1, cwd };
      }

      default:
        return { stdout: '', stderr: `${cmd}: 未找到命令`, exitCode: 127, cwd };
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : '执行失败';
    return { stdout: '', stderr: msg, exitCode: 1, cwd };
  }
}

interface FirewallRule {
  id: string;
  direction: 'ingress' | 'egress';
  port: number;
  portEnd: number;
  protocol: 'tcp' | 'udp';
  action: 'accept' | 'drop' | 'reject';
  addresses: string[];
  comment: string;
  enabled: boolean;
  priority: number;
  builtin: boolean;
  updatedAt: string;
}

interface ListeningPort {
  port: number;
  protocol: string;
  address: string;
  process: string;
  state: string;
  exposed: boolean;
}

interface FirewallChange {
  id: number;
  actor: string;
  action: string;
  target: string;
  status: number;
  error: string;
  createdAt: string;
  before?: FirewallRule[];
  after?: FirewallRule[];
}

interface FirewallState {
  defaultInput: 'drop' | 'accept';
  defaultOutput: 'drop' | 'accept';
  rules: FirewallRule[];
  changes: FirewallChange[];
  version: number;
  updatedAt: string;
}

const FIREWALL_ADMIN_PORTS = [22, 47391];
const FIREWALL_SENSITIVE_PORTS = new Set([22, 3389, 3306, 5432, 6379, 27017, 9200]);
let firewallWriteQueue: Promise<unknown> = Promise.resolve();

function firewallDir(): string {
  return path.join(SANDBOX_ROOT, 'etc', 'os-firewall');
}

function defaultFirewallRules(): FirewallRule[] {
  const now = new Date().toISOString();
  return FIREWALL_ADMIN_PORTS.map((port, index) => ({
    id: `builtin-${port}`,
    direction: 'ingress' as const,
    port,
    portEnd: port,
    protocol: 'tcp' as const,
    action: 'accept' as const,
    addresses: [],
    comment: port === 22 ? 'SSH 管理' : '管理服务',
    enabled: true,
    priority: index,
    builtin: true,
    updatedAt: now,
  }));
}

async function loadFirewallState(): Promise<FirewallState> {
  const statePath = path.join(firewallDir(), 'rules.json');
  const changesPath = path.join(firewallDir(), 'changes.json');
  let rules: FirewallRule[] = [];
  let defaultInput: 'drop' | 'accept' = 'drop';
  let defaultOutput: 'drop' | 'accept' = 'accept';
  let changes: FirewallChange[] = [];
  let version = 1;
  try {
    const raw = JSON.parse(await fs.readFile(statePath, 'utf8'));
    rules = Array.isArray(raw.rules) ? raw.rules : [];
    defaultInput = raw.defaultInput === 'accept' ? 'accept' : 'drop';
    defaultOutput = raw.defaultOutput === 'drop' ? 'drop' : 'accept';
    version = Number(raw.version) || 1;
  } catch {
    rules = defaultFirewallRules();
  }
  try {
    const rawChanges = JSON.parse(await fs.readFile(changesPath, 'utf8'));
    if (Array.isArray(rawChanges)) changes = rawChanges;
  } catch {
    changes = [];
  }
  return { defaultInput, defaultOutput, rules, changes, version, updatedAt: new Date().toISOString() };
}

function buildNftScript(rules: FirewallRule[], inputPolicy: string, outputPolicy: string): string {
  const sorted = [...rules].sort((a, b) => a.priority - b.priority || a.id.localeCompare(b.id));
  const linesFor = (direction: string, chain: string, addrField: string) =>
    sorted.filter((r) => r.enabled && r.direction === direction).flatMap((r) => {
      const port = r.portEnd === r.port ? String(r.port) : `${r.port}-${r.portEnd}`;
      const expr = `${r.protocol} dport ${port}`;
      const action = r.action === 'reject' ? 'reject with icmpx type host-unreachable' : r.action;
      const v4 = r.addresses.filter((a) => !a.includes(':'));
      const v6 = r.addresses.filter((a) => a.includes(':'));
      if (r.addresses.length === 0) {
        return [`add rule inet os_firewall ${chain} ${expr} ${action} comment "osfw:${r.id}"`];
      }
      const out: string[] = [];
      if (v4.length) out.push(`add rule inet os_firewall ${chain} ${expr} ip ${addrField} { ${v4.join(', ')} } ${action} comment "osfw:${r.id}#4"`);
      if (v6.length) out.push(`add rule inet os_firewall ${chain} ${expr} ip6 ${addrField} { ${v6.join(', ')} } ${action} comment "osfw:${r.id}#6"`);
      return out;
    });
  return [
    'add table inet os_firewall',
    'flush table inet os_firewall',
    `add chain inet os_firewall input { type filter hook input priority 0; policy ${inputPolicy}; }`,
    `add chain inet os_firewall output { type filter hook output priority 0; policy ${outputPolicy}; }`,
    'add rule inet os_firewall input iifname "lo" accept comment "osfw:sys:lo"',
    'add rule inet os_firewall input ct state established,related accept comment "osfw:sys:ct"',
    'add rule inet os_firewall output oifname "lo" accept comment "osfw:sys:lo"',
    'add rule inet os_firewall output ct state established,related accept comment "osfw:sys:ct"',
    ...linesFor('ingress', 'input', 'saddr'),
    ...linesFor('egress', 'output', 'daddr'),
    '',
  ].join('\n');
}

async function saveFirewallState(state: FirewallState): Promise<void> {
  await fs.mkdir(firewallDir(), { recursive: true });
  await fs.writeFile(
    path.join(firewallDir(), 'rules.json'),
    JSON.stringify({ defaultInput: state.defaultInput, defaultOutput: state.defaultOutput, rules: state.rules, version: state.version, updatedAt: state.updatedAt }, null, 2),
    'utf8'
  );
  await fs.writeFile(path.join(firewallDir(), 'changes.json'), JSON.stringify(state.changes.slice(0, 100), null, 2), 'utf8');
  await fs.writeFile(path.join(SANDBOX_ROOT, 'etc', 'nftables.conf'), buildNftScript(state.rules, state.defaultInput, state.defaultOutput), 'utf8');
}

function validateFirewallRule(input: any): string | null {
  if (!input || typeof input !== 'object') return '请求格式无效';
  if (input.direction !== 'ingress' && input.direction !== 'egress') return '方向无效';
  if (input.protocol !== 'tcp' && input.protocol !== 'udp') return '协议无效';
  if (input.action !== 'accept' && input.action !== 'drop' && input.action !== 'reject') return '动作无效';
  const port = Number(input.port);
  const portEnd = Number(input.portEnd || input.port);
  if (!Number.isInteger(port) || port < 1 || port > 65535) return '起始端口需在 1-65535 之间';
  if (!Number.isInteger(portEnd) || portEnd < port || portEnd > 65535) return '结束端口需大于或等于起始端口且不超过 65535';
  const addresses = Array.isArray(input.addresses) ? input.addresses : [];
  if (addresses.length > 20) return 'IP 地址最多 20 个';
  for (const raw of addresses) {
    const addr = String(raw).trim();
    if (!addr) continue;
    if (addr.includes('/')) {
      const [ip, bits] = addr.split('/');
      if (!net.isIP(ip) || !/^\d+$/.test(bits) || Number(bits) > (net.isIP(ip) === 6 ? 128 : 32)) return `IP 段格式无效: ${addr}`;
    } else if (!net.isIP(addr)) {
      return `IP 地址格式无效: ${addr}`;
    }
  }
  const comment = String(input.comment ?? '');
  if (comment.length > 64 || !/^[\p{Script=Han}a-zA-Z0-9 _.-]*$/u.test(comment)) return '备注最多 64 字符，仅支持中英文、数字、空格及 -_.';
  return null;
}

function ruleKey(r: FirewallRule): string {
  return `${r.direction}|${r.protocol}|${r.port}-${r.portEnd}|${r.action}|${[...r.addresses].sort().join(',')}`;
}

function addressMatches(addr: string, clientIP: string): boolean {
  if (!addr) return true;
  const ip = net.isIP(clientIP);
  if (!ip) return false;
  if (addr.includes('/')) {
    const [base, bits] = addr.split('/');
    const baseIP = net.isIP(base);
    if (!baseIP || (baseIP === 6) !== (ip === 6)) return false;
    const prefix = Number(bits);
    const toBig = (value: string): bigint => {
      if (net.isIP(value) === 4) {
        return value.split('.').reduce((acc, oct) => (acc << 8n) | BigInt(oct), 0n);
      }
      const [head, tail = ''] = value.split('::');
      const left = head ? head.split(':') : [];
      const right = tail ? tail.split(':') : [];
      const groups = [...left, ...Array(Math.max(0, 8 - left.length - right.length)).fill('0'), ...right];
      return groups.reduce((acc, g) => (acc << 16n) | BigInt(parseInt(g, 16) || 0), 0n);
    };
    const width = ip === 6 ? 128 : 32;
    const shift = BigInt(width - prefix);
    return (toBig(clientIP) >> shift) === (toBig(base) >> shift);
  }
  return net.isIP(addr) === ip && addr === clientIP;
}

function checkFirewallSelfLock(rules: FirewallRule[], inputPolicy: string, clientIP: string): string | null {
  const sorted = [...rules].sort((a, b) => a.priority - b.priority || a.id.localeCompare(b.id));
  for (const port of FIREWALL_ADMIN_PORTS) {
    let allowed = false;
    for (const rule of sorted) {
      if (rule.direction !== 'ingress' || !rule.enabled || port < rule.port || port > rule.portEnd) continue;
      const matched = rule.addresses.length === 0 || rule.addresses.some((a) => addressMatches(a, clientIP));
      if (!matched) continue;
      if (rule.action === 'accept') { allowed = true; break; }
      return `规则将阻断管理端口 ${port}，已拒绝应用`;
    }
    if (!allowed && inputPolicy === 'drop') return `缺少管理端口 ${port} 的放行规则，已拒绝应用`;
  }
  return null;
}

function riskyFirewallRule(r: FirewallRule): boolean {
  if (r.direction !== 'ingress' || r.action !== 'accept') return false;
  const range = r.portEnd !== r.port;
  if (!FIREWALL_SENSITIVE_PORTS.has(r.port) && !range) return false;
  return r.addresses.length === 0 || r.addresses.some((a) => a === '0.0.0.0/0' || a === '::/0');
}

function firewallPorts(rules: FirewallRule[]): ListeningPort[] {
  const ports: ListeningPort[] = [
    { port: 22, protocol: 'tcp', address: '0.0.0.0', process: 'sshd', state: 'LISTEN', exposed: false },
    { port: 80, protocol: 'tcp', address: '0.0.0.0', process: 'nginx', state: 'LISTEN', exposed: false },
    { port: 443, protocol: 'tcp', address: '0.0.0.0', process: 'nginx', state: 'LISTEN', exposed: false },
    { port: 47391, protocol: 'tcp', address: '127.0.0.1', process: 'os-backend', state: 'LISTEN', exposed: false },
    { port: 47392, protocol: 'tcp', address: '0.0.0.0', process: 'node', state: 'LISTEN', exposed: false },
  ];
  const sorted = [...rules].sort((a, b) => a.priority - b.priority);
  for (const item of ports) {
    if (item.address === '127.0.0.1' || item.address === '::1') { item.exposed = false; continue; }
    const allow = sorted.find((r) => r.enabled && r.direction === 'ingress' && r.protocol === item.protocol && item.port >= r.port && item.port <= r.portEnd);
    item.exposed = !(allow && allow.action === 'accept' && allow.addresses.length === 0);
  }
  return ports;
}

function registerFirewallApi(app: express.Express): void {
  const clientIP = (req: express.Request) => String(req.socket.remoteAddress || '127.0.0.1').replace(/^::ffff:/, '');
  const serialize = (state: FirewallState) => ({
    status: {
      mode: 'simulated',
      host: 'linux-node-01',
      defaultInput: state.defaultInput,
      defaultOutput: state.defaultOutput,
      ruleCount: state.rules.length,
      portCount: firewallPorts(state.rules).length,
      canApply: true,
      version: state.version,
      updatedAt: state.updatedAt,
    },
    rules: [...state.rules].sort((a, b) => a.priority - b.priority || a.id.localeCompare(b.id)),
  });

  const mutate = (handler: (state: FirewallState, req: express.Request) => Promise<{ error: string; status?: number } | { data: unknown }>) => {
    return async (req: express.Request, res: express.Response) => {
      firewallWriteQueue = firewallWriteQueue.then(async () => {
        const state = await loadFirewallState();
        const before = JSON.parse(JSON.stringify(state.rules));
        const result = await handler(state, req);
        if ('error' in result) {
          sendErr(res, result.status || 400, result.error || '操作失败');
          return;
        }
        state.version += 1;
        state.updatedAt = new Date().toISOString();
        state.changes.unshift({
          id: (state.changes[0]?.id || 0) + 1,
          actor: 'dev',
          action: String(req.method),
          target: req.path,
          status: 200,
          error: '',
          createdAt: state.updatedAt,
          before,
          after: state.rules,
        });
        await saveFirewallState(state);
        sendOk(res, result.data);
      }).catch((err) => {
        sendErr(res, 400, err instanceof Error ? err.message : '操作失败');
      });
      await firewallWriteQueue;
    };
  };

  app.get('/api/firewall/status', async (_req, res) => {
    const state = await loadFirewallState();
    sendOk(res, serialize(state).status);
  });
  app.get('/api/firewall/rules', async (_req, res) => {
    const state = await loadFirewallState();
    sendOk(res, serialize(state).rules);
  });
  app.get('/api/firewall/ports', async (_req, res) => {
    const state = await loadFirewallState();
    sendOk(res, firewallPorts(state.rules));
  });
  app.get('/api/firewall/changes', async (_req, res) => {
    const state = await loadFirewallState();
    sendOk(res, state.changes.slice(0, 50));
  });

  app.post('/api/firewall/rules', mutate(async (state, req) => {
    const body = req.body ?? {};
    const err = validateFirewallRule(body);
    if (err) return { error: err, status: 400 };
    if (state.rules.length >= 200) return { error: '规则数量超过上限', status: 422 };
    const candidate: FirewallRule = {
      id: `fw-${Date.now()}-${Math.floor(Math.random() * 10000)}`,
      direction: body.direction,
      port: Number(body.port),
      portEnd: Number(body.portEnd || body.port),
      protocol: body.protocol,
      action: body.action,
      addresses: (Array.isArray(body.addresses) ? body.addresses : []).map((a: any) => String(a).trim()).filter(Boolean),
      comment: String(body.comment ?? ''),
      enabled: body.enabled !== false,
      priority: state.rules.length + 1,
      builtin: false,
      updatedAt: new Date().toISOString(),
    };
    if (state.rules.some((r) => ruleKey(r) === ruleKey(candidate))) return { error: '已存在相同规则', status: 409 };
    if (riskyFirewallRule(candidate) && body.confirm !== true) return { error: '开放高危端口需确认', status: 422 };
    const next = [...state.rules, candidate];
    const lockErr = checkFirewallSelfLock(next, state.defaultInput, clientIP(req));
    if (lockErr) return { error: lockErr, status: 409 };
    state.rules = next;
    return { data: { rule: candidate, version: state.version + 1, updatedAt: state.updatedAt } };
  }));

  app.put('/api/firewall/rules/:id', mutate(async (state, req) => {
    const body = req.body ?? {};
    const err = validateFirewallRule(body);
    if (err) return { error: err, status: 400 };
    const old = state.rules.find((r) => r.id === req.params.id);
    if (!old) return { error: '规则不存在', status: 404 };
    const candidate: FirewallRule = {
      ...old,
      direction: body.direction,
      port: Number(body.port),
      portEnd: Number(body.portEnd || body.port),
      protocol: body.protocol,
      action: body.action,
      addresses: (Array.isArray(body.addresses) ? body.addresses : []).map((a: any) => String(a).trim()).filter(Boolean),
      comment: String(body.comment ?? ''),
      enabled: body.enabled !== false,
      updatedAt: new Date().toISOString(),
    };
    if (state.rules.some((r) => r.id !== candidate.id && ruleKey(r) === ruleKey(candidate))) return { error: '已存在相同规则', status: 409 };
    if (riskyFirewallRule(candidate) && body.confirm !== true) return { error: '开放高危端口需确认', status: 422 };
    const next = state.rules.map((r) => (r.id === candidate.id ? candidate : r));
    const lockErr = checkFirewallSelfLock(next, state.defaultInput, clientIP(req));
    if (lockErr) return { error: lockErr, status: 409 };
    state.rules = next;
    return { data: { rule: candidate, version: state.version + 1, updatedAt: state.updatedAt } };
  }));

  app.patch('/api/firewall/rules/:id', mutate(async (state, req) => {
    const old = state.rules.find((r) => r.id === req.params.id);
    if (!old) return { error: '规则不存在', status: 404 };
    const candidate = { ...old, enabled: Boolean(req.body?.enabled), updatedAt: new Date().toISOString() };
    const next = state.rules.map((r) => (r.id === candidate.id ? candidate : r));
    const lockErr = checkFirewallSelfLock(next, state.defaultInput, clientIP(req));
    if (lockErr) return { error: lockErr, status: 409 };
    state.rules = next;
    return { data: { rule: candidate, version: state.version + 1, updatedAt: state.updatedAt } };
  }));

  app.delete('/api/firewall/rules/:id', mutate(async (state, req) => {
    if (!state.rules.some((r) => r.id === req.params.id)) return { error: '规则不存在', status: 404 };
    const next = state.rules.filter((r) => r.id !== req.params.id);
    const lockErr = checkFirewallSelfLock(next, state.defaultInput, clientIP(req));
    if (lockErr) return { error: lockErr, status: 409 };
    state.rules = next;
    return { data: { version: state.version + 1, updatedAt: state.updatedAt } };
  }));

  app.post('/api/firewall/policy', mutate(async (state, req) => {
    const input = req.body?.input;
    const output = req.body?.output;
    if (input !== 'drop' && input !== 'accept') return { error: '入站默认策略无效', status: 400 };
    if (output !== 'drop' && output !== 'accept') return { error: '出站默认策略无效', status: 400 };
    const lockErr = checkFirewallSelfLock(state.rules, input, clientIP(req));
    if (lockErr) return { error: lockErr, status: 409 };
    state.defaultInput = input;
    state.defaultOutput = output;
    return { data: serialize(state).status };
  }));

  app.post('/api/firewall/rollback', mutate(async (state, req) => {
    const changeId = Number(req.body?.changeId || 0);
    const change = changeId > 0
      ? state.changes.find((c) => c.id === changeId)
      : state.changes.find((c) => c.status === 200);
    if (!change || !Array.isArray(change.before)) return { error: '没有可回滚的变更', status: 404 };
    const lockErr = checkFirewallSelfLock(change.before, state.defaultInput, clientIP(req));
    if (lockErr) return { error: lockErr, status: 409 };
    state.rules = JSON.parse(JSON.stringify(change.before));
    return { data: serialize(state).status };
  }));
}

async function createServer() {
  await seedSandbox();

  const app = express();
  app.use('/api', (req, res, next) => {
    if (!LOOPBACK) {
      const supplied =
        String(req.header('x-auth-token') || '') ||
        String(req.header('authorization') || '').replace(/^Bearer\s+/i, '');
      const a = Buffer.from(supplied);
      const b = Buffer.from(DEV_SERVER_TOKEN);
      if (supplied === '' || a.length !== b.length || !require('node:crypto').timingSafeEqual(a, b)) {
        res.status(401).json({ ok: false, error: '未授权' });
        return;
      }
    }
    proxyApi(req, res);
  });
  app.use(express.json({ limit: '15mb' }));

  // System API
  app.get('/api/system/ping', (_req, res) => {
    sendOk(res, {
      status: 'connected',
      timestamp: new Date().toISOString(),
    });
  });

  app.get('/api/system/info', async (_req, res) => {
    sendOk(res, {
      hostname: 'linux-node-01',
      os: 'Ubuntu 24.04 LTS',
      kernel: '6.8.0-generic',
      arch: os.arch(),
      user: 'dev',
      home: '/home/dev',
      uptime: Math.floor(os.uptime()),
      memoryTotal: os.totalmem(),
      memoryFree: os.freemem(),
      rootLabel: '/',
    });
  });

  registerFirewallApi(app);

  // Filesystem API
  app.get('/api/fs/list', async (req, res) => {
    try {
      const { vpath, realPath } = resolveSafePath(String(req.query.path || '/'));
      const names = await fs.readdir(realPath);
      const entries = [];
      for (const name of names) {
        if (name === '.seeded') continue;
        const childV = vpath === '/' ? `/${name}` : `${vpath}/${name}`;
        const childReal = path.join(realPath, name);
        try {
          entries.push(await buildEntryInfo(childV, childReal, name));
        } catch {
          // skip unreadable entries
        }
      }
      sendOk(res, { path: vpath, entries });
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '目录读取失败');
    }
  });

  app.get('/api/fs/stat', async (req, res) => {
    try {
      const { vpath, realPath } = resolveSafePath(String(req.query.path || '/'));
      const info = await buildEntryInfo(vpath, realPath, path.posix.basename(vpath) || '/');
      sendOk(res, info);
    } catch (err) {
      sendErr(res, 404, err instanceof Error ? err.message : '路径不存在');
    }
  });

  app.get('/api/fs/read', async (req, res) => {
    try {
      const { vpath, realPath } = resolveSafePath(String(req.query.path || ''));
      const stat = await fs.stat(realPath);
      if (stat.isDirectory()) {
        sendErr(res, 400, '目标为目录，无法作为文本读取');
        return;
      }
      if (stat.size > MAX_READ_BYTES) {
        sendErr(res, 413, '文件超过 2 MB，暂不支持直接编辑');
        return;
      }
      const content = await fs.readFile(realPath, 'utf-8');
      sendOk(res, {
        path: vpath,
        name: path.posix.basename(vpath),
        content,
        size: stat.size,
        modifiedAt: stat.mtime.toISOString(),
        encoding: 'utf-8',
      });
    } catch (err) {
      sendErr(res, 404, err instanceof Error ? err.message : '文件读取失败');
    }
  });

  app.post('/api/fs/write', async (req, res) => {
    try {
      const { path: targetPath, content } = req.body ?? {};
      if (typeof targetPath !== 'string' || typeof content !== 'string') {
        sendErr(res, 400, '参数格式无效');
        return;
      }
      const { vpath, realPath } = resolveSafePath(targetPath);
      await fs.mkdir(path.dirname(realPath), { recursive: true });
      await fs.writeFile(realPath, content, 'utf-8');
      const stat = await fs.stat(realPath);
      sendOk(res, {
        path: vpath,
        size: stat.size,
        modifiedAt: stat.mtime.toISOString(),
      });
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '文件保存失败');
    }
  });

  app.post('/api/fs/mkdir', async (req, res) => {
    try {
      const { parentPath, name } = req.body ?? {};
      if (typeof parentPath !== 'string' || typeof name !== 'string' || !isValidEntryName(name)) {
        sendErr(res, 400, '目录名称无效');
        return;
      }
      const joined = normalizeVirtualPath(path.posix.join(parentPath, name));
      const { vpath, realPath } = resolveSafePath(joined);
      if (fsSync.existsSync(realPath)) {
        sendErr(res, 409, '同名文件或目录已存在');
        return;
      }
      await fs.mkdir(realPath, { recursive: false });
      const info = await buildEntryInfo(vpath, realPath, name);
      sendOk(res, info);
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '创建目录失败');
    }
  });

  app.post('/api/fs/touch', async (req, res) => {
    try {
      const { parentPath, name, content } = req.body ?? {};
      if (typeof parentPath !== 'string' || typeof name !== 'string' || !isValidEntryName(name)) {
        sendErr(res, 400, '文件名称无效');
        return;
      }
      const joined = normalizeVirtualPath(path.posix.join(parentPath, name));
      const { vpath, realPath } = resolveSafePath(joined);
      if (fsSync.existsSync(realPath)) {
        sendErr(res, 409, '同名文件或目录已存在');
        return;
      }
      await fs.writeFile(realPath, typeof content === 'string' ? content : '', 'utf-8');
      const info = await buildEntryInfo(vpath, realPath, name);
      sendOk(res, info);
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '创建文件失败');
    }
  });

  app.post('/api/fs/rename', async (req, res) => {
    try {
      const { path: targetPath, newName } = req.body ?? {};
      if (typeof targetPath !== 'string' || typeof newName !== 'string' || !isValidEntryName(newName)) {
        sendErr(res, 400, '名称无效');
        return;
      }
      const src = resolveSafePath(targetPath);
      if (src.vpath === '/') {
        sendErr(res, 400, '根目录无法重命名');
        return;
      }
      const parentV = path.posix.dirname(src.vpath);
      const dst = resolveSafePath(path.posix.join(parentV, newName));
      if (dst.realPath !== src.realPath && fsSync.existsSync(dst.realPath)) {
        sendErr(res, 409, '目标名称已存在');
        return;
      }
      await fs.rename(src.realPath, dst.realPath);
      const info = await buildEntryInfo(dst.vpath, dst.realPath, newName);
      sendOk(res, info);
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '重命名失败');
    }
  });

  app.post('/api/fs/copy', async (req, res) => {
    try {
      const { sources, targetDir } = req.body ?? {};
      if (!Array.isArray(sources) || typeof targetDir !== 'string') {
        sendErr(res, 400, '参数格式无效');
        return;
      }
      const dstDir = resolveSafePath(targetDir);
      const copied = [];
      for (const s of sources) {
        if (typeof s !== 'string') continue;
        const src = resolveSafePath(s);
        const baseName = path.posix.basename(src.vpath);
        if (!baseName) continue;
        let candidateName = baseName;
        let dst = resolveSafePath(path.posix.join(dstDir.vpath, candidateName));
        let counter = 1;
        while (fsSync.existsSync(dst.realPath)) {
          const ext = path.posix.extname(baseName);
          const stem = ext ? baseName.slice(0, -ext.length) : baseName;
          candidateName = `${stem}-副本${counter > 1 ? counter : ''}${ext}`;
          dst = resolveSafePath(path.posix.join(dstDir.vpath, candidateName));
          counter += 1;
        }
        await fs.cp(src.realPath, dst.realPath, { recursive: true });
        copied.push(await buildEntryInfo(dst.vpath, dst.realPath, candidateName));
      }
      sendOk(res, { entries: copied });
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '复制失败');
    }
  });

  app.post('/api/fs/move', async (req, res) => {
    try {
      const { sources, targetDir } = req.body ?? {};
      if (!Array.isArray(sources) || typeof targetDir !== 'string') {
        sendErr(res, 400, '参数格式无效');
        return;
      }
      const dstDir = resolveSafePath(targetDir);
      const moved = [];
      for (const s of sources) {
        if (typeof s !== 'string') continue;
        const src = resolveSafePath(s);
        if (src.vpath === '/') continue;
        if (dstDir.vpath === src.vpath || dstDir.vpath.startsWith(`${src.vpath}/`)) {
          sendErr(res, 400, '不能将目录移动到其自身子目录');
          return;
        }
        const baseName = path.posix.basename(src.vpath);
        const dst = resolveSafePath(path.posix.join(dstDir.vpath, baseName));
        if (src.realPath === dst.realPath) continue;
        if (fsSync.existsSync(dst.realPath)) {
          sendErr(res, 409, `目标已存在: ${baseName}`);
          return;
        }
        await fs.rename(src.realPath, dst.realPath);
        moved.push(await buildEntryInfo(dst.vpath, dst.realPath, baseName));
      }
      sendOk(res, { entries: moved });
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '移动失败');
    }
  });

  app.post('/api/fs/delete', async (req, res) => {
    try {
      const { paths } = req.body ?? {};
      if (!Array.isArray(paths) || paths.length === 0) {
        sendErr(res, 400, '缺少目标路径');
        return;
      }
      for (const p of paths) {
        if (typeof p !== 'string') continue;
        const target = resolveSafePath(p);
        if (target.vpath === '/') {
          sendErr(res, 400, '根目录无法删除');
          return;
        }
        await fs.rm(target.realPath, { recursive: true, force: true });
      }
      sendOk(res, { deleted: paths });
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '删除失败');
    }
  });

  app.post('/api/fs/chmod', async (req, res) => {
    try {
      const { path: targetPath, mode } = req.body ?? {};
      if (typeof targetPath !== 'string' || typeof mode !== 'string' || !/^[0-7]{3,4}$/.test(mode)) {
        sendErr(res, 400, '权限格式无效');
        return;
      }
      const target = resolveSafePath(targetPath);
      await fs.chmod(target.realPath, parseInt(mode, 8));
      const info = await buildEntryInfo(target.vpath, target.realPath, path.posix.basename(target.vpath) || '/');
      sendOk(res, info);
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '权限修改失败');
    }
  });

  app.get('/api/fs/search', async (req, res) => {
    try {
      const { vpath, realPath } = resolveSafePath(String(req.query.path || '/'));
      const query = String(req.query.q || '').trim().toLowerCase();
      if (!query) {
        sendOk(res, { entries: [] });
        return;
      }
      const results: Awaited<ReturnType<typeof buildEntryInfo>>[] = [];
      const walk = async (dirReal: string, dirV: string) => {
        if (results.length >= MAX_SEARCH_RESULTS) return;
        const entries = await fs.readdir(dirReal, { withFileTypes: true });
        for (const entry of entries) {
          if (entry.name === '.seeded') continue;
          const childV = dirV === '/' ? `/${entry.name}` : `${dirV}/${entry.name}`;
          const childReal = path.join(dirReal, entry.name);
          if (entry.name.toLowerCase().includes(query)) {
            results.push(await buildEntryInfo(childV, childReal, entry.name));
            if (results.length >= MAX_SEARCH_RESULTS) return;
          }
          if (entry.isDirectory()) {
            await walk(childReal, childV);
          }
        }
      };
      await walk(realPath, vpath);
      sendOk(res, { entries: results });
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '搜索失败');
    }
  });

  app.get('/api/fs/download', async (req, res) => {
    try {
      const { vpath, realPath } = resolveSafePath(String(req.query.path || ''));
      const stat = await fs.stat(realPath);
      if (stat.isDirectory()) {
        sendErr(res, 400, '不支持直接下载目录');
        return;
      }
      const fileName = path.posix.basename(vpath);
      res.download(realPath, fileName);
    } catch (err) {
      sendErr(res, 404, err instanceof Error ? err.message : '文件不存在');
    }
  });

  app.post('/api/fs/upload', async (req, res) => {
    try {
      const { parentPath, files } = req.body ?? {};
      if (typeof parentPath !== 'string' || !Array.isArray(files)) {
        sendErr(res, 400, '参数格式无效');
        return;
      }
      const dir = resolveSafePath(parentPath);
      const uploaded = [];
      for (const f of files) {
        if (!f || typeof f.name !== 'string' || !isValidEntryName(f.name) || typeof f.contentBase64 !== 'string') {
          continue;
        }
        const buf = Buffer.from(f.contentBase64, 'base64');
        if (buf.length > MAX_UPLOAD_BYTES) {
          sendErr(res, 413, `${f.name} 超过 10 MB 限制`);
          return;
        }
        const dst = resolveSafePath(path.posix.join(dir.vpath, f.name));
        await fs.writeFile(dst.realPath, buf);
        uploaded.push(await buildEntryInfo(dst.vpath, dst.realPath, f.name));
      }
      sendOk(res, { entries: uploaded });
    } catch (err) {
      sendErr(res, 400, err instanceof Error ? err.message : '上传失败');
    }
  });

  // Safe Terminal API
  app.post('/api/terminal/exec', async (req, res) => {
    const { command, cwd } = req.body ?? {};
    if (typeof command !== 'string') {
      sendErr(res, 400, '命令格式无效');
      return;
    }
    const result = await runSafeCommand(command, typeof cwd === 'string' ? cwd : '/home/dev');
    sendOk(res, result);
  });

  // Vite dev middleware or static dist
  if (process.env.NODE_ENV !== 'production') {
    const vite = await createViteServer({
      server: { middlewareMode: true },
      appType: 'spa',
    });
    app.use(vite.middlewares);
  } else {
    const distDir = path.resolve(process.cwd(), 'dist');
    app.use(express.static(distDir));
    app.use((_req, res) => {
      res.sendFile(path.join(distDir, 'index.html'));
    });
  }

  const server = http.createServer(app);
  server.on('upgrade', (req, socket, head) => {
    if (!req.url?.startsWith('/api/')) {
      socket.destroy();
      return;
    }
    proxyUpgrade(req, socket, head);
  });
  server.listen(PORT, HOST, () => {
    console.log(`Server running on http://${HOST}:${PORT}`);
  });
}

createServer().catch((err) => {
  console.error('Failed to start server:', err);
  process.exit(1);
});
