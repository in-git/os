import { useCallback, useEffect, useState } from 'react';
import {
  Code2,
  FilePlus2,
  PanelLeft,
  RefreshCw,
  Save,
  WrapText,
  X,
  Minus,
  Plus,
} from 'lucide-react';
import { fsApi, type FileEntry } from '../../api';
import {
  Button,
  ConfirmDialog,
  EmptyState,
  FileIcon,
  IconButton,
} from '../../components';
import { useOs } from '../../store/osContext';
import { detectLanguage, sortEntries, type CodeLanguage } from '../../utils/file';
import { getBaseName, getExtName } from '../../utils/path';
import { NameModal } from '../file-manager/FileManagerModals';
import { CodeMirrorPane } from './CodeMirrorPane';
import { EditorTreeNode } from './EditorTreeNode';

interface EditorTab {
  path: string;
  name: string;
  content: string;
  savedContent: string;
  language: CodeLanguage;
}

const LANGUAGE_LABELS: Record<CodeLanguage, string> = {
  typescript: 'TypeScript',
  javascript: 'JavaScript',
  python: 'Python',
  json: 'JSON',
  html: 'HTML',
  css: 'CSS',
  markdown: 'Markdown',
  sql: 'SQL',
  xml: 'XML',
  yaml: 'YAML',
  plain: 'Plain Text',
};

const WORKSPACE_ROOT = '/home/dev/projects';

export interface CodeEditorViewProps {
  initialFilePath?: string;
}

