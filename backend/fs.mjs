import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';

export const MAX_READ_BYTES = 2 * 1024 * 1024;
export const MAX_UPLOAD_BYTES = 10 * 1024 * 1024;
export const MAX_BODY_BYTES = 15 * 1024 * 1024;
export const MAX_SEARCH_RESULTS = 120;

const MAX_SEARCH_VISITS = 5000;
const PROTECTED_PREFIXES = ['/proc', '/sys', '/dev'];

export class FsError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

function normalizeVirtualPath(input) {
  const raw = String(input ?? '/').replace(/\\/g, '/').trim();
  const normalized = path.posix.normalize(raw.startsWith('/') ? raw : `/${raw}`);
  if (normalized.length > 1 && normalized.endsWith('/')) return normalized.slice(0, -1);
  return normalized || '/';
}

export function isValidEntryName(name) {
  return typeof name === 'string'
    && name.length > 0
    && name.length <= 255
    && name !== '.'
    && name !== '..'
    && !/[\\/\0]/.test(name);
}

function formatMode(mode) {
  return (mode & 0o777).toString(8).padStart(3, '0');
}

let idMapsPromise = null;

async function getIdMaps() {
  if (!idMapsPromise) {
    idMapsPromise = (async () => {
      const users = new Map();
      const groups = new Map();
      try {
        const passwd = await fs.readFile('/etc/passwd', 'utf8');
        for (const line of passwd.split('\n')) {
          const [name, , uid] = line.split(':');
          if (name && /^\d+$/.test(uid || '')) users.set(uid, name);
        }
      } catch {}
      try {
        const group = await fs.readFile('/etc/group', 'utf8');
        for (const line of group.split('\n')) {
          const [name, , gid] = line.split(':');
          if (name && /^\d+$/.test(gid || '')) groups.set(gid, name);
        }
      } catch {}
      return { users, groups };
    })();
  }
  return idMapsPromise;
}

