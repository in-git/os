import { Button } from '../Button';
import { Modal } from '../Modal';

export interface ConfirmDialogProps {
  open: boolean;
  title: string;
  targetLabel?: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
  loading?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmDialog({
  open,
  title,
  targetLabel,
  confirmText = '确定',
  cancelText = '取消',
  danger = false,
  loading = false,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  return (
    <Modal
      open={open}
      title={title}
      widthClass="max-w-sm"
      onClose={onCancel}
      footer={
        <>
          <Button variant="secondary" onClick={onCancel} disabled={loading}>
            {cancelText}
          </Button>
          <Button
            variant={danger ? 'danger' : 'primary'}
            onClick={onConfirm}
            disabled={loading}
          >
            {confirmText}
          </Button>
        </>
      }
    >
      {targetLabel && (
        <p className="text-xs text-slate-800 dark:text-slate-200 font-medium break-all">
          {targetLabel}
        </p>
      )}
    </Modal>
  );
}
