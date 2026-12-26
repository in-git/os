import { requestJson } from './http';
import type { Account, AuthStatus } from './types';

export interface SetupPayload {
  username: string;
  password: string;
  confirmPassword: string;
}

export interface LoginPayload {
  username: string;
  password: string;
  challengeId?: string;
  challengeAnswer?: string;
  turnstileToken?: string;
}

export interface ChangePasswordPayload {
  oldPassword: string;
  newPassword: string;
  confirmPassword: string;
}

export interface LoginChallenge {
  provider: 'puzzle' | 'turnstile';
  challengeId?: string;
  question?: string;
  siteKey?: string;
}

export interface MfaStage {
  stage: 'mfa_verify' | 'mfa_enroll';
  ticket: string;
  secret?: string;
  otpauthUri?: string;
  recoveryCodes?: string[];
}

export type LoginResult = Account | MfaStage;

export interface MfaStatus {
  enabled: boolean;
  recoveryRemaining: number;
}

export interface MfaSetup {
  secret: string;
  otpauthUri: string;
  recoveryCodes: string[];
}

export interface SessionInfo {
  id: string;
  ip: string;
  ua: string;
  createdAt: string;
  lastSeen: string;
  current: boolean;
}

export function isMfaStage(value: LoginResult): value is MfaStage {
  return 'stage' in value && (value.stage === 'mfa_verify' || value.stage === 'mfa_enroll');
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

  challenge(): Promise<LoginChallenge> {
    return requestJson<LoginChallenge>('/api/auth/challenge', { skipAuth: true });
  },

  login(payload: LoginPayload): Promise<LoginResult> {
    return requestJson<LoginResult>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
      skipAuth: true,
    });
  },

  mfaEnroll(ticket: string, code: string): Promise<Account> {
    return requestJson<Account>('/api/auth/mfa/enroll', {
      method: 'POST',
      body: JSON.stringify({ ticket, code }),
      skipAuth: true,
    });
  },

  mfaVerify(ticket: string, code: string): Promise<Account> {
    return requestJson<Account>('/api/auth/mfa/verify', {
      method: 'POST',
      body: JSON.stringify({ ticket, code }),
      skipAuth: true,
    });
  },

  mfaStatus(): Promise<MfaStatus> {
    return requestJson<MfaStatus>('/api/auth/mfa/status');
  },

  mfaSetup(): Promise<MfaSetup> {
    return requestJson<MfaSetup>('/api/auth/mfa/setup', { method: 'POST', body: '{}' });
  },

  mfaActivate(code: string): Promise<{ ok: boolean }> {
    return requestJson<{ ok: boolean }>('/api/auth/mfa/activate', {
      method: 'POST',
      body: JSON.stringify({ code }),
    });
  },

  mfaDisable(password: string, code: string): Promise<{ ok: boolean }> {
    return requestJson<{ ok: boolean }>('/api/auth/mfa/disable', {
      method: 'POST',
      body: JSON.stringify({ password, code }),
    });
  },

  sessions(): Promise<SessionInfo[]> {
    return requestJson<SessionInfo[]>('/api/auth/sessions');
  },

  revokeSession(sessionId: string): Promise<{ ok: boolean }> {
    return requestJson<{ ok: boolean }>('/api/auth/sessions/revoke', {
      method: 'POST',
      body: JSON.stringify({ sessionId }),
    });
  },

  revokeAllSessions(): Promise<{ ok: boolean }> {
    return requestJson<{ ok: boolean }>('/api/auth/sessions/revoke', {
      method: 'POST',
      body: JSON.stringify({ all: true }),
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
