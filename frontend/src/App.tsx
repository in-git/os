import { useCallback, useEffect, useState } from 'react';
import { authApi, setUnauthorizedHandler } from './api';
import {
  fetchCurrentAccount,
  purgeLegacyAuthStorage,
  type Account,
} from './store/auth';
import { OsProvider } from './store/osContext';
import { AuthView } from './views/auth/AuthView';
import { DesktopView } from './views/desktop/DesktopView';

export default function App() {
  const [account, setAccount] = useState<Account | null>(null);
  const [initialized, setInitialized] = useState<boolean | null>(null);
  const [serverError, setServerError] = useState('');
  const [checking, setChecking] = useState(true);

  const loadStatus = useCallback(async () => {
    setChecking(true);
    setServerError('');
    try {
      const status = await authApi.status();
      setInitialized(status.initialized);
      if (status.initialized) {
        try {
          setAccount(await fetchCurrentAccount());
        } catch {
          setAccount(null);
        }
      } else {
        setAccount(null);
      }
    } catch (err) {
      setServerError(err instanceof Error ? err.message : '无法连接服务器');
    } finally {
      setChecking(false);
    }
  }, []);

  useEffect(() => {
    purgeLegacyAuthStorage();
    setUnauthorizedHandler(() => setAccount(null));
    void loadStatus();
    return () => setUnauthorizedHandler(null);
  }, [loadStatus]);

  const handleAuthenticated = useCallback((next: Account) => {
    setServerError('');
    setInitialized(true);
    setAccount(next);
  }, []);

  const handleLogout = useCallback(() => {
    setAccount(null);
  }, []);

  if (checking) {
    return (
      <div className="w-full h-full flex items-center justify-center bg-slate-100 dark:bg-slate-950">
        <span className="text-xs text-slate-500 dark:text-slate-400">加载中</span>
      </div>
    );
  }

  if (!account) {
    return (
      <AuthView
        initialized={initialized}
        serverError={serverError}
        onRetry={() => void loadStatus()}
        onAuthenticated={handleAuthenticated}
      />
    );
  }

  return (
    <OsProvider account={account} onUnauthenticated={handleLogout}>
      <DesktopView />
    </OsProvider>
  );
}
