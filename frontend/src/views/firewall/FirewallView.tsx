import { useCallback, useEffect, useState, type FormEvent } from 'react';
import {
  ArrowDownLeft,
  ArrowUpRight,
  History,
  Pencil,
  Plus,
  RefreshCw,
  ShieldAlert,
  Trash2,
} from 'lucide-react';
import {
  firewallApi,
  type FirewallRuleInput,
} from '../../api';
import type {
  FirewallAction,
  FirewallChange,
  FirewallDirection,
  FirewallProtocol,
  FirewallRule,
  FirewallStatus,
  ListeningPort,
} from '../../api/types';
import { Button, ConfirmDialog, IconButton, Input, Modal } from '../../components';
import { useOs } from '../../store/osContext';

const SENSITIVE_PORTS = new Set([22, 3389, 3306, 5432, 6379, 27017, 9200]);

interface RuleForm {
  direction: FirewallDirection;
  port: string;
  portEnd: string;
  protocol: FirewallProtocol;
  action: FirewallAction;
  addresses: string;
  comment: string;
  enabled: boolean;
}

const emptyForm = (): RuleForm => ({
  direction: 'ingress',
  port: '',
  portEnd: '',
  protocol: 'tcp',
  action: 'accept',
  addresses: '',
  comment: '',
  enabled: true,
});

function formFromRule(rule: FirewallRule): RuleForm {
  return {
    direction: rule.direction,
    port: String(rule.port),
    portEnd: rule.portEnd === rule.port ? '' : String(rule.portEnd),
    protocol: rule.protocol,
    action: rule.action,
    addresses: rule.addresses.join(', '),
    comment: rule.comment,
    enabled: rule.enabled,
  };
}

function parseAddresses(raw: string): string[] {
  return raw.split(/[,，\s]+/).map((s) => s.trim()).filter(Boolean);
}

function isValidAddress(addr: string): boolean {
  if (addr.includes('/')) {
    const [ip, bits] = addr.split('/');
    const version = isValidIP(ip);
    if (!version || !/^\d+$/.test(bits)) return false;
    return Number(bits) <= (version === 6 ? 128 : 32);
  }
  return isValidIP(addr) !== 0;
}

function isValidIP(ip: string): number {
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(ip)) {
    return ip.split('.').every((n) => Number(n) <= 255) ? 4 : 0;
  }
  if (!ip.includes(':') || ip.includes(':::')) return 0;
  const halves = ip.split('::');
  if (halves.length > 2) return 0;
  const left = halves[0] ? halves[0].split(':') : [];
  const right = halves[1] ? halves[1].split(':') : [];
  const groups = [...left, ...right];
  if (groups.some((g) => !/^[0-9a-fA-F]{1,4}$/.test(g))) return 0;
  if (halves.length === 1) return groups.length === 8 ? 6 : 0;
  return groups.length <= 7 ? 6 : 0;
}

function validateForm(form: RuleForm): Record<string, string> {
  const errors: Record<string, string> = {};
  const port = Number(form.port);
  const portEnd = form.portEnd.trim() ? Number(form.portEnd) : port;
  if (!Number.isInteger(port) || port < 1 || port > 65535) errors.port = '端口需在 1-65535 之间';
  if (!Number.isInteger(portEnd) || portEnd < port || portEnd > 65535) errors.portEnd = '结束端口无效';
  for (const addr of parseAddresses(form.addresses)) {
    if (!isValidAddress(addr)) {
      errors.addresses = `地址格式无效: ${addr}`;
      break;
    }
  }
  if (parseAddresses(form.addresses).length > 20) errors.addresses = '最多 20 个地址';
  if (form.comment.length > 64 || !/^[\p{Script=Han}a-zA-Z0-9 _.-]*$/u.test(form.comment)) {
    errors.comment = '备注最多 64 字符，仅支持中英文、数字、空格及 -_.';
  }
  return errors;
}

