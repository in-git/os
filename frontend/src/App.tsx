import { useState } from 'react';
import { isAuthenticated, loadAccount, type Account } from './store/auth';
import { OsProvider } from './store/osContext';
import { AuthView } from './views/auth/AuthView';
import { DesktopView } from './views/desktop/DesktopView';

export default function App() {
  const [account, setAccount] = useState<Account | null>(() =>
    isAuthenticated() ? loadAccount() : null
  );

  if (!account) {
    return <AuthView onAuthenticated={setAccount} />;
  }

  return (
    <OsProvider account={account}>
      <DesktopView />
    </OsProvider>
  );
}
