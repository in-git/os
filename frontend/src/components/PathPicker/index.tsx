import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import {
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ChevronRight,
  Eye,
  EyeOff,
  FolderSearch,
  HardDrive,
  Home,
  Pencil,
  RefreshCw,
} from 'lucide-react';
import { fsApi } from '../../api';
import type { FileEntry } from '../../api/types';
import { LINUX_QUICK_PLACES, LINUX_SYSTEM_PLACES } from '../../config/osConfig';
import { formatBytes } from '../../utils/file';
import { getBreadcrumbs, getParentPath, normalizePath } from '../../utils/path';
import { Button } from '../Button';
import { FileIcon } from '../FileIcon';
import { IconButton } from '../IconButton';
import { Input } from '../Input';
import { Modal } from '../Modal';

export type PathPickerMode = 'directory' | 'file' | 'any';

export interface PathPickerProps {
  open: boolean;
  title?: string;
  mode?: PathPickerMode;
  initialPath?: string;
  extensions?: string[];
  onSelect: (path: string) => void;
  onClose: () => void;
}

export interface PathPickerFieldProps {
  label?: string;
  value: string;
  onChange: (value: string) => void;
  mode?: PathPickerMode;
  title?: string;
  placeholder?: string;
  error?: string | null;
  extensions?: string[];
  disabled?: boolean;
  required?: boolean;
}

function isFileLike(entry: FileEntry): boolean {
  return entry.type === 'file' || entry.type === 'symlink';
}

function matchesExtensions(entry: FileEntry, extensions?: string[]): boolean {
  if (!extensions?.length || !isFileLike(entry)) return true;
  const name = entry.name.toLowerCase();
  return extensions.some((ext) => name.endsWith(ext.toLowerCase()));
}

function isSelectable(entry: FileEntry, mode: PathPickerMode, extensions?: string[]): boolean {
  if (entry.type === 'directory') return mode !== 'file';
  if (mode === 'directory') return false;
  return matchesExtensions(entry, extensions);
}

function getInitialDir(initialPath: string | undefined, mode: PathPickerMode): string {
  if (!initialPath?.startsWith('/')) return '/home/dev';
  const norm = normalizePath(initialPath);
  return mode === 'directory' ? norm : getParentPath(norm);
}