function toPayload(form: RuleForm, confirm = false): FirewallRuleInput {
  const port = Number(form.port);
  return {
    direction: form.direction,
    port,
    portEnd: form.portEnd.trim() ? Number(form.portEnd) : port,
    protocol: form.protocol,
    action: form.action,
    addresses: parseAddresses(form.addresses),
    comment: form.comment.trim(),
    enabled: form.enabled,
    confirm,
  };
}

function isRisky(payload: FirewallRuleInput): boolean {
  if (payload.direction !== 'ingress' || payload.action !== 'accept') return false;
  const wideRange = payload.portEnd !== payload.port;
  if (!SENSITIVE_PORTS.has(payload.port) && !wideRange) return false;
  return payload.addresses.length === 0 || payload.addresses.some((a) => a === '0.0.0.0/0' || a === '::/0');
}

function portLabel(rule: FirewallRule): string {
  return rule.portEnd === rule.port ? String(rule.port) : `${rule.port}-${rule.portEnd}`;
}

function actionClass(action: FirewallAction): string {
  if (action === 'accept') return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300';
  if (action === 'drop') return 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300';
  return 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300';
}

const ACTION_LABEL: Record<FirewallAction, string> = { accept: '允许', drop: '拒绝', reject: '拒绝并响应' };

export function FirewallView() {
  const { pushToast } = useOs();
  const [status, setStatus] = useState<FirewallStatus | null>(null);
  const [rules, setRules] = useState<FirewallRule[]>([]);
  const [ports, setPorts] = useState<ListeningPort[]>([]);
  const [changes, setChanges] = useState<FirewallChange[]>([]);
  const [tab, setTab] = useState<'rules' | 'ports'>('rules');
  const [filter, setFilter] = useState<'all' | FirewallDirection>('all');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

  const [editor, setEditor] = useState<{ rule?: FirewallRule; preset?: Partial<FirewallRule> } | null>(null);
  const [form, setForm] = useState<RuleForm>(emptyForm());
  const [formErrors, setFormErrors] = useState<Record<string, string>>({});
  const [deleteTarget, setDeleteTarget] = useState<FirewallRule | null>(null);
  const [riskPayload, setRiskPayload] = useState<FirewallRuleInput | null>(null);
  const [historyOpen, setHistoryOpen] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [s, r, p, c] = await Promise.all([
        firewallApi.getStatus(),
        firewallApi.getRules(),
        firewallApi.getPorts(),
        firewallApi.getChanges(),
      ]);
      setStatus(s);
      setRules(r);
      setPorts(p);
      setChanges(c);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '加载防火墙失败');
    } finally {
      setLoading(false);
    }
  }, [pushToast]);

  useEffect(() => {
    void load();
  }, [load]);

  const mutate = async (fn: () => Promise<unknown>, message: string) => {
    setBusy(true);
    try {
      await fn();
      await load();
      pushToast('success', message);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '操作失败');
      throw err;
    } finally {
      setBusy(false);
    }
  };

  const openCreate = (preset?: Partial<FirewallRule>) => {
    setEditor({ preset });
    setForm({ ...emptyForm(), ...(preset ? formFromRule(preset as FirewallRule) : {}) });
    setFormErrors({});
  };

  const openEdit = (rule: FirewallRule) => {
    setEditor({ rule });
    setForm(formFromRule(rule));
    setFormErrors({});
  };

  const submitForm = (e: FormEvent) => {
    e.preventDefault();
    const errors = validateForm(form);
    setFormErrors(errors);
    if (Object.keys(errors).length > 0) return;
    const payload = toPayload(form);
    if (isRisky(payload) && !payload.confirm) {
      setRiskPayload(payload);
      return;
    }
    void commitRule(payload);
  };

  const commitRule = async (payload: FirewallRuleInput) => {
    setRiskPayload(null);
    setEditor(null);
    try {
      await mutate(
        () => editor?.rule
          ? firewallApi.updateRule(editor.rule.id, payload)
          : firewallApi.createRule(payload),
        editor?.rule ? '规则已更新并生效' : '规则已添加并生效'
      );
    } catch {
      // toast already shown
    }
  };

  const quickPortRule = (port: ListeningPort, action: 'accept' | 'drop') => {
    openCreate({
      direction: 'ingress',
      port: port.port,
      portEnd: port.port,
      protocol: port.protocol === 'udp' ? 'udp' : 'tcp',
      action,
      addresses: [],
      comment: port.process,
    });
  };

  const visibleRules = rules.filter((r) => filter === 'all' || r.direction === filter);
  const modeLabel = status?.mode === 'ssh-nftables' ? '远程 Linux' : status?.mode === 'disabled' ? '已禁用' : '模拟主机';
  const modeClass = status?.mode === 'ssh-nftables'
    ? 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:border-emerald-500/30'
    : status?.mode === 'disabled'
      ? 'bg-rose-50 text-rose-700 border-rose-200 dark:bg-rose-500/15 dark:text-rose-300 dark:border-rose-500/30'
      : 'bg-slate-100 text-slate-600 border-slate-200 dark:bg-slate-800 dark:text-slate-300 dark:border-slate-700';

  return (
    <div className="h-full flex flex-col text-slate-800 dark:text-slate-100">
      <div className="flex items-center justify-between gap-2 px-4 py-2.5 border-b border-slate-200/80 dark:border-slate-700/70 bg-slate-50/60 dark:bg-slate-900/35">
        <div className="flex items-center gap-2.5">
          <span
            title={status?.host || ''}
            className={`inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md border text-xs font-medium ${modeClass}`}
          >
            <span className="w-1.5 h-1.5 rounded-full bg-current" />
            {modeLabel}
          </span>
          <div className="flex items-center gap-0.5 p-0.5 rounded-lg bg-slate-200/70 dark:bg-slate-800/80">
            {(['rules', 'ports'] as const).map((key) => (
              <button
                key={key}
                type="button"
                onClick={() => setTab(key)}
                className={`px-3 h-6.5 rounded-md text-xs font-medium transition-colors cursor-pointer ${
                  tab === key
                    ? 'bg-white dark:bg-slate-700 text-slate-900 dark:text-white shadow-sm'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
                }`}
              >
                {key === 'rules' ? `规则 ${rules.length}` : `监听端口 ${ports.length}`}
              </button>
            ))}
          </div>
          {tab === 'rules' && (
            <div className="flex items-center gap-0.5">
              {(['all', 'ingress', 'egress'] as const).map((key) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => setFilter(key)}
                  className={`px-2 h-6 rounded text-xs cursor-pointer transition-colors ${
                    filter === key
                      ? 'text-[#0067C0] dark:text-[#4CC2FF] bg-[#0067C0]/10 dark:bg-[#4CC2FF]/15 font-medium'
                      : 'text-slate-500 dark:text-slate-400 hover:bg-slate-200/70 dark:hover:bg-slate-800'
                  }`}
                >
                  {key === 'all' ? '全部' : key === 'ingress' ? '入站' : '出站'}
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          {status && (
            <select
              aria-label="入站默认策略"
              value={status.defaultInput}
              disabled={busy || !status.canApply}
              onChange={(e) => {
                const next = e.target.value as 'drop' | 'accept';
                void mutate(() => firewallApi.setPolicy(next, status.defaultOutput), '默认策略已更新');
              }}
              className="h-7 px-2 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs text-slate-800 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF] disabled:opacity-50"
            >
              <option value="drop">默认拒绝入站</option>
              <option value="accept">默认允许入站</option>
            </select>
          )}
          <IconButton label="刷新" size="sm" onClick={() => void load()}>
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </IconButton>
          <Button variant="ghost" size="sm" icon={<History className="w-3.5 h-3.5" />} onClick={() => setHistoryOpen(true)}>
            变更记录
          </Button>
          <Button variant="primary" size="sm" icon={<Plus className="w-3.5 h-3.5" />} onClick={() => openCreate()} disabled={status?.canApply === false}>
            新增规则
          </Button>
        </div>
      </div>

      <div className="flex-1 overflow-auto px-4 py-3">
        {tab === 'rules' ? (
          <table className="w-full text-xs border-collapse">
            <thead className="sticky top-0 z-10 bg-slate-50/95 dark:bg-slate-900/95 text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-200 dark:border-slate-700/80">
                <th className="text-left font-medium py-2 pl-2 w-16">方向</th>
                <th className="text-left font-medium py-2 w-28">端口</th>
                <th className="text-left font-medium py-2 w-16">协议</th>
                <th className="text-left font-medium py-2">地址</th>
                <th className="text-left font-medium py-2 w-24">动作</th>
                <th className="text-left font-medium py-2">备注</th>
                <th className="text-left font-medium py-2 w-16">启用</th>
                <th className="text-right font-medium py-2 pr-2 w-20">操作</th>
              </tr>
            </thead>
            <tbody>
              {visibleRules.map((rule) => {
                const DirIcon = rule.direction === 'ingress' ? ArrowDownLeft : ArrowUpRight;
                return (
                  <tr
                    key={rule.id}
                    className={`border-b border-slate-200/70 dark:border-slate-800 hover:bg-slate-100/70 dark:hover:bg-slate-800/50 ${rule.enabled ? '' : 'opacity-50'}`}
                  >
                    <td className="py-2 pl-2">
                      <span className="inline-flex items-center gap-1 text-slate-600 dark:text-slate-300">
                        <DirIcon className="w-3.5 h-3.5" />
                        {rule.direction === 'ingress' ? '入站' : '出站'}
                      </span>
                    </td>
                    <td className="py-2 font-mono">{portLabel(rule)}</td>
                    <td className="py-2 uppercase text-slate-600 dark:text-slate-400">{rule.protocol}</td>
                    <td className="py-2 font-mono text-slate-600 dark:text-slate-300 truncate max-w-[220px]">
                      {rule.addresses.length ? rule.addresses.join(', ') : '任意'}
                    </td>
                    <td className="py-2">
                      <span className={`inline-flex px-2 py-0.5 rounded text-[11px] font-medium ${actionClass(rule.action)}`}>
                        {ACTION_LABEL[rule.action]}
                      </span>
                    </td>
                    <td className="py-2 text-slate-600 dark:text-slate-300 truncate max-w-[180px]">
                      {rule.comment || (rule.builtin ? '内置' : '')}
                    </td>
                    <td className="py-2">
                      <button
                        type="button"
                        role="switch"
                        aria-checked={rule.enabled}
                        aria-label={`${rule.enabled ? '停用' : '启用'}规则`}
                        disabled={busy}
                        onClick={() => {
                          void mutate(() => firewallApi.toggleRule(rule.id, !rule.enabled), rule.enabled ? '规则已停用' : '规则已启用').catch(() => {});
                        }}
                        className={`w-8 h-4.5 rounded-full transition-colors cursor-pointer relative ${
                          rule.enabled ? 'bg-[#0067C0] dark:bg-[#4CC2FF]' : 'bg-slate-300 dark:bg-slate-600'
                        }`}
                      >
                        <span className={`absolute top-0.5 w-3.5 h-3.5 rounded-full bg-white transition-all ${rule.enabled ? 'left-4' : 'left-0.5'}`} />
                      </button>
                    </td>
                    <td className="py-2 pr-2">
                      <div className="flex items-center justify-end gap-0.5">
                        <IconButton label="编辑" size="sm" onClick={() => openEdit(rule)}>
                          <Pencil className="w-3.5 h-3.5" />
                        </IconButton>
                        <IconButton label="删除" size="sm" onClick={() => setDeleteTarget(rule)}>
                          <Trash2 className="w-3.5 h-3.5 text-rose-500" />
                        </IconButton>
                      </div>
                    </td>
                  </tr>
                );
              })}
              {visibleRules.length === 0 && (
                <tr>
                  <td colSpan={8} className="py-10 text-center text-slate-400 dark:text-slate-500">暂无规则</td>
                </tr>
              )}
            </tbody>
          </table>
        ) : (
          <table className="w-full text-xs border-collapse">
            <thead className="sticky top-0 z-10 bg-slate-50/95 dark:bg-slate-900/95 text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-200 dark:border-slate-700/80">
                <th className="text-left font-medium py-2 pl-2 w-20">端口</th>
                <th className="text-left font-medium py-2 w-16">协议</th>
                <th className="text-left font-medium py-2 w-32">监听地址</th>
                <th className="text-left font-medium py-2">进程</th>
                <th className="text-left font-medium py-2 w-24">状态</th>
                <th className="text-right font-medium py-2 pr-2 w-36">操作</th>
              </tr>
            </thead>
            <tbody>
              {ports.map((port) => (
                <tr key={`${port.protocol}-${port.address}-${port.port}`} className="border-b border-slate-200/70 dark:border-slate-800 hover:bg-slate-100/70 dark:hover:bg-slate-800/50">
                  <td className="py-2 pl-2 font-mono font-medium">{port.port}</td>
                  <td className="py-2 uppercase text-slate-600 dark:text-slate-400">{port.protocol}</td>
                  <td className="py-2 font-mono text-slate-600 dark:text-slate-300">{port.address}</td>
                  <td className="py-2">{port.process || '—'}</td>
                  <td className="py-2">
                    {port.exposed ? (
                      <span className="inline-flex items-center gap-1 text-amber-600 dark:text-amber-400">
                        <ShieldAlert className="w-3.5 h-3.5" />
                        未放行
                      </span>
                    ) : (
                      <span className="text-emerald-600 dark:text-emerald-400">已放行</span>
                    )}
                  </td>
                  <td className="py-2 pr-2">
                    <div className="flex items-center justify-end gap-1">
                      <Button size="sm" variant="ghost" onClick={() => quickPortRule(port, 'accept')}>放行</Button>
                      <Button size="sm" variant="ghost" onClick={() => quickPortRule(port, 'drop')}>阻断</Button>
                    </div>
                  </td>
                </tr>
              ))}
              {ports.length === 0 && (
                <tr><td colSpan={6} className="py-10 text-center text-slate-400 dark:text-slate-500">暂无监听端口</td></tr>
              )}
            </tbody>
          </table>
        )}
      </div>

      <Modal
        open={editor !== null}
        title={editor?.rule ? '编辑规则' : '新增规则'}
        widthClass="max-w-lg"
        onClose={() => setEditor(null)}
        footer={
          <>
            <Button variant="secondary" onClick={() => setEditor(null)}>取消</Button>
            <Button type="submit" form="firewall-rule-form" variant="primary" disabled={busy}>{editor?.rule ? '保存并生效' : '添加并生效'}</Button>
          </>
        }
      >
        <form id="firewall-rule-form" onSubmit={submitForm} className="flex flex-col gap-3">
          <div className="grid grid-cols-2 gap-3">
            <div className="flex flex-col gap-1">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300">方向</label>
              <select
                value={form.direction}
                onChange={(e) => setForm({ ...form, direction: e.target.value as FirewallDirection })}
                className="h-8.5 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs text-slate-900 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF]"
              >
                <option value="ingress">入站</option>
                <option value="egress">出站</option>
              </select>
            </div>
            <div className="flex flex-col gap-1">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300">协议</label>
              <select
                value={form.protocol}
                onChange={(e) => setForm({ ...form, protocol: e.target.value as FirewallProtocol })}
                className="h-8.5 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs text-slate-900 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF]"
              >
                <option value="tcp">TCP</option>
                <option value="udp">UDP</option>
              </select>
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <Input label="起始端口" type="number" min={1} max={65535} value={form.port} error={formErrors.port} onChange={(e) => setForm({ ...form, port: e.target.value })} />
            <Input label="结束端口（可选）" type="number" min={1} max={65535} placeholder={form.port || '单端口'} value={form.portEnd} error={formErrors.portEnd} onChange={(e) => setForm({ ...form, portEnd: e.target.value })} />
          </div>
          <div className="flex flex-col gap-1">
            <label className="text-xs font-medium text-slate-700 dark:text-slate-300">动作</label>
            <select
              value={form.action}
              onChange={(e) => setForm({ ...form, action: e.target.value as FirewallAction })}
              className="h-8.5 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs text-slate-900 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF]"
            >
              <option value="accept">允许</option>
              <option value="drop">拒绝</option>
              <option value="reject">拒绝并响应</option>
            </select>
          </div>
          <Input
            label={form.direction === 'ingress' ? '来源 IP / CIDR（逗号分隔，留空为任意）' : '目标 IP / CIDR（逗号分隔，留空为任意）'}
            placeholder="10.0.0.0/8, 192.168.1.10"
            value={form.addresses}
            error={formErrors.addresses}
            onChange={(e) => setForm({ ...form, addresses: e.target.value })}
          />
          <Input label="备注" maxLength={64} value={form.comment} error={formErrors.comment} onChange={(e) => setForm({ ...form, comment: e.target.value })} />
          <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
            <input type="checkbox" checked={form.enabled} onChange={(e) => setForm({ ...form, enabled: e.target.checked })} className="accent-[#0067C0] dark:accent-[#4CC2FF]" />
            启用规则
          </label>
        </form>
      </Modal>

      <ConfirmDialog
        open={riskPayload !== null}
        title="确认开放高危端口"
        targetLabel={riskPayload ? `${riskPayload.direction === 'ingress' ? '入站' : '出站'} ${riskPayload.port}${riskPayload.portEnd !== riskPayload.port ? `-${riskPayload.portEnd}` : ''}/${riskPayload.protocol} → ${ACTION_LABEL[riskPayload.action]}（${riskPayload.addresses.length ? riskPayload.addresses.join(', ') : '任意地址'}）` : ''}
        confirmText="确认生效"
        danger
        onCancel={() => setRiskPayload(null)}
        onConfirm={() => {
          if (riskPayload) void commitRule({ ...riskPayload, confirm: true });
        }}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        title="删除规则"
        targetLabel={deleteTarget ? `${deleteTarget.direction === 'ingress' ? '入站' : '出站'} ${portLabel(deleteTarget)}/${deleteTarget.protocol}` : ''}
        confirmText="删除"
        danger
        loading={busy}
        onCancel={() => setDeleteTarget(null)}
        onConfirm={() => {
          const target = deleteTarget;
          setDeleteTarget(null);
          if (target) {
            void mutate(() => firewallApi.deleteRule(target.id), '规则已删除').catch(() => {});
          }
        }}
      />

      <Modal
        open={historyOpen}
        title="变更记录"
        widthClass="max-w-2xl"
        onClose={() => setHistoryOpen(false)}
      >
        <div className="max-h-80 overflow-auto">
          <table className="w-full text-xs border-collapse">
            <thead className="sticky top-0 bg-slate-50/95 dark:bg-slate-900/95 text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-200 dark:border-slate-700">
                <th className="text-left py-1.5 font-medium">时间</th>
                <th className="text-left py-1.5 font-medium">来源</th>
                <th className="text-left py-1.5 font-medium">操作</th>
                <th className="text-left py-1.5 font-medium">结果</th>
                <th className="text-right py-1.5 font-medium">操作</th>
              </tr>
            </thead>
            <tbody>
              {changes.map((change) => (
                <tr key={change.id} className="border-b border-slate-200/70 dark:border-slate-800">
                  <td className="py-1.5 font-mono text-[11px] text-slate-500 dark:text-slate-400">{new Date(change.createdAt).toLocaleString('zh-CN', { hour12: false })}</td>
                  <td className="py-1.5">{change.actor}</td>
                  <td className="py-1.5 font-mono">{change.action} {change.target}</td>
                  <td className="py-1.5">{change.status === 200 ? <span className="text-emerald-600 dark:text-emerald-400">成功</span> : <span className="text-rose-600 dark:text-rose-400" title={change.error}>失败</span>}</td>
                  <td className="py-1.5 text-right">
                    {change.status === 200 && (
                      <Button size="sm" variant="ghost" disabled={busy} onClick={() => {
                        void mutate(() => firewallApi.rollback(change.id), '已回滚').catch(() => {});
                      }}>回滚</Button>
                    )}
                  </td>
                </tr>
              ))}
              {changes.length === 0 && (
                <tr><td colSpan={5} className="py-8 text-center text-slate-400 dark:text-slate-500">暂无变更</td></tr>
              )}
            </tbody>
          </table>
        </div>
      </Modal>
    </div>
  );
}
