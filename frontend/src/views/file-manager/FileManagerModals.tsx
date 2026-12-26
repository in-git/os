import { useEffect, useState, type FormEvent } from 'react';
import { Button, FileIcon, Input, Modal } from '../../components';
import type { FileEntry } from '../../api/types';
import {
  formatBytes,
  formatDateTime,
  getEntryTypeLabel,
  validateEntryName,
  validateOctalMode,
} from '../../utils/file';

export interface NameModalProps {
  open: boolean;
  title: string;
  initialValue?: string;
  placeholder?: string;
  confirmText?: string;
  submitting?: boolean;
  onSubmit: (value: string) => Promise<string | null> | string | null;
  onClose: () => void;
}

export function NameModal({
  open,
  title,
  initialValue = '',
  placeholder = '',
  confirmText = '确定',
  submitting = false,
  onSubmit,
  onClose,
}: NameModalProps) {
  const [value, setValue] = useState(initialValue);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setValue(initialValue);
      setError(null);
    }
  }, [open, initialValue]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const validationError = validateEntryName(value);
    if (validationError) {
      setError(validationError);
      return;
    }
    const serverError = await onSubmit(value.trim());
    if (serverError) {
      setError(serverError);
    }
  };

  return (
    <Modal
      open={open}
      title={title}
      widthClass="max-w-sm"
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button variant="primary" onClick={handleSubmit} disabled={submitting}>
            {confirmText}
          </Button>
        </>
      }
    >
      <form onSubmit={handleSubmit} className="flex flex-col gap-3">
        <Input
          autoFocus
          label="名称"
          value={value}
          placeholder={placeholder}
          maxLength={255}
          error={error}
          onChange={(e) => {
            setValue(e.target.value);
            if (error) setError(null);
          }}
        />
      </form>
    </Modal>
  );
}

export interface PropertiesModalProps {
  entry: FileEntry | null;
  onClose: () => void;
  onSaveMode: (targetPath: string, mode: string) => Promise<string | null>;
}

export function PropertiesModal({ entry, onClose, onSaveMode }: PropertiesModalProps) {
  const [mode, setMode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (entry) {
      setMode(entry.mode);
      setError(null);
    }
  }, [entry]);

  if (!entry) return null;

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    const validationError = validateOctalMode(mode);
    if (validationError) {
      setError(validationError);
      return;
    }
    setSaving(true);
    const serverErr = await onSaveMode(entry.path, mode.trim());
    setSaving(false);
    if (serverErr) {
      setError(serverErr);
    } else {
      onClose();
    }
  };

  const rows = [
    { label: '类型', value: getEntryTypeLabel(entry) },
    { label: '路径', value: entry.path, mono: true },
    { label: '大小', value: entry.type === 'directory' ? '-' : formatBytes(entry.size), mono: true },
    { label: '所有者', value: `${entry.owner}:${entry.group}`, mono: true },
    { label: '修改时间', value: formatDateTime(entry.modifiedAt), mono: true },
  ];

  return (
    <Modal
      open={Boolean(entry)}
      title="属性"
      widthClass="max-w-md"
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={saving}>
            关闭
          </Button>
          <Button
            variant="primary"
            onClick={handleSave}
            disabled={saving || mode.trim() === entry.mode}
          >
            应用权限
          </Button>
        </>
      }
    >
      <form onSubmit={handleSave} className="flex flex-col gap-4">
        <div className="flex items-center gap-3 pb-3 border-b border-slate-200/80 dark:border-slate-700/70">
          <FileIcon type={entry.type} ext={entry.ext} name={entry.name} className="w-8 h-8" />
          <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 break-all">
            {entry.name}
          </span>
        </div>

        <dl className="grid grid-cols-[72px_1fr] gap-y-2.5 gap-x-3 text-xs">
          {rows.map((row) => (
            <div key={row.label} className="contents">
              <dt className="text-slate-500 dark:text-slate-400">{row.label}</dt>
              <dd
                className={`text-slate-800 dark:text-slate-100 break-all ${
                  row.mono ? 'font-mono tabular-nums' : ''
                }`}
              >
                {row.value}
              </dd>
            </div>
          ))}
        </dl>

        <div className="pt-2 border-t border-slate-200/80 dark:border-slate-700/70">
          <Input
            label="权限 (八进制)"
            value={mode}
            maxLength={4}
            error={error}
            className="font-mono tabular-nums"
            onChange={(e) => {
              setMode(e.target.value);
              if (error) setError(null);
            }}
          />
        </div>
      </form>
    </Modal>
  );
}
