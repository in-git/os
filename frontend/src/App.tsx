import { OsProvider } from './store/osContext';
import { DesktopView } from './views/desktop/DesktopView';

export default function App() {
  return (
    <OsProvider>
      <DesktopView />
    </OsProvider>
  );
}
