/**
 * 登录态令牌存储（架构 §8.2：api-client 单例 + 登录态持久化）。
 * 纯逻辑 + 注入式存储接口，小程序的 Taro.setStorageSync 适配在 api.ts 中完成。
 */

export const AUTH_TOKEN_STORAGE_KEY = 'df_auth_token';

export interface TokenStorage {
  get(key: string): string | undefined | null;
  set(key: string, value: string): void;
  remove(key: string): void;
}

export interface TokenStore {
  getToken(): string | undefined;
  setToken(token: string): void;
  clearToken(): void;
  isAuthenticated(): boolean;
}

export function createTokenStore(storage: TokenStorage, key: string = AUTH_TOKEN_STORAGE_KEY): TokenStore {
  const read = (): string | undefined => {
    const raw = storage.get(key);
    if (typeof raw !== 'string') return undefined;
    const trimmed = raw.trim();
    return trimmed.length > 0 ? trimmed : undefined;
  };

  return {
    getToken: read,
    setToken(token: string): void {
      const trimmed = token.trim();
      if (trimmed.length === 0) {
        storage.remove(key);
        return;
      }
      storage.set(key, trimmed);
    },
    clearToken(): void {
      storage.remove(key);
    },
    isAuthenticated(): boolean {
      return read() !== undefined;
    },
  };
}
