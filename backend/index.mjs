import http from 'node:http';
import fs from 'node:fs';
import fsp from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createFsService, FsError, MAX_BODY_BYTES } from './fs.mjs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_DIST = path.resolve(__dirname, '../frontend/dist');

const MIME_TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.ico': 'image/x-icon',
  '.woff2': 'font/woff2',
  '.map': 'application/json; charset=utf-8',
};

function sendJson(res, status, payload) {
  const body = JSON.stringify(payload);
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'Content-Length': Buffer.byteLength(body),
  });
  res.end(body);
}

function sendOk(res, data) {
  sendJson(res, 200, { ok: true, data });
}

function sendErr(res, err) {
  const status = err instanceof FsError ? err.status : 500;
  const message = err instanceof Error ? err.message : '操作失败';
  sendJson(res, status, { ok: false, error: message });
}

function readJsonBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let size = 0;
    req.on('data', (chunk) => {
      size += chunk.length;
      if (size > MAX_BODY_BYTES) {
        reject(new FsError(413, '请求体超过 15 MB 限制'));
        req.destroy();
        return;
      }
      chunks.push(chunk);
    });
    req.on('end', () => {
      if (!chunks.length) {
        resolve({});
        return;
      }
      try {
        resolve(JSON.parse(Buffer.concat(chunks).toString('utf-8')));
      } catch {
        reject(new FsError(400, '请求 JSON 格式无效'));
      }
    });
    req.on('error', reject);
  });
}

function setCors(res) {
  res.setHeader('Access-Control-Allow-Origin', '*');
  res.setHeader('Access-Control-Allow-Methods', 'GET, POST, OPTIONS');
  res.setHeader('Access-Control-Allow-Headers', 'Content-Type, Authorization');
}

async function serveStatic(req, res, distDir, pathname) {
  const relative = pathname === '/' ? '/index.html' : pathname;
  let target = path.resolve(distDir, `.${relative}`);
  if (!target.startsWith(distDir + path.sep)) {
    sendErr(res, new FsError(403, '禁止访问'));
    return;
  }
  try {
    const st = await fsp.stat(target);
    if (st.isDirectory()) target = path.join(target, 'index.html');
    const content = await fsp.readFile(target);
    res.writeHead(200, {
      'Content-Type': MIME_TYPES[path.extname(target).toLowerCase()] || 'application/octet-stream',
      'Content-Length': content.length,
    });
    res.end(content);
  } catch {
    if (path.extname(relative)) {
      sendErr(res, new FsError(404, '资源不存在'));
      return;
    }
    try {
      const html = await fsp.readFile(path.join(distDir, 'index.html'));
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8', 'Content-Length': html.length });
      res.end(html);
    } catch {
      sendErr(res, new FsError(404, '前端资源未构建'));
    }
  }
}

export function createServer(options = {}) {
  const svc = createFsService(options.root ?? process.env.OS_ROOT ?? '/');
  const distDir = options.distDir ?? DEFAULT_DIST;

  return http.createServer(async (req, res) => {
    setCors(res);
    if (req.method === 'OPTIONS') {
      res.writeHead(204);
      res.end();
      return;
    }

    const url = new URL(req.url || '/', 'http://localhost');
    const { pathname, searchParams } = url;
    const method = req.method || 'GET';

    try {
      if (!pathname.startsWith('/api/fs/')) {
        if (method === 'GET' && fs.existsSync(path.join(distDir, 'index.html'))) {
          await serveStatic(req, res, distDir, pathname);
          return;
        }
        sendErr(res, new FsError(404, '接口不存在'));
        return;
      }

      if (method === 'GET') {
        switch (pathname) {
          case '/api/fs/list':
            sendOk(res, await svc.list(searchParams.get('path') ?? '/'));
            return;
          case '/api/fs/stat':
            sendOk(res, await svc.stat(searchParams.get('path') ?? '/'));
            return;
          case '/api/fs/read':
            sendOk(res, await svc.read(searchParams.get('path') ?? ''));
            return;
          case '/api/fs/search':
            sendOk(res, await svc.search(searchParams.get('path') ?? '/', searchParams.get('q') ?? ''));
            return;
          case '/api/fs/download': {
            const file = await svc.download(searchParams.get('path') ?? '');
            res.writeHead(200, {
              'Content-Type': 'application/octet-stream',
              'Content-Length': file.size,
              'Content-Disposition': `attachment; filename*=UTF-8''${encodeURIComponent(file.fileName)}`,
            });
            fs.createReadStream(file.realPath).pipe(res);
            return;
          }
          default:
            sendErr(res, new FsError(404, '接口不存在'));
            return;
        }
      }

      if (method === 'POST') {
        const body = await readJsonBody(req);
        switch (pathname) {
          case '/api/fs/write':
            sendOk(res, await svc.write(body.path, body.content));
            return;
          case '/api/fs/mkdir':
            sendOk(res, await svc.mkdir(body.parentPath, body.name));
            return;
          case '/api/fs/touch':
            sendOk(res, await svc.touch(body.parentPath, body.name, body.content));
            return;
          case '/api/fs/rename':
            sendOk(res, await svc.rename(body.path, body.newName));
            return;
          case '/api/fs/copy':
            sendOk(res, await svc.copy(body.sources, body.targetDir));
            return;
          case '/api/fs/move':
            sendOk(res, await svc.move(body.sources, body.targetDir));
            return;
          case '/api/fs/delete':
            sendOk(res, await svc.remove(body.paths));
            return;
          case '/api/fs/chmod':
            sendOk(res, await svc.chmod(body.path, body.mode));
            return;
          case '/api/fs/upload':
            sendOk(res, await svc.upload(body.parentPath, body.files));
            return;
          default:
            sendErr(res, new FsError(404, '接口不存在'));
            return;
        }
      }

      sendErr(res, new FsError(405, '不支持的请求方法'));
    } catch (err) {
      sendErr(res, err);
    }
  });
}

const isDirectRun = process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isDirectRun) {
  const port = Number(process.env.PORT || 3000);
  const host = process.env.HOST || '0.0.0.0';
  const server = createServer();
  server.listen(port, host, () => {
    const root = process.env.OS_ROOT || '/';
    console.log(`OS backend listening on http://${host}:${port} (root: ${root})`);
  });
}
