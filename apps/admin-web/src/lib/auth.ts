// 运营后台登录态令牌存储（架构 §8.2：api-client 单例 + 登录态持久化 + Authorization 统一附加）。
// T03 提供令牌存取骨架；真实登录流程由后续认证任务（T06+）对接 /v1/auth/* 后写入。

export const ADMIN_TOKEN_STORAGE_KEY = 'df_admin_token';

/** 最小键值存储接口（浏览器 localStorage 或测试替身）。 */
export interface TokenStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

export interface AuthStore {
  getToken(): string | undefined;
  setToken(token: string): void;
  clearToken(): void;
  isAuthenticated(): boolean;
}

function normalizeToken(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

/** 惰性读取 globalThis.localStorage，避免在无浏览器环境（测试/SSR）下直接访问报错。 */
function resolveBrowserStorage(): TokenStorage | undefined {
  try {
    const candidate = (globalThis as { localStorage?: TokenStorage }).localStorage;
    if (
      candidate &&
      typeof candidate.getItem === 'function' &&
      typeof candidate.setItem === 'function' &&
      typeof candidate.removeItem === 'function'
    ) {
      return candidate;
    }
  } catch {
    // 无 localStorage（或不可访问）时安全降级为无令牌状态。
  }
  return undefined;
}

/**
 * 创建令牌存取器：未注入 storage 时每次调用惰性读取 localStorage。
 * - 写入前去除首尾空白；空白内容视为清除；
 * - 存储不可用时读取返回 undefined，写入/清除安全忽略。
 */
export function createAuthStore(
  storage?: TokenStorage,
  key: string = ADMIN_TOKEN_STORAGE_KEY,
): AuthStore {
  const resolveStorage = () => storage ?? resolveBrowserStorage();

  const getToken = (): string | undefined => {
    try {
      return normalizeToken(resolveStorage()?.getItem(key));
    } catch {
      return undefined;
    }
  };

  const clearToken = (): void => {
    try {
      resolveStorage()?.removeItem(key);
    } catch {
      // 忽略存储异常，保持界面可用。
    }
  };

  const setToken = (token: string): void => {
    const normalized = normalizeToken(token);
    if (!normalized) {
      clearToken();
      return;
    }
    try {
      resolveStorage()?.setItem(key, normalized);
    } catch {
      // 忽略存储异常；下次请求会因无令牌被服务端拒绝，由界面提示重新登录。
    }
  };

  return {
    getToken,
    setToken,
    clearToken,
    isAuthenticated: () => getToken() !== undefined,
  };
}

/** 运营后台全局令牌存取器（单例）。 */
export const authStore: AuthStore = createAuthStore();

export function getAdminToken(): string | undefined {
  return authStore.getToken();
}

export function setAdminToken(token: string): void {
  authStore.setToken(token);
}

export function clearAdminToken(): void {
  authStore.clearToken();
}

export function isAdminAuthenticated(): boolean {
  return authStore.isAuthenticated();
}
