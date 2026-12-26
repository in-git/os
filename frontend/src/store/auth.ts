import { authApi, clearCsrfToken, setCsrfToken } from '../api';
import type { Account } from '../api/types';
import type { LoginPayload, SetupPayload } from '../api/auth.api';

export type { Account } from '../api/types';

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

export async function login(payload: LoginPayload): Promise<Account> {
  const account = await authApi.login(payload);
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
