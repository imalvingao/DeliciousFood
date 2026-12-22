// 登录态上下文：令牌持久化 + /v1/auth/me 身份恢复 + 角色/权限信息。
// 会话保持：刷新页面后由 localStorage 中的令牌重新拉取 /v1/auth/me；401 时清除令牌回到登录页。

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';
import { ApiError } from 'api-client';
import { clearAdminToken, isAdminAuthenticated, setAdminToken } from './auth';
import { fetchAuthMe, loginWithPassword, logoutSession, type AuthMe } from './api';

export type AuthStatus = 'checking' | 'authenticated' | 'unauthenticated' | 'error';

export interface AuthContextValue {
  status: AuthStatus;
  me?: AuthMe;
  roles: string[];
  error?: unknown;
  login: (username: string, password: string) => Promise<AuthMe>;
  logout: () => Promise<void>;
  reload: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

function isSessionExpired(error: unknown): boolean {
  return error instanceof ApiError && (error.code === 'UNAUTHENTICATED' || error.code === 'FORBIDDEN');
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>(() =>
    isAdminAuthenticated() ? 'checking' : 'unauthenticated',
  );
  const [me, setMe] = useState<AuthMe | undefined>(undefined);
  const [error, setError] = useState<unknown>(undefined);

  const reload = useCallback(async () => {
    if (!isAdminAuthenticated()) {
      setMe(undefined);
      setError(undefined);
      setStatus('unauthenticated');
      return;
    }
    setStatus('checking');
    setError(undefined);
    try {
      const data = await fetchAuthMe();
      setMe(data);
      setStatus('authenticated');
    } catch (err) {
      if (isSessionExpired(err)) {
        clearAdminToken();
        setMe(undefined);
        setStatus('unauthenticated');
      } else {
        setError(err);
        setStatus('error');
      }
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const login = useCallback(async (username: string, password: string): Promise<AuthMe> => {
    const result = await loginWithPassword({ username, password });
    setAdminToken(result.access_token);
    try {
      const data = await fetchAuthMe();
      setMe(data);
      setError(undefined);
      setStatus('authenticated');
      return data;
    } catch (err) {
      clearAdminToken();
      setMe(undefined);
      setError(undefined);
      setStatus('unauthenticated');
      throw err;
    }
  }, []);

  const logout = useCallback(async () => {
    try {
      await logoutSession();
    } catch {
      // 退出登录即使服务端会话已失效也应清除本地令牌。
    } finally {
      clearAdminToken();
      setMe(undefined);
      setError(undefined);
      setStatus('unauthenticated');
    }
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      status,
      me,
      roles: (me?.roles ?? []) as string[],
      error,
      login,
      logout,
      reload,
    }),
    [status, me, error, login, logout, reload],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth 必须在 AuthProvider 内使用');
  }
  return ctx;
}
