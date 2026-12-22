import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
  ADMIN_TOKEN_STORAGE_KEY,
  clearAdminToken,
  createAuthStore,
  getAdminToken,
  isAdminAuthenticated,
  setAdminToken,
  type TokenStorage,
} from './auth';

function createFakeStorage(initial: Record<string, string> = {}) {
  const data = new Map<string, string>(Object.entries(initial));
  const storage: TokenStorage = {
    getItem: (key) => data.get(key) ?? null,
    setItem: (key, value) => {
      data.set(key, value);
    },
    removeItem: (key) => {
      data.delete(key);
    },
  };
  return { storage, data };
}

describe('auth 登录态令牌存储', () => {
  const originalLocalStorageDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');

  beforeEach(() => {
    // 测试默认不依赖真实浏览器 localStorage。
    delete (globalThis as { localStorage?: unknown }).localStorage;
  });

  afterEach(() => {
    if (originalLocalStorageDescriptor) {
      Object.defineProperty(globalThis, 'localStorage', originalLocalStorageDescriptor);
    } else {
      delete (globalThis as { localStorage?: unknown }).localStorage;
    }
  });

  it('默认键名与占位约定一致', () => {
    expect(ADMIN_TOKEN_STORAGE_KEY).toBe('df_admin_token');
  });

  it('未设置令牌时读取为 undefined 且未登录', () => {
    const { storage } = createFakeStorage();
    const store = createAuthStore(storage);
    expect(store.getToken()).toBeUndefined();
    expect(store.isAuthenticated()).toBe(false);
  });

  it('写入令牌时去除首尾空白，读取与登录态正确', () => {
    const { storage, data } = createFakeStorage();
    const store = createAuthStore(storage);
    store.setToken('  token-123  ');
    expect(data.get(ADMIN_TOKEN_STORAGE_KEY)).toBe('token-123');
    expect(store.getToken()).toBe('token-123');
    expect(store.isAuthenticated()).toBe(true);
  });

  it('写入空白令牌等同于清除', () => {
    const { storage, data } = createFakeStorage({ [ADMIN_TOKEN_STORAGE_KEY]: 'old-token' });
    const store = createAuthStore(storage);
    store.setToken('   ');
    expect(data.has(ADMIN_TOKEN_STORAGE_KEY)).toBe(false);
    expect(store.getToken()).toBeUndefined();
    expect(store.isAuthenticated()).toBe(false);
  });

  it('覆盖写入与显式清除令牌', () => {
    const { storage } = createFakeStorage();
    const store = createAuthStore(storage);
    store.setToken('token-a');
    store.setToken('token-b');
    expect(store.getToken()).toBe('token-b');
    store.clearToken();
    expect(store.getToken()).toBeUndefined();
    expect(store.isAuthenticated()).toBe(false);
  });

  it('支持自定义存储键名', () => {
    const { storage, data } = createFakeStorage();
    const store = createAuthStore(storage, 'custom_admin_key');
    store.setToken('token-custom');
    expect(data.get('custom_admin_key')).toBe('token-custom');
    expect(store.getToken()).toBe('token-custom');
  });

  it('未注入 storage 时惰性读取 globalThis.localStorage', () => {
    const store = createAuthStore();
    const { storage, data } = createFakeStorage();
    Object.defineProperty(globalThis, 'localStorage', {
      value: storage,
      configurable: true,
      writable: true,
    });
    expect(store.getToken()).toBeUndefined();
    store.setToken('browser-token');
    expect(data.get(ADMIN_TOKEN_STORAGE_KEY)).toBe('browser-token');
    expect(store.isAuthenticated()).toBe(true);
    store.clearToken();
    expect(store.getToken()).toBeUndefined();
  });

  it('无 localStorage 环境安全降级，不抛出异常', () => {
    const store = createAuthStore();
    expect(() => store.setToken('token')).not.toThrow();
    expect(store.getToken()).toBeUndefined();
    expect(store.isAuthenticated()).toBe(false);
    expect(() => store.clearToken()).not.toThrow();
  });

  it('存储读写抛异常时安全降级', () => {
    const brokenStorage: TokenStorage = {
      getItem: () => {
        throw new Error('storage unavailable');
      },
      setItem: () => {
        throw new Error('quota exceeded');
      },
      removeItem: () => {
        throw new Error('storage unavailable');
      },
    };
    const store = createAuthStore(brokenStorage);
    expect(store.getToken()).toBeUndefined();
    expect(() => store.setToken('token')).not.toThrow();
    expect(() => store.clearToken()).not.toThrow();
  });

  it('存储中非字符串或空白值视为无令牌', () => {
    const { storage } = createFakeStorage({ [ADMIN_TOKEN_STORAGE_KEY]: '   ' });
    const store = createAuthStore(storage);
    expect(store.getToken()).toBeUndefined();
    const weirdStorage = {
      getItem: () => 123 as unknown as string,
      setItem: () => undefined,
      removeItem: () => undefined,
    } satisfies TokenStorage;
    expect(createAuthStore(weirdStorage).getToken()).toBeUndefined();
  });

  it('单例函数读写 globalThis.localStorage 中的令牌', () => {
    const { storage, data } = createFakeStorage();
    Object.defineProperty(globalThis, 'localStorage', {
      value: storage,
      configurable: true,
      writable: true,
    });
    expect(getAdminToken()).toBeUndefined();
    expect(isAdminAuthenticated()).toBe(false);
    setAdminToken(' singleton-token ');
    expect(data.get(ADMIN_TOKEN_STORAGE_KEY)).toBe('singleton-token');
    expect(getAdminToken()).toBe('singleton-token');
    expect(isAdminAuthenticated()).toBe(true);
    clearAdminToken();
    expect(getAdminToken()).toBeUndefined();
    expect(isAdminAuthenticated()).toBe(false);
  });
});
