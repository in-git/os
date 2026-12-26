export function normalizePath(input: string): string {
  const replaced = (input || '/').replace(/\\/g, '/').trim();
  const rooted = replaced.startsWith('/') ? replaced : `/${replaced}`;
  const parts = rooted.split('/');
  const resolved: string[] = [];
  for (const part of parts) {
    if (!part || part === '.') continue;
    if (part === '..') {
      resolved.pop();
    } else {
      resolved.push(part);
    }
  }
  return resolved.length === 0 ? '/' : `/${resolved.join('/')}`;
}

export function joinPath(base: string, segment: string): string {
  if (!segment) return normalizePath(base);
  if (segment.startsWith('/')) return normalizePath(segment);
  const cleanBase = normalizePath(base);
  return normalizePath(cleanBase === '/' ? `/${segment}` : `${cleanBase}/${segment}`);
}

export function getParentPath(target: string): string {
  const norm = normalizePath(target);
  if (norm === '/') return '/';
  const idx = norm.lastIndexOf('/');
  return idx <= 0 ? '/' : norm.slice(0, idx);
}

export function getBaseName(target: string): string {
  const norm = normalizePath(target);
  if (norm === '/') return '/';
  const idx = norm.lastIndexOf('/');
  return norm.slice(idx + 1);
}

export function getExtName(name: string): string {
  const base = name.split('/').pop() || '';
  const idx = base.lastIndexOf('.');
  if (idx <= 0) return '';
  return base.slice(idx).toLowerCase();
}

export function getBreadcrumbs(target: string): Array<{ label: string; path: string }> {
  const norm = normalizePath(target);
  const crumbs: Array<{ label: string; path: string }> = [{ label: '/', path: '/' }];
  if (norm === '/') return crumbs;
  const parts = norm.slice(1).split('/');
  let acc = '';
  for (const part of parts) {
    acc += `/${part}`;
    crumbs.push({ label: part, path: acc });
  }
  return crumbs;
}