export function PathPicker({
  open,
  title = '选择路径',
  mode = 'directory',
  initialPath = '',
  extensions,
  onSelect,
  onClose,
}: PathPickerProps) {
  const [history, setHistory] = useState<string[]>(() => [getInitialDir(initialPath, mode)]);
  const [historyIdx, setHistoryIdx] = useState(0);
  const currentPath = history[historyIdx] || '/';

  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [showHidden, setShowHidden] = useState(false);
  const [locationEditing, setLocationEditing] = useState(false);
  const [locationInput, setLocationInput] = useState('');
  const [locationError, setLocationError] = useState<string | null>(null);
  const [confirmError, setConfirmError] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);

  const locationRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    let active = true;
    const init = async () => {
      let dir = getInitialDir(initialPath, mode);
      if (mode === 'directory' && initialPath.startsWith('/')) {
        const norm = normalizePath(initialPath);
        try {
          const info = await fsApi.stat(norm);
          if (info.type !== 'directory') dir = getParentPath(norm);
        } catch {
          dir = getParentPath(norm);
        }
      }
      if (!active) return;
      setHistory([dir]);
      setHistoryIdx(0);
      setSelectedPath(null);
      setShowHidden(false);
      setLocationEditing(false);
      setLocationInput('');
      setLocationError(null);
      setConfirmError(null);
    };
    void init();
    return () => {
      active = false;
    };
  }, [open, initialPath, mode]);

  const loadDirectory = useCallback(async (dirPath: string) => {
    setLoading(true);
    setLoadError(null);
    try {
      const data = await fsApi.list(dirPath);
      setEntries(data.entries);
      if (mode !== 'directory' && initialPath.startsWith('/')) {
        const norm = normalizePath(initialPath);
        if (getParentPath(norm) === dirPath && data.entries.some((entry) => entry.path === norm)) {
          setSelectedPath(norm);
        }
      }
    } catch (err) {
      setEntries([]);
      setLoadError(err instanceof Error ? err.message : '加载目录失败');
    } finally {
      setLoading(false);
    }
  }, [initialPath, mode]);

  useEffect(() => {
    if (!open) return;
    void loadDirectory(currentPath);
  }, [open, currentPath, loadDirectory]);

  useEffect(() => {
    if (locationEditing) locationRef.current?.focus();
  }, [locationEditing]);

  const navigateTo = useCallback(
    async (target: string) => {
      const norm = normalizePath(target);
      let dir = norm;
      try {
        const info = await fsApi.stat(norm);
        if (info.type !== 'directory') dir = getParentPath(norm);
      } catch {
        dir = getParentPath(norm);
      }
      setSelectedPath(null);
      setLocationError(null);
      setConfirmError(null);
      if (dir === currentPath) {
        await loadDirectory(dir);
        return;
      }
      setHistory((prev) => [...prev.slice(0, historyIdx + 1), dir]);
      setHistoryIdx((idx) => idx + 1);
    },
    [currentPath, historyIdx, loadDirectory]
  );

  const visibleEntries = useMemo(
    () =>
      entries.filter((entry) => {
        if (entry.name.startsWith('.') && !showHidden) return false;
        if (mode === 'directory') return entry.type === 'directory';
        if (mode === 'file' && !isFileLike(entry) && entry.type !== 'directory') return false;
        return matchesExtensions(entry, extensions);
      }),
    [entries, extensions, mode, showHidden]
  );

  const breadcrumbs = useMemo(() => getBreadcrumbs(currentPath), [currentPath]);
  const effectiveSelection = selectedPath ?? (mode === 'directory' ? currentPath : null);

  const confirmSelection = async (explicitPath?: string) => {
    const target = explicitPath ?? effectiveSelection;
    if (!target) return;
    setConfirming(true);
    setConfirmError(null);
    try {
      const info = await fsApi.stat(target);
      if (mode === 'directory' && info.type !== 'directory') {
        setConfirmError('请选择目录');
        return;
      }
      if (mode === 'file' && info.type === 'directory') {
        setConfirmError('请选择文件');
        return;
      }
      if (!matchesExtensions(info, extensions)) {
        setConfirmError('文件类型不匹配');
        return;
      }
      onSelect(normalizePath(info.path));
      onClose();
    } catch (err) {
      setConfirmError(err instanceof Error ? err.message : '路径不可用');
    } finally {
      setConfirming(false);
    }
  };

  const applyLocation = async () => {
    const target = normalizePath(locationInput);
    try {
      const info = await fsApi.stat(target);
      if (info.type === 'directory') {
        setLocationEditing(false);
        setLocationError(null);
        await navigateTo(target);
      } else if (mode !== 'directory' && matchesExtensions(info, extensions)) {
        setLocationEditing(false);
        setLocationError(null);
        const parent = getParentPath(target);
        if (parent !== currentPath) await navigateTo(parent);
        setSelectedPath(target);
      } else {
        setLocationError(mode === 'directory' ? '请选择目录' : '文件类型不匹配');
      }
    } catch (err) {
      setLocationError(err instanceof Error ? err.message : '路径不存在');
    }
  };

  const handleActivate = (entry: FileEntry) => {
    if (entry.type === 'directory') {
      void navigateTo(entry.path);
    } else if (isSelectable(entry, mode, extensions)) {
      void confirmSelection(entry.path);
    }
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const key = event.key.toLowerCase();
    if ((event.ctrlKey || event.metaKey) && key === 'l') {
      event.preventDefault();
      setLocationInput(currentPath);
      setLocationError(null);
      setLocationEditing(true);
      return;
    }
    if ((event.ctrlKey || event.metaKey) && key === 'h') {
      event.preventDefault();
      setShowHidden((prev) => !prev);
      return;
    }
    if (locationEditing) return;

    if (event.key === 'Enter') {
      event.preventDefault();
      const selected = visibleEntries.find((entry) => entry.path === selectedPath);
      if (selected?.type === 'directory') {
        void navigateTo(selected.path);
      } else {
        void confirmSelection();
      }
    } else if (event.key === 'Backspace') {
      event.preventDefault();
      if (currentPath !== '/') void navigateTo(getParentPath(currentPath));
    } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const idx = visibleEntries.findIndex((entry) => entry.path === selectedPath);
      const next =
        event.key === 'ArrowDown'
          ? Math.min(idx + 1, visibleEntries.length - 1)
          : Math.max(idx - 1, 0);
      if (visibleEntries[next]) setSelectedPath(visibleEntries[next].path);
    }
  };

  const places = [
    ...LINUX_QUICK_PLACES.map((place) => ({ ...place, icon: Home })),
    ...LINUX_SYSTEM_PLACES.map((place) => ({ ...place, icon: HardDrive })),
  ];

  return (
    <Modal
      open={open}
      title={title}
      widthClass="max-w-3xl"
      onClose={onClose}
      footer={
        <div className="flex items-center justify-between w-full gap-3">
          <span
            className={`text-xs font-mono truncate min-w-0 ${
              confirmError
                ? 'text-rose-600 dark:text-rose-400'
                : 'text-slate-500 dark:text-slate-400'
            }`}
          >
            {confirmError || effectiveSelection || ''}
          </span>
          <div className="flex items-center gap-2 shrink-0">
            <Button variant="secondary" onClick={onClose} disabled={confirming}>
              取消
            </Button>
            <Button
              variant="primary"
              disabled={!effectiveSelection || confirming}
              onClick={() => void confirmSelection()}
            >
              选择
            </Button>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-2" onKeyDown={handleKeyDown}>
        <div className="flex h-96 border border-slate-200 dark:border-slate-700 rounded-lg overflow-hidden">
          <aside className="w-36 shrink-0 border-r border-slate-200 dark:border-slate-700 bg-slate-50/70 dark:bg-slate-900/50 p-1.5 flex flex-col gap-0.5 overflow-auto">
            {places.map((place) => {
              const PlaceIcon = place.icon;
              const active = currentPath === place.path;
              return (
                <button
                  key={place.path}
                  type="button"
                  onClick={() => void navigateTo(place.path)}
                  className={`flex items-center gap-2 px-2 h-7 rounded-md text-xs text-left transition-colors cursor-pointer ${
                    active
                      ? 'bg-[#0067C0]/12 dark:bg-[#4CC2FF]/18 text-[#0067C0] dark:text-[#4CC2FF]'
                      : 'text-slate-700 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800'
                  }`}
                >
                  <PlaceIcon className="w-3.5 h-3.5 shrink-0" />
                  <span className="truncate">{place.label}</span>
                </button>
              );
            })}
          </aside>

          <div className="flex-1 flex flex-col min-w-0">
            <div className="flex items-center gap-1 px-2 py-1.5 border-b border-slate-200 dark:border-slate-700">
              <IconButton
                label="后退"
                size="sm"
                disabled={historyIdx === 0}
                onClick={() => {
                  setHistoryIdx((idx) => idx - 1);
                  setSelectedPath(null);
                }}
              >
                <ArrowLeft className="w-3.5 h-3.5" />
              </IconButton>
              <IconButton
                label="前进"
                size="sm"
                disabled={historyIdx >= history.length - 1}
                onClick={() => {
                  setHistoryIdx((idx) => idx + 1);
                  setSelectedPath(null);
                }}
              >
                <ArrowRight className="w-3.5 h-3.5" />
              </IconButton>
              <IconButton
                label="上级目录"
                size="sm"
                disabled={currentPath === '/'}
                onClick={() => void navigateTo(getParentPath(currentPath))}
              >
                <ArrowUp className="w-3.5 h-3.5" />
              </IconButton>
              <IconButton
                label="刷新"
                size="sm"
                onClick={() => void loadDirectory(currentPath)}
              >
                <RefreshCw className="w-3.5 h-3.5" />
              </IconButton>
              <IconButton
                label="显示隐藏文件"
                size="sm"
                active={showHidden}
                onClick={() => setShowHidden((prev) => !prev)}
              >
                {showHidden ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
              </IconButton>
              <IconButton
                label="编辑位置"
                size="sm"
                active={locationEditing}
                onClick={() => {
                  setLocationInput(currentPath);
                  setLocationError(null);
                  setLocationEditing((prev) => !prev);
                }}
              >
                <Pencil className="w-3.5 h-3.5" />
              </IconButton>
            </div>

            <div className="px-2 py-1.5 border-b border-slate-200 dark:border-slate-700 min-h-11 flex items-center">
              {locationEditing ? (
                <div className="w-full">
                  <Input
                    ref={locationRef}
                    value={locationInput}
                    error={locationError}
                    className="font-mono"
                    onChange={(e) => {
                      setLocationInput(e.target.value);
                      if (locationError) setLocationError(null);
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        e.stopPropagation();
                        void applyLocation();
                      } else if (e.key === 'Escape') {
                        e.stopPropagation();
                        setLocationEditing(false);
                        setLocationError(null);
                      }
                    }}
                  />
                </div>
              ) : (
                <div className="flex items-center gap-0.5 overflow-auto min-w-0 text-xs font-mono">
                  {breadcrumbs.map((crumb, idx) => (
                    <span key={crumb.path} className="inline-flex items-center shrink-0">
                      {idx > 0 && <ChevronRight className="w-3 h-3 text-slate-400" />}
                      <button
                        type="button"
                        onClick={() => void navigateTo(crumb.path)}
                        className={`px-1.5 py-1 rounded hover:bg-slate-200/70 dark:hover:bg-slate-800 cursor-pointer ${
                          idx === breadcrumbs.length - 1
                            ? 'text-slate-900 dark:text-slate-100 font-medium'
                            : 'text-slate-500 dark:text-slate-400'
                        }`}
                      >
                        {crumb.label}
                      </button>
                    </span>
                  ))}
                </div>
              )}
            </div>

            <div ref={listRef} className="flex-1 overflow-auto p-1.5" role="listbox" aria-label={title}>
              {loading ? (
                <div className="h-full flex items-center justify-center text-xs text-slate-400">
                  加载中…
                </div>
              ) : loadError ? (
                <div role="alert" className="h-full flex items-center justify-center text-xs text-rose-600 dark:text-rose-400">
                  {loadError}
                </div>
              ) : visibleEntries.length === 0 ? (
                <div className="h-full flex items-center justify-center text-xs text-slate-400">
                  空目录
                </div>
              ) : (
                visibleEntries.map((entry) => {
                  const selected = entry.path === selectedPath;
                  const selectable = isSelectable(entry, mode, extensions);
                  return (
                    <button
                      key={entry.path}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      onClick={() => setSelectedPath(entry.path)}
                      onDoubleClick={() => handleActivate(entry)}
                      className={`w-full flex items-center gap-2 px-2.5 h-8 rounded-md text-left transition-colors cursor-pointer ${
                        selected
                          ? 'bg-[#0067C0]/12 dark:bg-[#4CC2FF]/18 text-[#0067C0] dark:text-[#4CC2FF]'
                          : 'hover:bg-slate-100 dark:hover:bg-slate-800/80 text-slate-700 dark:text-slate-200'
                      } ${!selectable && entry.type !== 'directory' ? 'opacity-45' : ''}`}
                    >
                      <FileIcon
                        type={entry.type}
                        ext={entry.ext}
                        name={entry.name}
                        className="w-4 h-4 shrink-0"
                      />
                      <span className="truncate text-xs">{entry.name}</span>
                      {entry.type !== 'directory' && (
                        <span className="ml-auto shrink-0 text-[11px] font-mono tabular-nums text-slate-400 dark:text-slate-500">
                          {formatBytes(entry.size)}
                        </span>
                      )}
                    </button>
                  );
                })
              )}
            </div>
          </div>
        </div>
      </div>
    </Modal>
  );
}

export function PathPickerField({
  label,
  value,
  onChange,
  mode = 'directory',
  title,
  placeholder,
  error,
  extensions,
  disabled,
  required,
}: PathPickerFieldProps) {
  const [open, setOpen] = useState(false);

  return (
    <>
      <Input
        label={label}
        value={value}
        placeholder={placeholder}
        error={error}
        disabled={disabled}
        required={required}
        className="font-mono"
        trailing={
          <IconButton
            label="选择路径"
            size="sm"
            disabled={disabled}
            onClick={() => setOpen(true)}
            className="-mr-1"
          >
            <FolderSearch className="w-3.5 h-3.5" />
          </IconButton>
        }
        onChange={(e) => onChange(e.target.value)}
      />
      <PathPicker
        open={open}
        title={title ?? (mode === 'directory' ? '选择目录' : '选择文件')}
        mode={mode}
        initialPath={value}
        extensions={extensions}
        onSelect={(path) => {
          onChange(path);
          setOpen(false);
        }}
        onClose={() => setOpen(false)}
      />
    </>
  );
}
