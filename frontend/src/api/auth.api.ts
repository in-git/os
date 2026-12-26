import { requestJson } from './http';
import type { Account, AuthStatus } from './types';

export interface SetupPayload {
  username: string;
  password: string;
  confirmPassword: string;
  setupKey: string;
}

export interface LoginPayload {
  username: string;
  password: string;
}

export interface ChangePasswordPayload {
  oldPassword: string;
  newPassword: string;
  confirmPassword: string;
}

export const authApi = {
  status(): Promise<AuthStatus> {
    return requestJson<AuthStatus>('/api/auth/status', { skipAuth: true });
  },

  setup(payload: SetupPayload): Promise<Account> {
    return requestJson<Account>('/api/auth/setup', {
      method: 'POST',
      body: JSON.stringify(payload),
      skipAuth: true,
    });
  },

  login(payload: LoginPayload): Promise<Account> {
    return requestJson<Account>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
      skipAuth: true,
    });
  },

  me(): Promise<Account> {
    return requestJson<Account>('/api/auth/me');
  },

  logout(): Promise<{ ok: boolean }> {
    return requestJson<{ ok: boolean }>('/api/auth/logout', { method: 'POST' });
  },

  changePassword(payload: ChangePasswordPayload): Promise<{ ok: boolean }> {
    return requestJson<{ ok: boolean }>('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },
};
