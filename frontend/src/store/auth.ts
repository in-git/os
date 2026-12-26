const ACCOUNT_KEY = 'os.account';
const SESSION_KEY = 'os.session';

export interface Account {
  username: string;
  salt: string;
  passwordHash: string;
  createdAt: string;
}

function randomHex(length: number): string {
  const bytes = new Uint8Array(length);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

function fallbackHash(text: string): string {
  let out = '';
  for (let seed = 0; seed < 4; seed++) {
    let h = (2166136261 ^ (seed * 2654435761)) >>> 0;
    for (let i = 0; i < text.length; i++) {
      h ^= text.charCodeAt(i);
      h = Math.imul(h, 16777619) >>> 0;
    }
    out += h.toString(16).padStart(8, '0');
  }
  return out;
}

async function digest(text: string): Promise<string> {
  if (globalThis.crypto?.subtle) {
    const bytes = new TextEncoder().encode(text);
    const hash = await globalThis.crypto.subtle.digest('SHA-256', bytes);
    return Array.from(new Uint8Array(hash), (b) => b.toString(16).padStart(2, '0')).join('');
  }
  return fallbackHash(text);
}

export function loadAccount(): Account | null {
  try {
    const raw = localStorage.getItem(ACCOUNT_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<Account>;
    if (
      typeof parsed.username === 'string' &&
      typeof parsed.salt === 'string' &&
      typeof parsed.passwordHash === 'string'
    ) {
      return {
        username: parsed.username,
        salt: parsed.salt,
        passwordHash: parsed.passwordHash,
        createdAt: typeof parsed.createdAt === 'string' ? parsed.createdAt : '',
      };
    }
  } catch {
    // ignore
  }
  return null;
}

export function isAuthenticated(): boolean {
  const account = loadAccount();
  if (!account) return false;
  try {
    return sessionStorage.getItem(SESSION_KEY) === `${account.salt}:${account.passwordHash}`;
  } catch {
    return false;
  }
}

export async function setupAccount(username: string, password: string): Promise<Account> {
  if (loadAccount()) throw new Error('系统已初始化');
  const salt = randomHex(16);
  const passwordHash = await digest(`${salt}:${password}`);
  const account: Account = {
    username,
    salt,
    passwordHash,
    createdAt: new Date().toISOString(),
  };
  localStorage.setItem(ACCOUNT_KEY, JSON.stringify(account));
  sessionStorage.setItem(SESSION_KEY, `${salt}:${passwordHash}`);
  return account;
}

export async function login(username: string, password: string): Promise<Account> {
  const account = loadAccount();
  if (!account) throw new Error('系统尚未初始化');
  const hash = await digest(`${account.salt}:${password}`);
  if (username !== account.username || hash !== account.passwordHash) {
    throw new Error('账号或密码错误');
  }
  sessionStorage.setItem(SESSION_KEY, `${account.salt}:${account.passwordHash}`);
  return account;
}

export function logout(): void {
  try {
    sessionStorage.removeItem(SESSION_KEY);
  } catch {
    // ignore
  }
}