export function createFsService(rootInput = process.env.OS_ROOT || '/') {
  const root = path.resolve(rootInput);
  const isRootMount = root === path.parse(root).root;

  function resolveSafePath(virtualPath) {
    const vpath = normalizeVirtualPath(virtualPath);
    const relative = vpath.replace(/^\/+/, '');
    const realPath = relative ? path.resolve(root, relative) : root;
    if (realPath !== root && !realPath.startsWith(root + path.sep)) {
      throw new FsError(400, '路径超出允许范围');
    }
    return { vpath, realPath };
  }

  async function assertWithinRoot(realPath) {
    if (isRootMount) return;
    let current = realPath;
    const suffix = [];
    while (true) {
      try {
        const resolved = await fs.realpath(current);
        const combined = suffix.length ? path.join(resolved, ...suffix.reverse()) : resolved;
        if (combined !== root && !combined.startsWith(root + path.sep)) {
          throw new FsError(400, '路径超出允许范围');
        }
        return;
      } catch (err) {
        if (err instanceof FsError) throw err;
        if (err.code !== 'ENOENT') throw err;
        const parent = path.dirname(current);
        if (parent === current) throw new FsError(400, '路径超出允许范围');
        suffix.push(path.basename(current));
        current = parent;
      }
    }
  }

  function assertWritable(vpath) {
    if (!isRootMount) return;
    if (vpath === '/') throw new FsError(403, '根目录禁止修改');
    if (PROTECTED_PREFIXES.some((p) => vpath === p || vpath.startsWith(`${p}/`))) {
      throw new FsError(403, '系统目录禁止修改');
    }
  }

  function isProtectedSearchPath(vpath) {
    return isRootMount && (vpath === '/' || PROTECTED_PREFIXES.some((p) => vpath === p));
  }

  async function buildEntryInfo(vpath, realPath, name) {
    const st = await fs.lstat(realPath);
    const type = st.isDirectory() ? 'directory' : st.isSymbolicLink() ? 'symlink' : 'file';
    const { users, groups } = await getIdMaps();
    const uid = st.uid === undefined ? '' : String(st.uid);
    const gid = st.gid === undefined ? '' : String(st.gid);
    const fallbackUser = os.userInfo().username;
    const created = st.birthtime && st.birthtime.getTime() > 0 ? st.birthtime : st.ctime;

    return {
      name,
      path: vpath,
      type,
      size: type === 'directory' ? 0 : st.size,
      modifiedAt: st.mtime.toISOString(),
      createdAt: created.toISOString(),
      mode: formatMode(st.mode),
      owner: users.get(uid) || uid || fallbackUser,
      group: groups.get(gid) || gid || fallbackUser,
      ext: type === 'file' ? path.posix.extname(name).toLowerCase() : '',
    };
  }

  async function requireDirectory(realPath) {
    const st = await fs.stat(realPath);
    if (!st.isDirectory()) throw new FsError(400, '目标路径不是目录');
  }

  async function list(dirPath) {
    const { vpath, realPath } = resolveSafePath(dirPath);
    await requireDirectory(realPath);
    const names = await fs.readdir(realPath);
    const settled = await Promise.allSettled(
      names.map(async (name) => {
        const childV = vpath === '/' ? `/${name}` : `${vpath}/${name}`;
        return buildEntryInfo(childV, path.join(realPath, name), name);
      })
    );
    const entries = settled.filter((r) => r.status === 'fulfilled').map((r) => r.value);
    entries.sort((a, b) => {
      if (a.type === 'directory' && b.type !== 'directory') return -1;
      if (a.type !== 'directory' && b.type === 'directory') return 1;
      return a.name.localeCompare(b.name, 'zh-CN', { numeric: true });
    });
    return { path: vpath, entries };
  }

  async function stat(targetPath) {
    const { vpath, realPath } = resolveSafePath(targetPath);
    await assertWithinRoot(realPath);
    return buildEntryInfo(vpath, realPath, path.posix.basename(vpath) || '/');
  }

  async function read(filePath) {
    const { vpath, realPath } = resolveSafePath(filePath);
    await assertWithinRoot(realPath);
    const st = await fs.stat(realPath);
    if (st.isDirectory()) throw new FsError(400, '目标为目录，无法作为文本读取');
    if (st.size > MAX_READ_BYTES) throw new FsError(413, '文件超过 2 MB，暂不支持直接编辑');
    const content = await fs.readFile(realPath, 'utf-8');
    return {
      path: vpath,
      name: path.posix.basename(vpath),
      content,
      size: st.size,
      modifiedAt: st.mtime.toISOString(),
      encoding: 'utf-8',
    };
  }

  async function write(targetPath, content) {
    if (typeof targetPath !== 'string' || typeof content !== 'string') {
      throw new FsError(400, '参数格式无效');
    }
    const { vpath, realPath } = resolveSafePath(targetPath);
    assertWritable(vpath);
    await assertWithinRoot(realPath);
    await requireDirectory(path.dirname(realPath));
    await fs.writeFile(realPath, content, 'utf-8');
    const st = await fs.stat(realPath);
    return { path: vpath, size: st.size, modifiedAt: st.mtime.toISOString() };
  }

  async function mkdir(parentPath, name) {
    if (typeof parentPath !== 'string' || !isValidEntryName(name)) {
      throw new FsError(400, '目录名称无效');
    }
    const joined = normalizeVirtualPath(path.posix.join(parentPath, name));
    const { vpath, realPath } = resolveSafePath(joined);
    assertWritable(vpath);
    await assertWithinRoot(realPath);
    await requireDirectory(resolveSafePath(parentPath).realPath);
    try {
      await fs.mkdir(realPath);
    } catch (err) {
      if (err.code === 'EEXIST') throw new FsError(409, '同名文件或目录已存在');
      throw err;
    }
    return buildEntryInfo(vpath, realPath, name);
  }

  async function touch(parentPath, name, content = '') {
    if (typeof parentPath !== 'string' || !isValidEntryName(name)) {
      throw new FsError(400, '文件名称无效');
    }
    const joined = normalizeVirtualPath(path.posix.join(parentPath, name));
    const { vpath, realPath } = resolveSafePath(joined);
    assertWritable(vpath);
    await assertWithinRoot(realPath);
    await requireDirectory(resolveSafePath(parentPath).realPath);
    try {
      await fs.writeFile(realPath, typeof content === 'string' ? content : '', { encoding: 'utf-8', flag: 'wx' });
    } catch (err) {
      if (err.code === 'EEXIST') throw new FsError(409, '同名文件或目录已存在');
      throw err;
    }
    return buildEntryInfo(vpath, realPath, name);
  }

  async function rename(targetPath, newName) {
    if (typeof targetPath !== 'string' || !isValidEntryName(newName)) {
      throw new FsError(400, '名称无效');
    }
    const src = resolveSafePath(targetPath);
    if (src.vpath === '/') throw new FsError(400, '根目录无法重命名');
    assertWritable(src.vpath);
    await assertWithinRoot(src.realPath);
    const dst = resolveSafePath(path.posix.join(path.posix.dirname(src.vpath), newName));
    assertWritable(dst.vpath);
    await assertWithinRoot(dst.realPath);
    if (dst.realPath !== src.realPath) {
      try {
        await fs.access(dst.realPath);
        throw new FsError(409, '目标名称已存在');
      } catch (err) {
        if (err instanceof FsError) throw err;
        if (err.code !== 'ENOENT') throw err;
      }
    }
    await fs.rename(src.realPath, dst.realPath);
    return buildEntryInfo(dst.vpath, dst.realPath, newName);
  }

  async function copy(sources, targetDir) {
    if (!Array.isArray(sources) || typeof targetDir !== 'string') {
      throw new FsError(400, '参数格式无效');
    }
    const dstDir = resolveSafePath(targetDir);
    await requireDirectory(dstDir.realPath);
    await assertWithinRoot(dstDir.realPath);
    const entries = [];
    for (const s of sources) {
      if (typeof s !== 'string') continue;
      const src = resolveSafePath(s);
      if (src.vpath === '/') throw new FsError(400, '无法复制根目录');
      await assertWithinRoot(src.realPath);
      if (dstDir.vpath === src.vpath || dstDir.vpath.startsWith(`${src.vpath}/`)) {
        throw new FsError(400, '不能将目录复制到其自身子目录');
      }
      const baseName = path.posix.basename(src.vpath);
      let candidateName = baseName;
      let dst = resolveSafePath(path.posix.join(dstDir.vpath, candidateName));
      await assertWithinRoot(dst.realPath);
      let counter = 1;
      while (true) {
        try {
          await fs.access(dst.realPath);
        } catch (err) {
          if (err.code === 'ENOENT') break;
          throw err;
        }
        const ext = path.posix.extname(baseName);
        const stem = ext ? baseName.slice(0, -ext.length) : baseName;
        candidateName = `${stem}-副本${counter > 1 ? counter : ''}${ext}`;
        dst = resolveSafePath(path.posix.join(dstDir.vpath, candidateName));
        await assertWithinRoot(dst.realPath);
        counter += 1;
      }
      await fs.cp(src.realPath, dst.realPath, { recursive: true, force: false, dereference: false });
      entries.push(await buildEntryInfo(dst.vpath, dst.realPath, candidateName));
    }
    return { entries };
  }

  async function move(sources, targetDir) {
    if (!Array.isArray(sources) || typeof targetDir !== 'string') {
      throw new FsError(400, '参数格式无效');
    }
    const dstDir = resolveSafePath(targetDir);
    await requireDirectory(dstDir.realPath);
    await assertWithinRoot(dstDir.realPath);
    const entries = [];
    for (const s of sources) {
      if (typeof s !== 'string') continue;
      const src = resolveSafePath(s);
      if (src.vpath === '/') throw new FsError(400, '无法移动根目录');
      assertWritable(src.vpath);
      await assertWithinRoot(src.realPath);
      if (dstDir.vpath === src.vpath || dstDir.vpath.startsWith(`${src.vpath}/`)) {
        throw new FsError(400, '不能将目录移动到其自身子目录');
      }
      const baseName = path.posix.basename(src.vpath);
      const dst = resolveSafePath(path.posix.join(dstDir.vpath, baseName));
      assertWritable(dst.vpath);
      await assertWithinRoot(dst.realPath);
      if (src.realPath === dst.realPath) continue;
      try {
        await fs.access(dst.realPath);
        throw new FsError(409, `目标已存在: ${baseName}`);
      } catch (err) {
        if (err instanceof FsError) throw err;
        if (err.code !== 'ENOENT') throw err;
      }
      try {
        await fs.rename(src.realPath, dst.realPath);
      } catch (err) {
        if (err.code !== 'EXDEV') throw err;
        await fs.cp(src.realPath, dst.realPath, { recursive: true, force: false, dereference: false });
        await fs.rm(src.realPath, { recursive: true, force: true });
      }
      entries.push(await buildEntryInfo(dst.vpath, dst.realPath, baseName));
    }
    return { entries };
  }

  async function remove(paths) {
    if (!Array.isArray(paths) || paths.length === 0) throw new FsError(400, '缺少目标路径');
    const deleted = [];
    for (const p of paths) {
      if (typeof p !== 'string') continue;
      const target = resolveSafePath(p);
      assertWritable(target.vpath);
      if (target.vpath === '/') throw new FsError(400, '根目录无法删除');
      await assertWithinRoot(target.realPath);
      await fs.rm(target.realPath, { recursive: true, force: false });
      deleted.push(target.vpath);
    }
    return { deleted };
  }

  async function chmod(targetPath, mode) {
    if (typeof targetPath !== 'string' || typeof mode !== 'string' || !/^[0-7]{3,4}$/.test(mode)) {
      throw new FsError(400, '权限格式无效');
    }
    const target = resolveSafePath(targetPath);
    assertWritable(target.vpath);
    await assertWithinRoot(target.realPath);
    await fs.chmod(target.realPath, parseInt(mode, 8));
    return buildEntryInfo(target.vpath, target.realPath, path.posix.basename(target.vpath) || '/');
  }

  async function search(dirPath, query) {
    const { vpath, realPath } = resolveSafePath(dirPath);
    await requireDirectory(realPath);
    const q = String(query || '').trim().toLowerCase();
    if (!q) return { entries: [] };
    const results = [];
    let visits = 0;

    const walk = async (curReal, curV) => {
      if (results.length >= MAX_SEARCH_RESULTS || visits >= MAX_SEARCH_VISITS) return;
      let names;
      try {
        names = await fs.readdir(curReal);
      } catch {
        return;
      }
      for (const name of names) {
        visits += 1;
        if (results.length >= MAX_SEARCH_RESULTS || visits >= MAX_SEARCH_VISITS) return;
        const childV = curV === '/' ? `/${name}` : `${curV}/${name}`;
        const childReal = path.join(curReal, name);
        if (isProtectedSearchPath(childV)) continue;
        try {
          if (name.toLowerCase().includes(q)) {
            results.push(await buildEntryInfo(childV, childReal, name));
            if (results.length >= MAX_SEARCH_RESULTS) return;
          }
          const st = await fs.lstat(childReal);
          if (st.isDirectory()) await walk(childReal, childV);
        } catch {}
      }
    };

    if (isProtectedSearchPath(vpath)) {
      const names = await fs.readdir(realPath);
      for (const name of names) {
        const childV = `/${name}`;
        if (isProtectedSearchPath(childV)) continue;
        await walk(path.join(realPath, name), childV);
        if (results.length >= MAX_SEARCH_RESULTS) break;
      }
    } else {
      await walk(realPath, vpath);
    }
    return { entries: results };
  }

  async function download(targetPath) {
    const { vpath, realPath } = resolveSafePath(targetPath);
    await assertWithinRoot(realPath);
    const st = await fs.stat(realPath);
    if (st.isDirectory()) throw new FsError(400, '不支持直接下载目录');
    return { realPath, fileName: path.posix.basename(vpath), size: st.size };
  }

  async function upload(parentPath, files) {
    if (typeof parentPath !== 'string' || !Array.isArray(files)) {
      throw new FsError(400, '参数格式无效');
    }
    const dir = resolveSafePath(parentPath);
    await requireDirectory(dir.realPath);
    await assertWithinRoot(dir.realPath);
    const entries = [];
    for (const f of files) {
      if (!f || !isValidEntryName(f.name) || typeof f.contentBase64 !== 'string') continue;
      const buf = Buffer.from(f.contentBase64, 'base64');
      if (buf.length > MAX_UPLOAD_BYTES) throw new FsError(413, `${f.name} 超过 10 MB 限制`);
      const dst = resolveSafePath(path.posix.join(dir.vpath, f.name));
      assertWritable(dst.vpath);
      await assertWithinRoot(dst.realPath);
      await fs.writeFile(dst.realPath, buf);
      entries.push(await buildEntryInfo(dst.vpath, dst.realPath, f.name));
    }
    return { entries };
  }

  return {
    root,
    list,
    stat,
    read,
    write,
    mkdir,
    touch,
    rename,
    copy,
    move,
    remove,
    chmod,
    search,
    download,
    upload,
  };
}
