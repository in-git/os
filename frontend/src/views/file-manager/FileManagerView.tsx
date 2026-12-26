import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type DragEvent,
  type FormEvent,
  type MouseEvent as ReactMouseEvent,
} from 'react';
import {
  AppWindow,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ClipboardPaste,
  Clock,
  Code2,
  Copy,
  Download,
  FilePlus2,
  FileText,
  FolderKanban,
  FolderPlus,
  HardDrive,
  Home,
  Info,
  LayoutGrid,
  List,
  Pencil,
  RefreshCw,
  Scissors,
  ScrollText,
  Search,
  SlidersHorizontal,
  TerminalSquare,
  Trash2,
  Upload,
  FolderOpen,
  X,
} from 'lucide-react';
import { fsApi, type FileEntry } from '../../api';
import {
  Button,
  ConfirmDialog,
  ContextMenu,
  EmptyState,
  FileIcon,
  IconButton,
  Skeleton,
  type ContextMenuItem,
} from '../../components';
import { LINUX_QUICK_PLACES, LINUX_SYSTEM_PLACES } from '../../config/osConfig';
import { useOs } from '../../store/osContext';
import {
  formatBytes,
  formatDateTime,
  getEntryTypeLabel,
  sortEntries,
  type SortField,
  type SortOrder,
} from '../../utils/file';
import { getBreadcrumbs, getParentPath, normalizePath } from '../../utils/path';
import { NameModal, PropertiesModal } from './FileManagerModals';

export interface FileManagerViewProps {
  initialPath?: string;
}

type ViewMode = 'list' | 'grid';

function readFileAsBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const result = String(reader.result || '');
      const commaIdx = result.indexOf(',');
      resolve(commaIdx >= 0 ? result.slice(commaIdx + 1) : result);
    };
    reader.onerror = () => reject(new Error('读取本地文件失败'));
    reader.readAsDataURL(file);
  });
}

