import { useState } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { fsApi, type FileEntry } from '../../api';
import { FileIcon } from '../../components';
import { sortEntries } from '../../utils/file';

export interface EditorTreeNodeProps {
  entry: FileEntry;
  depth: number;
  activePath: string | null;
  onOpenFile: (filePath: string) => void;
}

export function EditorTreeNode({
  entry,
  depth,
  activePath,
  onOpenFile,
}: EditorTreeNodeProps) {
  const [expanded, setExpanded] = useState(false);
  const [children, setChildren] = useState<FileEntry[] | null>(null);
  const [loading, setLoading] = useState(false);

  const isDir = entry.type === 'directory';
  const isActive = !isDir && activePath === entry.path;

  const handleClick = async () => {
    if (!isDir) {
      onOpenFile(entry.path);
      return;
    }
    const nextExpanded = !expanded;
    setExpanded(nextExpanded);
    if (nextExpanded && children === null) {
      setLoading(true);
      try {
        const res = await fsApi.list(entry.path);
        setChildren(sortEntries(res.entries, 'name', 'asc'));
      } catch {
        setChildren([]);
      } finally {
        setLoading(false);
      }
    }
  };

  return (
    <div>
      <button
        type="button"
        onClick={() => void handleClick()}
        style={{ paddingLeft: `${depth * 12 + 8}px` }}
        className={`w-full flex items-center gap-1.5 pr-2 h-7 text-xs text-left transition-colors cursor-pointer ${
          isActive
            ? 'bg-[#0067C0]/14 text-[#0067C0] dark:bg-[#4CC2FF]/15 dark:text-[#4CC2FF] font-medium'
            : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-700/50'
        }`}
      >
        {isDir ? (
          <span className="w-3.5 h-3.5 flex items-center justify-center shrink-0 text-slate-400">
            {expanded ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
          </span>
        ) : (
          <span className="w-3.5 shrink-0" />
        )}
        <FileIcon type={entry.type} ext={entry.ext} name={entry.name} open={expanded} className="w-3.5 h-3.5" />
        <span className="truncate">{entry.name}</span>
      </button>

      {isDir && expanded && (
        <div>
          {loading ? (
            <div
              style={{ paddingLeft: `${(depth + 1) * 12 + 24}px` }}
              className="py-1 text-[11px] text-slate-400"
            >
              加载中...
            </div>
          ) : children && children.length > 0 ? (
            children.map((child) => (
              <EditorTreeNode
                key={child.path}
                entry={child}
                depth={depth + 1}
                activePath={activePath}
                onOpenFile={onOpenFile}
              />
            ))
          ) : null}
        </div>
      )}
    </div>
  );
}
