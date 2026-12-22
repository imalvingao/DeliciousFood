// 组件测试的 jsdom 环境补齐（仅浏览器环境生效，node 测试不受影响）。
import { configure } from '@testing-library/dom';

if (typeof window !== 'undefined') {
  // Ant Design 表单校验为异步状态更新，CI 慢速 runner 下默认 1s 等待可能抖动；统一放宽异步查询等待上限。
  configure({ asyncUtilTimeout: 5000 });
  // Node 22 的实验性 localStorage 在部分环境不可用；组件测试使用内存实现保证隔离可重复。
  let storageUsable = false;
  try {
    storageUsable = Boolean(window.localStorage && typeof window.localStorage.getItem === 'function');
  } catch {
    storageUsable = false;
  }
  if (!storageUsable) {
    const data = new Map<string, string>();
    Object.defineProperty(window, 'localStorage', {
      configurable: true,
      value: {
        getItem: (key: string) => data.get(key) ?? null,
        setItem: (key: string, value: string) => {
          data.set(key, String(value));
        },
        removeItem: (key: string) => {
          data.delete(key);
        },
        clear: () => {
          data.clear();
        },
        key: (index: number) => Array.from(data.keys())[index] ?? null,
        get length() {
          return data.size;
        },
      },
    });
  }
  if (!window.matchMedia) {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: () => undefined,
        removeListener: () => undefined,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        dispatchEvent: () => false,
      }),
    });
  }
  if (!('ResizeObserver' in globalThis)) {
    class ResizeObserverStub {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    Object.defineProperty(globalThis, 'ResizeObserver', {
      writable: true,
      value: ResizeObserverStub,
    });
  }
  if (!window.scrollTo) {
    window.scrollTo = () => undefined;
  }
  const originalGetComputedStyle = window.getComputedStyle.bind(window);
  window.getComputedStyle = ((element: Element, pseudoElement?: string | null) =>
    pseudoElement ? originalGetComputedStyle(element) : originalGetComputedStyle(element)) as typeof window.getComputedStyle;
}