export function FileManagerView({ initialPath = '/home/dev/projects' }: FileManagerViewProps) {
  const {
    clipboard,
    setClipboard,
    openFileInEditor,
    pushToast,
    notifyFsChanged,
    fsRevision,
  } = useOs();

  const [history, setHistory] = useState<string[]>([normalizePath(initialPath)]);
  const [historyIdx, setHistoryIdx] = useState(0);
  const currentPath = history[historyIdx];

  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [viewMode, setViewMode] = useState<ViewMode>('list');
  const [sortField, setSortField] = useState<SortField>('name');
  const [sortOrder, setSortOrder] = useState<SortOrder>('asc');

  const [addressEditing, setAddressEditing] = useState(false);
  const [addressInput, setAddressInput] = useState(currentPath);

  const [searchQuery, setSearchQuery] = useState('');
  const [searchMode, setSearchMode] = useState(false);
  const [searchResults, setSearchResults] = useState<FileEntry[]>([]);

  const [createType, setCreateType] = useState<'folder' | 'file' | null>(null);
  const [renameTarget, setRenameTarget] = useState<FileEntry | null>(null);
  const [deleteTargets, setDeleteTargets] = useState<FileEntry[]>([]);
  const [propTarget, setPropTarget] = useState<FileEntry | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [dropTargetPath, setDropTargetPath] = useState<string | null>(null);

  const [contextMenu, setContextMenu] = useState<{
    open: boolean;
    x: number;
    y: number;
    entry: FileEntry | null;
  }>({ open: false, x: 0, y: 0, entry: null });

  const uploadInputRef = useRef<HTMLInputElement>(null);
  const containerRef = useRef<HTMLDivElement>(null);

  const loadDirectory = useCallback(async (dirPath: string) => {
    setLoading(true);
    setLoadError(null);
    try {
      const data = await fsApi.list(dirPath);
      setEntries(data.entries);
    } catch (err) {
      setEntries([]);
      setLoadError(err instanceof Error ? err.message : '加载目录失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    setAddressInput(currentPath);
    setSelectedPaths([]);
    setSearchMode(false);
    setSearchQuery('');
    void loadDirectory(currentPath);
  }, [currentPath, loadDirectory]);

  useEffect(() => {
    if (fsRevision > 0 && !searchMode) {
      void loadDirectory(currentPath);
    }
  }, [fsRevision, searchMode, currentPath, loadDirectory]);

  const navigateTo = useCallback(
    (nextPath: string) => {
      const norm = normalizePath(nextPath);
      if (norm === currentPath && !searchMode) {
        void loadDirectory(norm);
        return;
      }
      setHistory((prev) => [...prev.slice(0, historyIdx + 1), norm]);
      setHistoryIdx((idx) => idx + 1);
    },
    [currentPath, historyIdx, loadDirectory, searchMode]
  );

  const goBack = () => {
    if (historyIdx > 0) setHistoryIdx((i) => i - 1);
  };

  const goForward = () => {
    if (historyIdx < history.length - 1) setHistoryIdx((i) => i + 1);
  };

  const goUp = () => {
    const parent = getParentPath(currentPath);
    if (parent !== currentPath) navigateTo(parent);
  };

  const handleAddressSubmit = (e: FormEvent) => {
    e.preventDefault();
    setAddressEditing(false);
    if (addressInput.trim()) navigateTo(addressInput.trim());
  };

  const handleSearch = async (e: FormEvent) => {
    e.preventDefault();
    const q = searchQuery.trim();
    if (!q) {
      setSearchMode(false);
      return;
    }
    setLoading(true);
    setSearchMode(true);
    try {
      const data = await fsApi.search(currentPath, q);
      setSearchResults(data.entries);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '搜索失败');
      setSearchResults([]);
    } finally {
      setLoading(false);
    }
  };

  const clearSearch = () => {
    setSearchQuery('');
    setSearchMode(false);
    setSearchResults([]);
  };

  const visibleEntries = useMemo(() => {
    const base = searchMode ? searchResults : entries;
    return sortEntries(base, sortField, sortOrder);
  }, [entries, searchMode, searchResults, sortField, sortOrder]);

  const selectedEntries = useMemo(
    () => visibleEntries.filter((e) => selectedPaths.includes(e.path)),
    [visibleEntries, selectedPaths]
  );

  const toggleSort = (field: SortField) => {
    if (sortField === field) {
      setSortOrder((o) => (o === 'asc' ? 'desc' : 'asc'));
    } else {
      setSortField(field);
      setSortOrder('asc');
    }
  };

  const handleSelectEntry = (entry: FileEntry, e: ReactMouseEvent) => {
    e.stopPropagation();
    if (e.metaKey || e.ctrlKey) {
      setSelectedPaths((prev) =>
        prev.includes(entry.path) ? prev.filter((p) => p !== entry.path) : [...prev, entry.path]
      );
    } else {
      setSelectedPaths([entry.path]);
    }
  };

  const handleOpenEntry = (entry: FileEntry) => {
    if (entry.type === 'directory') {
      navigateTo(entry.path);
    } else {
      openFileInEditor(entry.path);
    }
  };

  const handleCreate = async (name: string): Promise<string | null> => {
    if (!createType) return null;
    setSubmitting(true);
    try {
      if (createType === 'folder') {
        await fsApi.mkdir(currentPath, name);
        pushToast('success', `已创建文件夹 ${name}`);
      } else {
        await fsApi.touch(currentPath, name, '');
        pushToast('success', `已创建文件 ${name}`);
      }
      setCreateType(null);
      notifyFsChanged();
      await loadDirectory(currentPath);
      return null;
    } catch (err) {
      return err instanceof Error ? err.message : '创建失败';
    } finally {
      setSubmitting(false);
    }
  };

  const handleRename = async (newName: string): Promise<string | null> => {
    if (!renameTarget) return null;
    setSubmitting(true);
    try {
      await fsApi.rename(renameTarget.path, newName);
      setRenameTarget(null);
      setSelectedPaths([]);
      pushToast('success', `已重命名为 ${newName}`);
      notifyFsChanged();
      await loadDirectory(currentPath);
      return null;
    } catch (err) {
      return err instanceof Error ? err.message : '重命名失败';
    } finally {
      setSubmitting(false);
    }
  };

  const handleDeleteConfirm = async () => {
    if (deleteTargets.length === 0) return;
    setSubmitting(true);
    try {
      await fsApi.remove(deleteTargets.map((d) => d.path));
      pushToast('success', `已删除 ${deleteTargets.length} 项`);
      setDeleteTargets([]);
      setSelectedPaths([]);
      notifyFsChanged();
      if (searchMode) {
        setSearchResults((prev) =>
          prev.filter((item) => !deleteTargets.some((d) => d.path === item.path))
        );
      } else {
        await loadDirectory(currentPath);
      }
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '删除失败');
    } finally {
      setSubmitting(false);
    }
  };

  const handleCopy = (targets: FileEntry[]) => {
    if (targets.length === 0) return;
    setClipboard({ mode: 'copy', paths: targets.map((t) => t.path) });
    pushToast('info', `已复制 ${targets.length} 项`);
  };

  const handleCut = (targets: FileEntry[]) => {
    if (targets.length === 0) return;
    setClipboard({ mode: 'cut', paths: targets.map((t) => t.path) });
    pushToast('info', `已剪切 ${targets.length} 项`);
  };

  const handlePaste = async () => {
    if (!clipboard || clipboard.paths.length === 0) return;
    try {
      if (clipboard.mode === 'copy') {
        await fsApi.copy(clipboard.paths, currentPath);
        pushToast('success', '已完成粘贴');
      } else {
        await fsApi.move(clipboard.paths, currentPath);
        setClipboard(null);
        pushToast('success', '已移动项目');
      }
      notifyFsChanged();
      await loadDirectory(currentPath);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '粘贴失败');
    }
  };

  const handleDownload = (entry: FileEntry) => {
    if (entry.type === 'directory') return;
    const link = document.createElement('a');
    link.href = fsApi.getDownloadUrl(entry.path);
    link.download = entry.name;
    document.body.appendChild(link);
    link.click();
    link.remove();
  };

  const handleUploadFiles = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    try {
      const payload = [];
      for (const f of Array.from(files)) {
        const contentBase64 = await readFileAsBase64(f);
        payload.push({ name: f.name, contentBase64 });
      }
      await fsApi.upload(currentPath, payload);
      pushToast('success', `已上传 ${payload.length} 个文件`);
      notifyFsChanged();
      await loadDirectory(currentPath);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '上传失败');
    } finally {
      if (uploadInputRef.current) uploadInputRef.current.value = '';
    }
  };

  const handleSaveMode = async (targetPath: string, mode: string): Promise<string | null> => {
    try {
      const updated = await fsApi.chmod(targetPath, mode);
      setEntries((prev) => prev.map((e) => (e.path === updated.path ? updated : e)));
      pushToast('success', `权限已更新为 ${updated.mode}`);
      return null;
    } catch (err) {
      return err instanceof Error ? err.message : '修改失败';
    }
  };

  // Drag-and-drop move between directories
  const handleItemDragStart = (entry: FileEntry, e: DragEvent) => {
    const paths = selectedPaths.includes(entry.path) ? selectedPaths : [entry.path];
    e.dataTransfer.setData('application/x-os-paths', JSON.stringify(paths));
    e.dataTransfer.effectAllowed = 'move';
  };

  const handleFolderDrop = async (targetDir: FileEntry, e: DragEvent) => {
    e.preventDefault();
    setDropTargetPath(null);
    if (targetDir.type !== 'directory') return;
    const raw = e.dataTransfer.getData('application/x-os-paths');
    if (!raw) return;
    try {
      const sources = JSON.parse(raw) as string[];
      if (!sources.length) return;
      await fsApi.move(sources, targetDir.path);
      pushToast('success', `已移动至 ${targetDir.name}`);
      notifyFsChanged();
      await loadDirectory(currentPath);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '移动失败');
    }
  };

  // Context Menu builder
  const openContextMenu = (e: ReactMouseEvent, entry: FileEntry | null) => {
    e.preventDefault();
    e.stopPropagation();
    if (entry && !selectedPaths.includes(entry.path)) {
      setSelectedPaths([entry.path]);
    }
    setContextMenu({ open: true, x: e.clientX, y: e.clientY, entry });
  };

  const contextItems = useMemo<ContextMenuItem[]>(() => {
    const target = contextMenu.entry;
    if (!target) {
      return [
        {
          id: 'new-folder',
          label: '新建文件夹',
          icon: <FolderPlus className="w-3.5 h-3.5" />,
          onClick: () => setCreateType('folder'),
        },
        {
          id: 'new-file',
          label: '新建文件',
          icon: <FilePlus2 className="w-3.5 h-3.5" />,
          onClick: () => setCreateType('file'),
        },
        {
          id: 'paste',
          label: '粘贴',
          icon: <ClipboardPaste className="w-3.5 h-3.5" />,
          shortcut: 'Ctrl+V',
          disabled: !clipboard,
          dividerBefore: true,
          onClick: () => void handlePaste(),
        },
        {
          id: 'refresh',
          label: '刷新',
          icon: <RefreshCw className="w-3.5 h-3.5" />,
          onClick: () => void loadDirectory(currentPath),
        },
      ];
    }

    const targets = selectedEntries.some((s) => s.path === target.path)
      ? selectedEntries
      : [target];

    const items: ContextMenuItem[] = [
      {
        id: 'open',
        label: target.type === 'directory' ? '打开' : '在编辑器中打开',
        icon:
          target.type === 'directory' ? (
            <FolderOpen className="w-3.5 h-3.5" />
          ) : (
            <Code2 className="w-3.5 h-3.5" />
          ),
        onClick: () => handleOpenEntry(target),
      },
      {
        id: 'copy',
        label: '复制',
        icon: <Copy className="w-3.5 h-3.5" />,
        shortcut: 'Ctrl+C',
        dividerBefore: true,
        onClick: () => handleCopy(targets),
      },
      {
        id: 'cut',
        label: '剪切',
        icon: <Scissors className="w-3.5 h-3.5" />,
        shortcut: 'Ctrl+X',
        onClick: () => handleCut(targets),
      },
      {
        id: 'rename',
        label: '重命名',
        icon: <Pencil className="w-3.5 h-3.5" />,
        shortcut: 'F2',
        disabled: targets.length !== 1,
        onClick: () => setRenameTarget(target),
      },
    ];

    if (target.type === 'file') {
      items.push({
        id: 'download',
        label: '下载',
        icon: <Download className="w-3.5 h-3.5" />,
        onClick: () => handleDownload(target),
      });
    }

    items.push(
      {
        id: 'delete',
        label: '删除',
        icon: <Trash2 className="w-3.5 h-3.5" />,
        shortcut: 'Del',
        danger: true,
        dividerBefore: true,
        onClick: () => setDeleteTargets(targets),
      },
      {
        id: 'props',
        label: '属性',
        icon: <Info className="w-3.5 h-3.5" />,
        disabled: targets.length !== 1,
        onClick: () => setPropTarget(target),
      }
    );

    return items;
  }, [contextMenu.entry, clipboard, selectedEntries, currentPath]);

  // Scoped keyboard shortcuts
  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const tag = (e.target as HTMLElement).tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA') return;

    if (e.key === 'F2' && selectedEntries.length === 1) {
      e.preventDefault();
      setRenameTarget(selectedEntries[0]);
    } else if (e.key === 'Delete' && selectedEntries.length > 0) {
      e.preventDefault();
      setDeleteTargets(selectedEntries);
    } else if (e.key === 'Backspace') {
      e.preventDefault();
      goUp();
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c' && selectedEntries.length > 0) {
      e.preventDefault();
      handleCopy(selectedEntries);
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'x' && selectedEntries.length > 0) {
      e.preventDefault();
      handleCut(selectedEntries);
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v' && clipboard) {
      e.preventDefault();
      void handlePaste();
    }
  };

  const breadcrumbs = getBreadcrumbs(currentPath);

  const renderSortIcon = (field: SortField) => {
    if (sortField !== field) return null;
    return sortOrder === 'asc' ? (
      <ArrowUp className="w-3 h-3 shrink-0" />
    ) : (
      <ArrowDown className="w-3 h-3 shrink-0" />
    );
  };

  return (
    <div
      ref={containerRef}
      tabIndex={-1}
      onKeyDown={handleKeyDown}
      className="h-full flex flex-col focus:outline-none text-slate-800 dark:text-slate-100"
    >
      {/* Navigation & Address Bar */}
      <div className="flex items-center gap-2 px-3 py-2 border-b border-slate-200/80 dark:border-slate-700/70 bg-white/50 dark:bg-slate-900/35 shrink-0">
        <div className="flex items-center gap-0.5 shrink-0">
          <IconButton label="后退" size="sm" disabled={historyIdx === 0} onClick={goBack}>
            <ArrowLeft className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton
            label="前进"
            size="sm"
            disabled={historyIdx >= history.length - 1}
            onClick={goForward}
          >
            <ArrowRight className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton label="上一级" size="sm" disabled={currentPath === '/'} onClick={goUp}>
            <ArrowUp className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton
            label="刷新"
            size="sm"
            onClick={() => (searchMode ? clearSearch() : void loadDirectory(currentPath))}
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </IconButton>
        </div>

        {/* Breadcrumb / Editable Path Bar */}
        {addressEditing ? (
          <form onSubmit={handleAddressSubmit} className="flex-1 min-w-0">
            <input
              type="text"
              autoFocus
              aria-label="路径地址栏"
              value={addressInput}
              onChange={(e) => setAddressInput(e.target.value)}
              onBlur={() => setAddressEditing(false)}
              className="w-full h-7.5 px-2.5 rounded-md border border-[#0067C0] dark:border-[#4CC2FF] bg-white dark:bg-slate-900 text-xs font-mono focus:outline-none"
            />
          </form>
        ) : (
          <div
            onClick={() => {
              setAddressInput(currentPath);
              setAddressEditing(true);
            }}
            className="flex-1 min-w-0 h-7.5 px-2 rounded-md border border-slate-200/90 dark:border-slate-700/80 bg-white/80 dark:bg-slate-900/60 flex items-center gap-0.5 overflow-x-auto cursor-text"
          >
            {breadcrumbs.map((crumb, idx) => (
              <div key={crumb.path} className="flex items-center shrink-0">
                {idx > 1 && (
                  <span className="text-slate-400 text-[11px] px-0.5" aria-hidden="true">
                    /
                  </span>
                )}
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    navigateTo(crumb.path);
                  }}
                  className="px-1.5 h-5.5 rounded text-xs font-mono hover:bg-slate-200/70 dark:hover:bg-slate-700/70 transition-colors cursor-pointer"
                >
                  {crumb.label}
                </button>
              </div>
            ))}
          </div>
        )}

        {/* Search Input */}
        <form onSubmit={handleSearch} className="w-48 shrink-0 hidden sm:block">
          <div className="flex items-center gap-1.5 h-7.5 px-2.5 rounded-md border border-slate-200/90 dark:border-slate-700/80 bg-white/80 dark:bg-slate-900/60 focus-within:border-[#0067C0] dark:focus-within:border-[#4CC2FF]">
            <Search className="w-3.5 h-3.5 text-slate-400 shrink-0" />
            <input
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="搜索当前目录"
              aria-label="搜索当前目录"
              className="w-full bg-transparent text-xs focus:outline-none placeholder:text-slate-400"
            />
            {searchQuery && (
              <button
                type="button"
                aria-label="清除搜索"
                onClick={clearSearch}
                className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            )}
          </div>
        </form>
      </div>

      {/* Command Bar */}
      <div className="flex items-center justify-between gap-2 px-3 py-1.5 border-b border-slate-200/75 dark:border-slate-700/65 bg-slate-50/60 dark:bg-slate-900/25 shrink-0 overflow-x-auto">
        <div className="flex items-center gap-1 shrink-0">
          <Button
            variant="ghost"
            size="sm"
            icon={<FolderPlus className="w-3.5 h-3.5 text-amber-500" />}
            onClick={() => setCreateType('folder')}
          >
            新建文件夹
          </Button>
          <Button
            variant="ghost"
            size="sm"
            icon={<FilePlus2 className="w-3.5 h-3.5 text-[#0067C0] dark:text-[#4CC2FF]" />}
            onClick={() => setCreateType('file')}
          >
            新建文件
          </Button>
          <Button
            variant="ghost"
            size="sm"
            icon={<Upload className="w-3.5 h-3.5" />}
            onClick={() => uploadInputRef.current?.click()}
          >
            上传
          </Button>
          <input
            ref={uploadInputRef}
            type="file"
            multiple
            className="hidden"
            onChange={(e) => void handleUploadFiles(e.target.files)}
          />

          <div className="w-px h-4 bg-slate-300/80 dark:bg-slate-700 mx-1" />

          <IconButton
            label="复制"
            size="sm"
            disabled={selectedEntries.length === 0}
            onClick={() => handleCopy(selectedEntries)}
          >
            <Copy className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton
            label="剪切"
            size="sm"
            disabled={selectedEntries.length === 0}
            onClick={() => handleCut(selectedEntries)}
          >
            <Scissors className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton
            label="粘贴"
            size="sm"
            disabled={!clipboard}
            onClick={() => void handlePaste()}
          >
            <ClipboardPaste className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton
            label="重命名"
            size="sm"
            disabled={selectedEntries.length !== 1}
            onClick={() => setRenameTarget(selectedEntries[0])}
          >
            <Pencil className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton
            label="删除"
            size="sm"
            disabled={selectedEntries.length === 0}
            onClick={() => setDeleteTargets(selectedEntries)}
          >
            <Trash2 className="w-3.5 h-3.5" />
          </IconButton>
        </div>

        <div className="flex items-center gap-0.5 shrink-0 p-0.5 rounded-md bg-slate-200/70 dark:bg-slate-800/80">
          <IconButton
            label="列表视图"
            size="sm"
            active={viewMode === 'list'}
            onClick={() => setViewMode('list')}
          >
            <List className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton
            label="图标视图"
            size="sm"
            active={viewMode === 'grid'}
            onClick={() => setViewMode('grid')}
          >
            <LayoutGrid className="w-3.5 h-3.5" />
          </IconButton>
        </div>
      </div>

      {/* Main Split: Sidebar + File Pane */}
      <div className="flex-1 min-h-0 flex">
        {/* Sidebar */}
        <aside className="w-44 shrink-0 border-r border-slate-200/75 dark:border-slate-700/65 bg-slate-50/45 dark:bg-slate-900/20 overflow-y-auto py-2 px-2 flex flex-col gap-4 hidden md:flex">
          <div className="flex flex-col gap-0.5">
            <span className="px-2 pb-1 text-[11px] font-medium text-slate-500 dark:text-slate-400">
              快速访问
            </span>
            {LINUX_QUICK_PLACES.map((place) => {
              const active = currentPath === place.path && !searchMode;
              const Icon =
                place.path === '/home/dev'
                  ? Home
                  : place.path === '/home/dev/projects'
                    ? FolderKanban
                    : place.path === '/home/dev/scripts'
                      ? TerminalSquare
                      : FileText;
              return (
                <button
                  key={place.path}
                  type="button"
                  onClick={() => navigateTo(place.path)}
                  className={`flex items-center gap-2 px-2 h-7.5 rounded-md text-xs text-left transition-colors cursor-pointer ${
                    active
                      ? 'bg-[#0067C0]/12 text-[#0067C0] dark:bg-[#4CC2FF]/15 dark:text-[#4CC2FF] font-medium'
                      : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-700/50'
                  }`}
                >
                  <Icon className="w-3.5 h-3.5 shrink-0" />
                  <span className="truncate">{place.label}</span>
                </button>
              );
            })}
          </div>

          <div className="flex flex-col gap-0.5">
            <span className="px-2 pb-1 text-[11px] font-medium text-slate-500 dark:text-slate-400">
              系统目录
            </span>
            {LINUX_SYSTEM_PLACES.map((place) => {
              const active = currentPath === place.path && !searchMode;
              const Icon =
                place.path === '/'
                  ? HardDrive
                  : place.path === '/etc'
                    ? SlidersHorizontal
                    : place.path === '/var/log'
                      ? ScrollText
                      : place.path === '/opt'
                        ? AppWindow
                        : Clock;
              return (
                <button
                  key={place.path}
                  type="button"
                  onClick={() => navigateTo(place.path)}
                  className={`flex items-center gap-2 px-2 h-7.5 rounded-md text-xs text-left transition-colors cursor-pointer ${
                    active
                      ? 'bg-[#0067C0]/12 text-[#0067C0] dark:bg-[#4CC2FF]/15 dark:text-[#4CC2FF] font-medium'
                      : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-700/50'
                  }`}
                >
                  <Icon className="w-3.5 h-3.5 shrink-0" />
                  <span className="truncate">{place.label}</span>
                </button>
              );
            })}
          </div>
        </aside>

        {/* Content Pane */}
        <main
          className="flex-1 min-w-0 overflow-auto"
          onClick={() => setSelectedPaths([])}
          onContextMenu={(e) => openContextMenu(e, null)}
        >
          {loading ? (
            <Skeleton rows={7} />
          ) : loadError ? (
            <EmptyState
              icon={<FolderOpen className="w-5 h-5" />}
              title={loadError}
              action={
                <Button variant="secondary" size="sm" onClick={() => void loadDirectory(currentPath)}>
                  重试
                </Button>
              }
            />
          ) : visibleEntries.length === 0 ? (
            <EmptyState
              icon={searchMode ? <Search className="w-5 h-5" /> : <FolderOpen className="w-5 h-5" />}
              title={searchMode ? '未找到匹配项' : '此文件夹为空'}
              action={
                searchMode ? (
                  <Button variant="secondary" size="sm" onClick={clearSearch}>
                    返回目录
                  </Button>
                ) : (
                  <Button
                    variant="secondary"
                    size="sm"
                    icon={<FilePlus2 className="w-3.5 h-3.5" />}
                    onClick={() => setCreateType('file')}
                  >
                    新建文件
                  </Button>
                )
              }
            />
          ) : viewMode === 'list' ? (
            <table className="w-full text-xs border-collapse">
              <thead className="sticky top-0 z-10 bg-slate-50/95 dark:bg-slate-900/90 backdrop-blur border-b border-slate-200/80 dark:border-slate-700/70 text-slate-500 dark:text-slate-400">
                <tr>
                  <th className="text-left font-medium py-2 pl-3 pr-2">
                    <button
                      type="button"
                      onClick={() => toggleSort('name')}
                      className="inline-flex items-center gap-1 hover:text-slate-800 dark:hover:text-slate-100 cursor-pointer"
                    >
                      名称 {renderSortIcon('name')}
                    </button>
                  </th>
                  <th className="text-left font-medium py-2 px-2 w-36 hidden lg:table-cell">
                    <button
                      type="button"
                      onClick={() => toggleSort('modifiedAt')}
                      className="inline-flex items-center gap-1 hover:text-slate-800 dark:hover:text-slate-100 cursor-pointer"
                    >
                      修改时间 {renderSortIcon('modifiedAt')}
                    </button>
                  </th>
                  <th className="text-left font-medium py-2 px-2 w-24 hidden sm:table-cell">
                    <button
                      type="button"
                      onClick={() => toggleSort('type')}
                      className="inline-flex items-center gap-1 hover:text-slate-800 dark:hover:text-slate-100 cursor-pointer"
                    >
                      类型 {renderSortIcon('type')}
                    </button>
                  </th>
                  <th className="text-right font-medium py-2 px-2 w-20">
                    <button
                      type="button"
                      onClick={() => toggleSort('size')}
                      className="inline-flex items-center gap-1 hover:text-slate-800 dark:hover:text-slate-100 cursor-pointer"
                    >
                      大小 {renderSortIcon('size')}
                    </button>
                  </th>
                  <th className="text-right font-medium py-2 pl-2 pr-3 w-16 hidden xl:table-cell">
                    权限
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200/50 dark:divide-slate-800/70">
                {visibleEntries.map((entry) => {
                  const selected = selectedPaths.includes(entry.path);
                  const isCut = clipboard?.mode === 'cut' && clipboard.paths.includes(entry.path);
                  const isDropTarget = dropTargetPath === entry.path;

                  return (
                    <tr
                      key={entry.path}
                      draggable
                      onDragStart={(e) => handleItemDragStart(entry, e)}
                      onDragOver={(e) => {
                        if (entry.type === 'directory') {
                          e.preventDefault();
                          setDropTargetPath(entry.path);
                        }
                      }}
                      onDragLeave={() => {
                        if (dropTargetPath === entry.path) setDropTargetPath(null);
                      }}
                      onDrop={(e) => void handleFolderDrop(entry, e)}
                      onClick={(e) => handleSelectEntry(entry, e)}
                      onDoubleClick={() => handleOpenEntry(entry)}
                      onContextMenu={(e) => openContextMenu(e, entry)}
                      className={`h-9 transition-colors cursor-default select-none ${
                        selected
                          ? 'bg-[#0067C0]/12 dark:bg-[#4CC2FF]/15 text-slate-900 dark:text-white'
                          : isDropTarget
                            ? 'bg-amber-500/15 ring-1 ring-inset ring-amber-500/50'
                            : 'hover:bg-slate-100/80 dark:hover:bg-slate-800/55'
                      } ${isCut ? 'opacity-50' : ''}`}
                    >
                      <td className="py-1.5 pl-3 pr-2 max-w-[280px]">
                        <div className="flex items-center gap-2 min-w-0">
                          <FileIcon type={entry.type} ext={entry.ext} name={entry.name} className="w-4 h-4" />
                          <span className="truncate font-medium">{entry.name}</span>
                        </div>
                      </td>
                      <td className="py-1.5 px-2 text-slate-500 dark:text-slate-400 font-mono tabular-nums whitespace-nowrap hidden lg:table-cell">
                        {formatDateTime(entry.modifiedAt)}
                      </td>
                      <td className="py-1.5 px-2 text-slate-500 dark:text-slate-400 whitespace-nowrap hidden sm:table-cell">
                        {getEntryTypeLabel(entry)}
                      </td>
                      <td className="py-1.5 px-2 text-right text-slate-600 dark:text-slate-300 font-mono tabular-nums whitespace-nowrap">
                        {entry.type === 'directory' ? '-' : formatBytes(entry.size)}
                      </td>
                      <td className="py-1.5 pl-2 pr-3 text-right text-slate-500 dark:text-slate-400 font-mono tabular-nums hidden xl:table-cell">
                        {entry.mode}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          ) : (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(108px,1fr))] gap-2 p-3">
              {visibleEntries.map((entry) => {
                const selected = selectedPaths.includes(entry.path);
                const isCut = clipboard?.mode === 'cut' && clipboard.paths.includes(entry.path);
                const isDropTarget = dropTargetPath === entry.path;

                return (
                  <button
                    key={entry.path}
                    type="button"
                    draggable
                    onDragStart={(e) => handleItemDragStart(entry, e)}
                    onDragOver={(e) => {
                      if (entry.type === 'directory') {
                        e.preventDefault();
                        setDropTargetPath(entry.path);
                      }
                    }}
                    onDragLeave={() => {
                      if (dropTargetPath === entry.path) setDropTargetPath(null);
                    }}
                    onDrop={(e) => void handleFolderDrop(entry, e)}
                    onClick={(e) => handleSelectEntry(entry, e)}
                    onDoubleClick={() => handleOpenEntry(entry)}
                    onContextMenu={(e) => openContextMenu(e, entry)}
                    className={`flex flex-col items-center gap-2 p-2.5 rounded-lg text-center transition-colors cursor-default ${
                      selected
                        ? 'bg-[#0067C0]/14 ring-1 ring-[#0067C0]/40 dark:bg-[#4CC2FF]/15 dark:ring-[#4CC2FF]/40'
                        : isDropTarget
                          ? 'bg-amber-500/15 ring-1 ring-amber-500/50'
                          : 'hover:bg-slate-100/80 dark:hover:bg-slate-800/55'
                    } ${isCut ? 'opacity-50' : ''}`}
                  >
                    <FileIcon type={entry.type} ext={entry.ext} name={entry.name} className="w-10 h-10" />
                    <span className="text-xs leading-snug line-clamp-2 break-all w-full">
                      {entry.name}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </main>
      </div>

      {/* Status Bar */}
      <div className="h-7 px-3 flex items-center justify-between border-t border-slate-200/75 dark:border-slate-700/65 bg-slate-50/70 dark:bg-slate-900/35 text-[11px] text-slate-600 dark:text-slate-400 tabular-nums shrink-0">
        <div className="flex items-center gap-2">
          <span>{visibleEntries.length} 个项目</span>
          {selectedEntries.length > 0 && (
            <>
              <span aria-hidden="true">·</span>
              <span>已选择 {selectedEntries.length} 项</span>
            </>
          )}
        </div>
        {searchMode && (
          <button
            type="button"
            onClick={clearSearch}
            className="text-[#0067C0] dark:text-[#4CC2FF] hover:underline cursor-pointer"
          >
            退出搜索
          </button>
        )}
      </div>

      {/* Modals & Menus */}
      <NameModal
        open={createType !== null}
        title={createType === 'folder' ? '新建文件夹' : '新建文件'}
        placeholder={createType === 'folder' ? 'folder-name' : 'filename.ts'}
        confirmText="创建"
        submitting={submitting}
        onSubmit={handleCreate}
        onClose={() => setCreateType(null)}
      />

      <NameModal
        open={renameTarget !== null}
        title="重命名"
        initialValue={renameTarget?.name || ''}
        confirmText="重命名"
        submitting={submitting}
        onSubmit={handleRename}
        onClose={() => setRenameTarget(null)}
      />

      <ConfirmDialog
        open={deleteTargets.length > 0}
        title="删除确认"
        targetLabel={
          deleteTargets.length === 1
            ? deleteTargets[0].name
            : `已选中的 ${deleteTargets.length} 个项目`
        }
        confirmText="删除"
        danger
        loading={submitting}
        onConfirm={() => void handleDeleteConfirm()}
        onCancel={() => setDeleteTargets([])}
      />

      <PropertiesModal
        entry={propTarget}
        onClose={() => setPropTarget(null)}
        onSaveMode={handleSaveMode}
      />

      <ContextMenu
        open={contextMenu.open}
        x={contextMenu.x}
        y={contextMenu.y}
        items={contextItems}
        onClose={() => setContextMenu((prev) => ({ ...prev, open: false }))}
      />
    </div>
  );
}
