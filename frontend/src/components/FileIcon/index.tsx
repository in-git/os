import {
  File,
  FileCode2,
  FileJson,
  FileSpreadsheet,
  FileText,
  Folder,
  FolderOpen,
  Image as ImageIcon,
  Link2,
  Settings2,
  TerminalSquare,
} from 'lucide-react';
import type { FileEntryType } from '../../api/types';

export interface FileIconProps {
  type: FileEntryType;
  ext?: string;
  name?: string;
  open?: boolean;
  className?: string;
}

export function FileIcon({
  type,
  ext = '',
  name = '',
  open = false,
  className = 'w-4 h-4',
}: FileIconProps) {
  if (type === 'directory') {
    const FolderComp = open ? FolderOpen : Folder;
    return (
      <FolderComp
        className={`${className} text-amber-500 fill-amber-400/25 shrink-0`}
        strokeWidth={1.75}
      />
    );
  }

  if (type === 'symlink') {
    return <Link2 className={`${className} text-sky-500 shrink-0`} strokeWidth={1.75} />;
  }

  const lowerExt = ext.toLowerCase();
  const lowerName = name.toLowerCase();

  if (lowerExt === '.json') {
    return <FileJson className={`${className} text-amber-600 dark:text-amber-400 shrink-0`} strokeWidth={1.75} />;
  }
  if (['.ts', '.tsx', '.js', '.jsx', '.py', '.go', '.rs', '.java', '.c', '.cpp', '.html', '.css', '.scss', '.sql', '.xml'].includes(lowerExt)) {
    return <FileCode2 className={`${className} text-[#0067C0] dark:text-[#4CC2FF] shrink-0`} strokeWidth={1.75} />;
  }
  if (['.sh', '.bash', '.zsh'].includes(lowerExt)) {
    return <TerminalSquare className={`${className} text-emerald-600 dark:text-emerald-400 shrink-0`} strokeWidth={1.75} />;
  }
  if (['.conf', '.ini', '.env', '.yaml', '.yml', '.toml'].includes(lowerExt) || lowerName === 'dockerfile') {
    return <Settings2 className={`${className} text-slate-600 dark:text-slate-300 shrink-0`} strokeWidth={1.75} />;
  }
  if (['.png', '.jpg', '.jpeg', '.gif', '.webp', '.svg', '.ico'].includes(lowerExt)) {
    return <ImageIcon className={`${className} text-teal-600 dark:text-teal-400 shrink-0`} strokeWidth={1.75} />;
  }
  if (['.csv', '.tsv', '.xlsx'].includes(lowerExt)) {
    return <FileSpreadsheet className={`${className} text-emerald-600 dark:text-emerald-400 shrink-0`} strokeWidth={1.75} />;
  }
  if (['.md', '.txt', '.log'].includes(lowerExt)) {
    return <FileText className={`${className} text-slate-500 dark:text-slate-400 shrink-0`} strokeWidth={1.75} />;
  }

  return <File className={`${className} text-slate-500 dark:text-slate-400 shrink-0`} strokeWidth={1.75} />;
}
