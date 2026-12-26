import { requestJson } from './http';
import type { FirewallChange, FirewallRule, FirewallStatus, ListeningPort } from './types';

export interface FirewallRuleInput {
  direction: 'ingress' | 'egress';
  port: number;
  portEnd: number;
  protocol: 'tcp' | 'udp';
  action: 'accept' | 'drop' | 'reject';
  addresses: string[];
  comment: string;
  enabled: boolean;
  confirm?: boolean;
}

export const firewallApi = {
  getStatus(): Promise<FirewallStatus> {
    return requestJson<FirewallStatus>('/api/firewall/status');
  },

  getRules(): Promise<FirewallRule[]> {
    return requestJson<FirewallRule[]>('/api/firewall/rules');
  },

  getPorts(): Promise<ListeningPort[]> {
    return requestJson<ListeningPort[]>('/api/firewall/ports');
  },

  getChanges(): Promise<FirewallChange[]> {
    return requestJson<FirewallChange[]>('/api/firewall/changes');
  },

  createRule(payload: FirewallRuleInput): Promise<{ rule: FirewallRule; version: number; updatedAt: string }> {
    return requestJson('/api/firewall/rules', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  updateRule(id: string, payload: FirewallRuleInput): Promise<{ rule: FirewallRule; version: number; updatedAt: string }> {
    return requestJson(`/api/firewall/rules/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  },

  toggleRule(id: string, enabled: boolean): Promise<{ rule: FirewallRule; version: number; updatedAt: string }> {
    return requestJson(`/api/firewall/rules/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled }),
    });
  },

  deleteRule(id: string): Promise<{ version: number; updatedAt: string }> {
    return requestJson(`/api/firewall/rules/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
  },

  setPolicy(input: 'drop' | 'accept', output: 'drop' | 'accept'): Promise<FirewallStatus> {
    return requestJson('/api/firewall/policy', {
      method: 'POST',
      body: JSON.stringify({ input, output }),
    });
  },

  rollback(changeId?: number): Promise<FirewallStatus> {
    return requestJson('/api/firewall/rollback', {
      method: 'POST',
      body: JSON.stringify({ changeId: changeId ?? 0 }),
    });
  },
};
