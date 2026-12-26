import { useMemo, useState } from 'react';
import { LayoutGrid, Search } from 'lucide-react';
import { AppIcon, FileIcon } from '../../components';
import { APP_LIST } from '../../config/osConfig';
import { useOs } from '../../store/osContext';

export function StartMenu() {
  const { account, startOpen, setStartOpen, openApp, openFileInEditor, recentFiles } = useOs();
  const username = account?.username || 'dev';
  const [query, setQuery] = useState('');

  const filteredApps = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return APP_LIST;
    return APP_LIST.filter((app) => app.title.toLowerCase().includes(q));
  }, [query]);

  const filteredRecent = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return recentFiles.slice(0, 6);
    return recentFiles.filter(
      (item) =>
        item.name.toLowerCase().includes(q) || item.path.toLowerCase().includes(q)
    );
  }, [query, recentFiles]);

  if (!startOpen) return null;

  return (
    <div
      className="fixed inset-0 z-[8000]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) setStartOpen(false);
      }}
    >
      <div
        role="dialog"
        aria-label="开始菜单"
        className="fixed bottom-15 left-1/2 -translate-x-1/2 w-[540px] max-w-[calc(100vw-24px)] rounded-2xl border border-slate-200/80 dark:border-slate-700/75 acrylic-panel shadow-2xl overflow-hidden animate-flyout-up"
      >
        <div className="p-5 pb-4 flex flex-col gap-5">
          {/* Search */}
          <div className="flex items-center gap-2.5 h-9 px-3.5 rounded-full bg-white/85 dark:bg-slate-900/75 border border-slate-200/90 dark:border-slate-700/80 focus-within:border-[#0067C0] dark:focus-within:border-[#4CC2FF]">
            <Search className="w-4 h-4 text-slate-400 shrink-0" />
            <input
              type="text"
              autoFocus
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索应用或文件"
              aria-label="搜索应用或文件"
              className="w-full bg-transparent text-xs text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none"
            />
          </div>

          {/* Pinned Apps */}
          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between px-1">
              <span className="text-xs font-semibold text-slate-800 dark:text-slate-100">
                已固定
              </span>
              <LayoutGrid className="w-3.5 h-3.5 text-slate-400" />
            </div>
            <div className="grid grid-cols-4 gap-2">
              {filteredApps.map((app) => (
                <button
                  key={app.id}
                  type="button"
                  onClick={() => openApp(app.id)}
                  className="flex flex-col items-center gap-2 py-3 px-2 rounded-xl hover:bg-slate-200/65 dark:hover:bg-slate-700/50 transition-colors cursor-pointer"
                >
                  <AppIcon appId={app.id} size="lg" />
                  <span className="text-xs text-slate-800 dark:text-slate-100 truncate max-w-full">
                    {app.title}
                  </span>
                </button>
              ))}
            </div>
          </div>

          {/* Recent Files */}
          {filteredRecent.length > 0 && (
            <div className="flex flex-col gap-2">
              <span className="text-xs font-semibold text-slate-800 dark:text-slate-100 px-1">
                最近打开
              </span>
              <div className="grid grid-cols-2 gap-1.5">
                {filteredRecent.map((item) => (
                  <button
                    key={item.path}
                    type="button"
                    onClick={() => openFileInEditor(item.path)}
                    className="flex items-center gap-2.5 px-2.5 py-2 rounded-lg hover:bg-slate-200/65 dark:hover:bg-slate-700/50 text-left transition-colors cursor-pointer"
                  >
                    <FileIcon type="file" name={item.name} ext={item.name.includes('.') ? item.name.slice(item.name.lastIndexOf('.')) : ''} className="w-4 h-4" />
                    <div className="min-w-0 flex-1">
                      <div className="text-xs font-medium text-slate-800 dark:text-slate-100 truncate">
                        {item.name}
                      </div>
                      <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 truncate">
                        {item.path}
                      </div>
                    </div>
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between px-5 py-3 border-t border-slate-200/75 dark:border-slate-700/65 bg-slate-100/60 dark:bg-slate-900/50">
          <div className="flex items-center gap-2.5">
            <span className="w-7 h-7 rounded-full bg-[#0067C0] dark:bg-[#4CC2FF] text-white dark:text-slate-950 text-xs font-semibold flex items-center justify-center">
              {username.charAt(0).toUpperCase()}
            </span>
            <span className="text-xs font-medium text-slate-800 dark:text-slate-100 truncate max-w-[160px]">
              {username}
            </span>
          </div>
          <button
            type="button"
            onClick={() => {
              setStartOpen(false);
              openApp('settings');
            }}
            className="text-xs text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white px-2.5 py-1 rounded-md hover:bg-slate-200/60 dark:hover:bg-slate-700/60 transition-colors cursor-pointer"
          >
            系统设置
          </button>
        </div>
      </div>
    </div>
  );
}
