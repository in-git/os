import type { FileEntry } from '../api/types';

export type SortField = 'name' | 'size' | 'modifiedAt' | 'type';
export type SortOrder = 'asc' | 'desc';

export type CodeLanguage =
  | 'typescript'
  | 'javascript'
  | 'python'
  | 'json'
  | 'html'
  | 'css'
  | 'markdown'
  | 'sql'
  | 'xml'
  | 'yaml'
  | 'plain';

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / Math.pow(1024, idx);
  return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`;
}

export function formatDateTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '-';
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  const hh = String(date.getHours()).padStart(2, '0');
  const mm = String(date.getMinutes()).padStart(2, '0');
  return `${y}-${m}-${d} ${hh}:${mm}`;
}

export function validateEntryName(raw: string): string | null {
  const name = raw.trim();
  if (!name) return '请输入名称';
  if (name === '.' || name === '..') return '名称无效';
  if (/[/\\\0]/.test(name)) return '名称不能包含斜杠或空字符';
  if (name.length > 255) return '名称长度不能超过 255 个字符';
  return null;
}

export function validateOctalMode(raw: string): string | null {
  const trimmed = raw.trim();
  if (!/^[0-7]{3,4}$/.test(trimmed)) return '请输入 3 至 4 位八进制数字';
  return null;
}

export function sortEntries(
  entries: FileEntry[],
  field: SortField,
  order: SortOrder
): FileEntry[] {
  const factor = order === 'asc' ? 1 : -1;
  return [...entries].sort((a, b) => {
    const aDir = a.type === 'directory' ? 0 : 1;
    const bDir = b.type === 'directory' ? 0 : 1;
    if (aDir !== bDir) return aDir - bDir;

    switch (field) {
      case 'size':
        return (a.size - b.size) * factor || a.name.localeCompare(b.name);
      case 'modifiedAt':
        return (new Date(a.modifiedAt).getTime() - new Date(b.modifiedAt).getTime()) * factor;
      case 'type':
        return a.ext.localeCompare(b.ext) * factor || a.name.localeCompare(b.name);
      case 'name':
      default:
        return a.name.localeCompare(b.name, 'zh-CN', { numeric: true }) * factor;
    }
  });
}

export function detectLanguage(fileName: string): CodeLanguage {
  const lower = fileName.toLowerCase();
  const idx = lower.lastIndexOf('.');
  const ext = idx > 0 ? lower.slice(idx) : '';
  switch (ext) {
    case '.ts':
    case '.tsx':
    case '.mts':
    case '.cts':
      return 'typescript';
    case '.js':
    case '.jsx':
    case '.mjs':
    case '.cjs':
      return 'javascript';
    case '.py':
      return 'python';
    case '.json':
      return 'json';
    case '.html':
    case '.htm':
      return 'html';
    case '.css':
    case '.scss':
      return 'css';
    case '.md':
    case '.markdown':
      return 'markdown';
    case '.sql':
      return 'sql';
    case '.xml':
    case '.svg':
      return 'xml';
    case '.yml':
    case '.yaml':
      return 'yaml';
    default:
      return 'plain';
  }
}

export function getEntryTypeLabel(entry: FileEntry): string {
  if (entry.type === 'directory') return '文件夹';
  if (entry.type === 'symlink') return '符号链接';
  if (!entry.ext) return '文件';
  return `${entry.ext.slice(1).toUpperCase()} 文件`;
}
