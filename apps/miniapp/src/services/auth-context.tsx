/**
 * 小程序登录态上下文（T06 /v1/auth/* 接口驱动）。
 *
 * - 令牌持久化在 Taro Storage（df_auth_token），启动时以 GET /v1/auth/me 恢复登录态；
 * - signIn：POST /v1/auth/login → 保存 access_token → GET /v1/auth/me（400/401/429 等错误原样抛给调用方展示）；
 * - signOut：POST /v1/auth/logout（失败忽略，保证本地一定退出）→ 清理令牌与状态；
 * - 会话失效（/v1/auth/me 返回 401 UNAUTHENTICATED）时自动清理本地令牌回到未登录态。
 */

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { clearToken, getToken, setToken } from './api';
import {
  fetchAuthMe,
  loginWithRequest,
  logoutSession,
  type AuthMe,
  type LoginRequest,
  type LoginResponse,
  type MerchantContext,
  type UserSummary,
} from './auth';
import { describeApiError, isSessionExpiredError, type ApiErrorDisplay } from './errors';
import { resolveMerchantAccess, type MerchantAccess } from '../config/roles';

export type AuthStatus = 'checking' | 'authenticated' | 'unauthenticated' | 'error';

export interface AuthContextValue {
  status: AuthStatus;
  me: AuthMe | null;
  user: UserSummary | null;
  roles: string[];
  merchantContext: MerchantContext | null;
  /** 商户工作台生效权限点 */
  permissions: string[];
  merchantAccess: MerchantAccess;
  hasMerchantAccess: boolean;
  /** 启动恢复登录态失败（非会话失效，例如网络异常）时的错误展示 */
  error: ApiErrorDisplay | null;
  reload: () => Promise<void>;
  signIn: (request: LoginRequest) => Promise<LoginResponse>;
  signOut: () => Promise<void>;
  /** 仅清理本地会话（例如其他接口返回 401 时） */
  clearSession: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>(() =>
    getToken() ? 'checking' : 'unauthenticated',
  );
  const [me, setMe] = useState<AuthMe | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const requestSeq = useRef(0);

  const resetToUnauthenticated = useCallback(() => {
    setMe(null);
    setError(null);
    setStatus('unauthenticated');
  }, []);

  const reload = useCallback(async () => {
    const seq = ++requestSeq.current;
    if (!getToken()) {
      resetToUnauthenticated();
      return;
    }
    setStatus('checking');
    setError(null);
    try {
      const data = await fetchAuthMe();
      if (seq !== requestSeq.current) {
        return;
      }
      setMe(data);
      setError(null);
      setStatus('authenticated');
    } catch (caught) {
      if (seq !== requestSeq.current) {
        return;
      }
      if (isSessionExpiredError(caught)) {
        clearToken();
        resetToUnauthenticated();
        return;
      }
      setMe(null);
      setError(describeApiError(caught));
      setStatus('error');
    }
  }, [resetToUnauthenticated]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const signIn = useCallback(async (request: LoginRequest): Promise<LoginResponse> => {
    const result = await loginWithRequest(request);
    setToken(result.access_token);
    const seq = ++requestSeq.current;
    try {
      const data = await fetchAuthMe();
      if (seq === requestSeq.current) {
        setMe(data);
        setError(null);
        setStatus('authenticated');
      }
    } catch (caught) {
      if (seq === requestSeq.current) {
        clearToken();
        resetToUnauthenticated();
      }
      throw caught;
    }
    return result;
  }, [resetToUnauthenticated]);

  const signOut = useCallback(async () => {
    requestSeq.current += 1;
    if (getToken()) {
      try {
        await logoutSession();
      } catch {
        // 登出接口幂等；网络/会话异常不阻塞本地退出
      }
    }
    clearToken();
    resetToUnauthenticated();
  }, [resetToUnauthenticated]);

  const clearSession = useCallback(() => {
    requestSeq.current += 1;
    clearToken();
    resetToUnauthenticated();
  }, [resetToUnauthenticated]);

  const roles = useMemo<string[]>(() => {
    const list = me?.roles;
    return Array.isArray(list) ? [...list] : [];
  }, [me]);

  const merchantContext = useMemo<MerchantContext | null>(() => me?.merchant_context ?? null, [me]);

  const merchantAccess = useMemo(
    () =>
      resolveMerchantAccess({
        roles,
        merchant_context: merchantContext,
        permissions: me?.permissions,
      }),
    [roles, merchantContext, me],
  );

  const value = useMemo<AuthContextValue>(
    () => ({
      status,
      me,
      user: me?.user ?? null,
      roles,
      merchantContext,
      permissions: merchantAccess.permissions,
      merchantAccess,
      hasMerchantAccess: merchantAccess.hasContext,
      error,
      reload,
      signIn,
      signOut,
      clearSession,
    }),
    [status, me, roles, merchantContext, merchantAccess, error, reload, signIn, signOut, clearSession],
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
