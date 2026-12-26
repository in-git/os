import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from 'react';
import { Trash2 } from 'lucide-react';
import { terminalApi } from '../../api';
import { IconButton } from '../../components';
import { useOs } from '../../store/osContext';

interface TerminalLine {
  id: number;
  cwd: string;
  command: string;
  stdout: string;
  stderr: string;
}

export function TerminalView() {
  const { notifyFsChanged } = useOs();
  const [cwd, setCwd] = useState('/home/dev');
  const [input, setInput] = useState('');
  const [lines, setLines] = useState<TerminalLine[]>([]);
  const [cmdHistory, setCmdHistory] = useState<string[]>([]);
  const [histIdx, setHistIdx] = useState<number>(-1);
  const [running, setRunning] = useState(false);

  const lineSeq = useRef(1);
  const scrollRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight });
  }, [lines]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const cmd = input.trim();
    if (!cmd || running) return;

    setInput('');
    setHistIdx(-1);
    setCmdHistory((prev) => [cmd, ...prev.slice(0, 49)]);

    if (cmd === 'clear') {
      setLines([]);
      return;
    }

    setRunning(true);
    try {
      const res = await terminalApi.exec({ command: cmd, cwd });
      setLines((prev) => [
        ...prev,
        {
          id: lineSeq.current++,
          cwd,
          command: cmd,
          stdout: res.stdout,
          stderr: res.stderr,
        },
      ]);
      setCwd(res.cwd);
      const firstToken = cmd.split(/\s+/)[0];
      if (['mkdir', 'touch', 'rm', 'mv', 'cp'].includes(firstToken) && res.exitCode === 0) {
        notifyFsChanged();
      }
    } catch (err) {
      setLines((prev) => [
        ...prev,
        {
          id: lineSeq.current++,
          cwd,
          command: cmd,
          stdout: '',
          stderr: err instanceof Error ? err.message : '执行失败',
        },
      ]);
    } finally {
      setRunning(false);
      window.requestAnimationFrame(() => inputRef.current?.focus());
    }
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (cmdHistory.length === 0) return;
      const next = Math.min(histIdx + 1, cmdHistory.length - 1);
      setHistIdx(next);
      setInput(cmdHistory[next]);
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (histIdx <= 0) {
        setHistIdx(-1);
        setInput('');
        return;
      }
      const next = histIdx - 1;
      setHistIdx(next);
      setInput(cmdHistory[next]);
    }
  };

  return (
    <div
      className="h-full flex flex-col bg-[#0f141c] text-slate-100 font-mono text-xs"
      onClick={() => inputRef.current?.focus()}
    >
      <div className="h-8 px-3 flex items-center justify-between border-b border-slate-800 bg-[#141a24] shrink-0">
        <span className="text-[11px] text-slate-400 truncate">
          dev@linux-node-01:{cwd}
        </span>
        <IconButton
          label="清屏"
          size="sm"
          onClick={(e) => {
            e.stopPropagation();
            setLines([]);
          }}
          className="text-slate-400 hover:text-slate-100 hover:bg-slate-800"
        >
          <Trash2 className="w-3.5 h-3.5" />
        </IconButton>
      </div>

      <div ref={scrollRef} className="flex-1 overflow-y-auto p-3 flex flex-col gap-2 select-text">
        {lines.map((line) => (
          <div key={line.id} className="flex flex-col gap-0.5">
            <div className="flex items-start gap-2 break-all">
              <span className="text-emerald-400 shrink-0">
                dev@linux:{line.cwd}$
              </span>
              <span className="text-slate-100">{line.command}</span>
            </div>
            {line.stdout && (
              <pre className="whitespace-pre-wrap break-words text-slate-200 leading-relaxed pl-0">
                {line.stdout}
              </pre>
            )}
            {line.stderr && (
              <pre className="whitespace-pre-wrap break-words text-rose-400 leading-relaxed pl-0">
                {line.stderr}
              </pre>
            )}
          </div>
        ))}

        <form onSubmit={(e) => void handleSubmit(e)} className="flex items-center gap-2">
          <span className="text-emerald-400 shrink-0">dev@linux:{cwd}$</span>
          <input
            ref={inputRef}
            autoFocus
            type="text"
            aria-label="终端命令输入"
            value={input}
            disabled={running}
            spellCheck={false}
            autoComplete="off"
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={handleKeyDown}
            className="flex-1 min-w-0 bg-transparent text-slate-100 focus:outline-none caret-emerald-400"
          />
        </form>
      </div>
    </div>
  );
}
