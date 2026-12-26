import { authApi, clearCsrfToken, setCsrfToken } from '../api';
import type { Account } from '../api/types';
import type { LoginResult, LoginPayload, SetupPayload } from '../api/auth.api';

export type { Account } from '../api/types';
export type { LoginResult, MfaStage, LoginChallenge } from '../api/auth.api';

const LEGACY_KEYS = ['os.account', 'os.session', 'os.connection.config'];

export function purgeLegacyAuthStorage(): void {
  for (const key of LEGACY_KEYS) {
    try {
      localStorage.removeItem(key);
      sessionStorage.removeItem(key);
    } catch {
      // ignore
    }
  }
}

export async function setupAccount(payload: SetupPayload): Promise<Account> {
  const account = await authApi.setup(payload);
  if (account.csrfToken) setCsrfToken(account.csrfToken);
  return account;
}

export async function login(payload: LoginPayload): Promise<LoginResult> {
  const result = await authApi.login(payload);
  if ('csrfToken' in result && result.csrfToken) setCsrfToken(result.csrfToken);
  return result;
}

export async function enrollMfa(ticket: string, code: string): Promise<Account> {
  const account = await authApi.mfaEnroll(ticket, code);
  if (account.csrfToken) setCsrfToken(account.csrfToken);
  return account;
}

export async function verifyMfa(ticket: string, code: string): Promise<Account> {
  const account = await authApi.mfaVerify(ticket, code);
  if (account.csrfToken) setCsrfToken(account.csrfToken);
  return account;
}

export async function fetchCurrentAccount(): Promise<Account> {
  const account = await authApi.me();
  if (account.csrfToken) setCsrfToken(account.csrfToken);
  return account;
}

export async function logout(): Promise<void> {
  try {
    await authApi.logout();
  } finally {
    clearCsrfToken();
    purgeLegacyAuthStorage();
  }
}
