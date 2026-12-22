import type { PropsWithChildren } from 'react';
import { AuthProvider } from './services/auth-context';
import './app.css';

function App({ children }: PropsWithChildren) {
  return <AuthProvider>{children}</AuthProvider>;
}

export default App;