export function CodeEditorView({ initialFilePath }: CodeEditorViewProps) {
  const { theme, openFileRequest, pushToast, notifyFsChanged, fsRevision } = useOs();

  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [treeEntries, setTreeEntries] = useState<FileEntry[]>([]);
  const [treeLoading, setTreeLoading] = useState(true);

  const [tabs, setTabs] = useState<EditorTab[]>([]);
  const [activePath, setActivePath] = useState<string | null>(null);
  const [cursor, setCursor] = useState({ line: 1, col: 1 });
  const [wordWrap, setWordWrap] = useState(false);
  const [fontSize, setFontSize] = useState(13);
  const [saving, setSaving] = useState(false);

  const [closeConfirmPath, setCloseConfirmPath] = useState<string | null>(null);
  const [newFileOpen, setNewFileOpen] = useState(false);
  const [creating, setCreating] = useState(false);

  const loadWorkspaceTree = useCallback(async () => {
    setTreeLoading(true);
    try {
      const res = await fsApi.list(WORKSPACE_ROOT);
      setTreeEntries(sortEntries(res.entries, 'name', 'asc'));
    } catch {
      setTreeEntries([]);
    } finally {
      setTreeLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadWorkspaceTree();
  }, [loadWorkspaceTree, fsRevision]);

  const openFile = useCallback(
    async (filePath: string) => {
      const existing = tabs.find((t) => t.path === filePath);
      if (existing) {
        setActivePath(filePath);
        return;
      }
      try {
        const res = await fsApi.read(filePath);
        const name = res.name || getBaseName(filePath);
        const newTab: EditorTab = {
          path: res.path,
          name,
          content: res.content,
          savedContent: res.content,
          language: detectLanguage(name),
        };
        setTabs((prev) => (prev.some((t) => t.path === res.path) ? prev : [...prev, newTab]));
        setActivePath(res.path);
      } catch (err) {
        pushToast('error', err instanceof Error ? err.message : '打开文件失败');
      }
    },
    [tabs, pushToast]
  );

  // Open initial file or file dispatched from File Manager / Start Menu
  useEffect(() => {
    if (initialFilePath) {
      void openFile(initialFilePath);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (openFileRequest?.path) {
      void openFile(openFileRequest.path);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [openFileRequest?.nonce]);

  const activeTab = tabs.find((t) => t.path === activePath) || null;
  const activeDirty = activeTab ? activeTab.content !== activeTab.savedContent : false;

  const handleSave = useCallback(async () => {
    if (!activeTab) return;
    setSaving(true);
    try {
      await fsApi.write(activeTab.path, activeTab.content);
      setTabs((prev) =>
        prev.map((t) =>
          t.path === activeTab.path ? { ...t, savedContent: t.content } : t
        )
      );
      pushToast('success', `已保存 ${activeTab.name}`);
      notifyFsChanged();
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '保存失败');
    } finally {
      setSaving(false);
    }
  }, [activeTab, pushToast, notifyFsChanged]);

  const handleContentChange = useCallback(
    (next: string) => {
      if (!activePath) return;
      setTabs((prev) =>
        prev.map((t) => (t.path === activePath ? { ...t, content: next } : t))
      );
    },
    [activePath]
  );

  const performCloseTab = (targetPath: string) => {
    setTabs((prev) => {
      const idx = prev.findIndex((t) => t.path === targetPath);
      const next = prev.filter((t) => t.path !== targetPath);
      if (activePath === targetPath) {
        const fallback = next[idx] || next[idx - 1] || null;
        setActivePath(fallback ? fallback.path : null);
      }
      return next;
    });
    setCloseConfirmPath(null);
  };

  const requestCloseTab = (targetPath: string) => {
    const tab = tabs.find((t) => t.path === targetPath);
    if (!tab) return;
    if (tab.content !== tab.savedContent) {
      setCloseConfirmPath(targetPath);
    } else {
      performCloseTab(targetPath);
    }
  };

  const handleCreateFile = async (name: string): Promise<string | null> => {
    setCreating(true);
    try {
      const entry = await fsApi.touch(WORKSPACE_ROOT, name, '');
      setNewFileOpen(false);
      notifyFsChanged();
      await loadWorkspaceTree();
      await openFile(entry.path);
      return null;
    } catch (err) {
      return err instanceof Error ? err.message : '创建失败';
    } finally {
      setCreating(false);
    }
  };

  return (
    <div className="h-full flex flex-col text-slate-800 dark:text-slate-100">
      {/* Toolbar */}
      <div className="h-9 px-2 flex items-center justify-between gap-2 border-b border-slate-200/80 dark:border-slate-700/70 bg-slate-50/70 dark:bg-slate-900/40 shrink-0">
        <div className="flex items-center gap-1">
          <IconButton
            label={sidebarOpen ? '隐藏目录树' : '显示目录树'}
            size="sm"
            active={sidebarOpen}
            onClick={() => setSidebarOpen((v) => !v)}
          >
            <PanelLeft className="w-3.5 h-3.5" />
          </IconButton>
          <IconButton label="新建文件" size="sm" onClick={() => setNewFileOpen(true)}>
            <FilePlus2 className="w-3.5 h-3.5" />
          </IconButton>
          <Button
            variant={activeDirty ? 'primary' : 'ghost'}
            size="sm"
            disabled={!activeTab || saving}
            icon={<Save className="w-3.5 h-3.5" />}
            onClick={() => void handleSave()}
          >
            保存
          </Button>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          <IconButton
            label="自动换行"
            size="sm"
            active={wordWrap}
            onClick={() => setWordWrap((v) => !v)}
          >
            <WrapText className="w-3.5 h-3.5" />
          </IconButton>
          <div className="flex items-center gap-0.5 ml-1">
            <IconButton
              label="缩小字号"
              size="sm"
              disabled={fontSize <= 11}
              onClick={() => setFontSize((s) => Math.max(11, s - 1))}
            >
              <Minus className="w-3 h-3" />
            </IconButton>
            <span className="text-[11px] font-mono tabular-nums w-7 text-center text-slate-600 dark:text-slate-300">
              {fontSize}
            </span>
            <IconButton
              label="放大字号"
              size="sm"
              disabled={fontSize >= 20}
              onClick={() => setFontSize((s) => Math.min(20, s + 1))}
            >
              <Plus className="w-3 h-3" />
            </IconButton>
          </div>
        </div>
      </div>

      {/* Main Split */}
      <div className="flex-1 min-h-0 flex">
        {sidebarOpen && (
          <aside className="w-56 shrink-0 border-r border-slate-200/80 dark:border-slate-700/70 bg-slate-50/50 dark:bg-slate-900/25 flex flex-col min-h-0">
            <div className="flex items-center justify-between px-3 h-8 border-b border-slate-200/60 dark:border-slate-800/70 shrink-0">
              <span className="text-[11px] font-semibold text-slate-600 dark:text-slate-300 truncate">
                工作区
              </span>
              <IconButton label="刷新目录树" size="sm" onClick={() => void loadWorkspaceTree()}>
                <RefreshCw className={`w-3 h-3 ${treeLoading ? 'animate-spin' : ''}`} />
              </IconButton>
            </div>
            <div className="flex-1 overflow-y-auto py-1">
              {treeEntries.map((entry) => (
                <EditorTreeNode
                  key={entry.path}
                  entry={entry}
                  depth={0}
                  activePath={activePath}
                  onOpenFile={(p) => void openFile(p)}
                />
              ))}
            </div>
          </aside>
        )}

        <div className="flex-1 min-w-0 flex flex-col min-h-0">
          {/* Tabs Bar */}
          {tabs.length > 0 && (
            <div className="h-8.5 flex items-center overflow-x-auto border-b border-slate-200/80 dark:border-slate-700/70 bg-slate-100/75 dark:bg-slate-900/50 shrink-0">
              {tabs.map((tab) => {
                const isActive = tab.path === activePath;
                const dirty = tab.content !== tab.savedContent;
                return (
                  <div
                    key={tab.path}
                    className={`group flex items-center gap-1.5 h-full pl-2.5 pr-1.5 border-r border-slate-200/70 dark:border-slate-800 shrink-0 transition-colors ${
                      isActive
                        ? 'bg-white dark:bg-[#282c34] text-slate-900 dark:text-slate-100 border-t-2 border-t-[#0067C0] dark:border-t-[#4CC2FF]'
                        : 'text-slate-600 dark:text-slate-400 hover:bg-slate-200/50 dark:hover:bg-slate-800/60 border-t-2 border-t-transparent'
                    }`}
                  >
                    <button
                      type="button"
                      onClick={() => setActivePath(tab.path)}
                      className="flex items-center gap-1.5 h-full text-xs cursor-pointer"
                    >
                      <FileIcon type="file" ext={getExtName(tab.name)} name={tab.name} className="w-3.5 h-3.5" />
                      <span className="max-w-[140px] truncate">{tab.name}</span>
                      {dirty && (
                        <span
                          aria-label="未保存"
                          className="w-1.5 h-1.5 rounded-full bg-amber-500 shrink-0"
                        />
                      )}
                    </button>
                    <button
                      type="button"
                      aria-label={`关闭标签 ${tab.name}`}
                      onClick={() => requestCloseTab(tab.path)}
                      className="w-5 h-5 rounded flex items-center justify-center text-slate-400 hover:bg-slate-200/80 dark:hover:bg-slate-700/80 hover:text-slate-800 dark:hover:text-white cursor-pointer"
                    >
                      <X className="w-3 h-3" />
                    </button>
                  </div>
                );
              })}
            </div>
          )}

          {/* Editor Canvas */}
          <div className="flex-1 min-h-0">
            {activeTab ? (
              <CodeMirrorPane
                docKey={activeTab.path}
                value={activeTab.content}
                language={activeTab.language}
                theme={theme}
                wordWrap={wordWrap}
                fontSize={fontSize}
                onChange={handleContentChange}
                onSave={() => void handleSave()}
                onCursorChange={(line, col) => setCursor({ line, col })}
              />
            ) : (
              <div className="h-full flex items-center justify-center bg-white/60 dark:bg-[#1e222a]/70">
                <EmptyState
                  icon={<Code2 className="w-5 h-5" />}
                  title="选择左侧文件或新建文件开始编辑"
                  action={
                    <Button
                      variant="secondary"
                      size="sm"
                      icon={<FilePlus2 className="w-3.5 h-3.5" />}
                      onClick={() => setNewFileOpen(true)}
                    >
                      新建文件
                    </Button>
                  }
                />
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Status Bar */}
      <div className="h-6.5 px-3 flex items-center justify-between border-t border-slate-200/75 dark:border-slate-700/65 bg-slate-50/80 dark:bg-slate-900/50 text-[11px] text-slate-600 dark:text-slate-400 tabular-nums shrink-0">
        <span className="font-mono truncate pr-3">{activeTab ? activeTab.path : '-'}</span>
        <div className="flex items-center gap-3 shrink-0 font-mono">
          {activeTab && (
            <>
              <span>
                行 {cursor.line}, 列 {cursor.col}
              </span>
              <span aria-hidden="true">·</span>
              <span>{LANGUAGE_LABELS[activeTab.language]}</span>
              <span aria-hidden="true">·</span>
              <span>UTF-8</span>
            </>
          )}
        </div>
      </div>

      <NameModal
        open={newFileOpen}
        title="新建文件"
        placeholder="example.ts"
        confirmText="创建"
        submitting={creating}
        onSubmit={handleCreateFile}
        onClose={() => setNewFileOpen(false)}
      />

      <ConfirmDialog
        open={closeConfirmPath !== null}
        title="放弃未保存的更改"
        targetLabel={closeConfirmPath ? getBaseName(closeConfirmPath) : ''}
        confirmText="关闭不保存"
        danger
        onConfirm={() => {
          if (closeConfirmPath) performCloseTab(closeConfirmPath);
        }}
        onCancel={() => setCloseConfirmPath(null)}
      />
    </div>
  );
}
