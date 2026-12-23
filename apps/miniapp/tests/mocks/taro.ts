import { vi } from 'vitest';

/**
 * @tarojs/taro 测试替身：内存 Storage、可控 useRouter 参数、可注入 Taro.request 处理函数，
 * 以及可断言的导航方法（redirectTo / reLaunch / navigateTo / navigateBack）。
 */

type RequestResult = {
  statusCode: number;
  data: unknown;
  header?: Record<string, string>;
};

type RequestHandler = (options: Record<string, unknown>) => RequestResult | Promise<RequestResult>;

const storage = new Map<string, unknown>();
let routerParams: Record<string, string | undefined> = {};
let requestHandler: RequestHandler = async () => ({ statusCode: 200, data: { status: 'ok' } });

export const redirectTo = vi.fn(async (_options: { url: string }) => ({}));
export const reLaunch = vi.fn(async (_options: { url: string }) => ({}));
export const navigateTo = vi.fn(async (_options: { url: string }) => ({}));
export const navigateBack = vi.fn(async (_options?: { delta?: number }) => ({}));
export const setClipboardData = vi.fn(async (_options: { data: string }) => ({}));
export const requestPayment = vi.fn(async (_options?: Record<string, unknown>) => ({}));
export const scanCode = vi.fn(async (_options?: Record<string, unknown>) => ({ result: '' }));

export const request = vi.fn((options: Record<string, unknown>) =>
  Promise.resolve(requestHandler(options)),
);

const defaultChooseImage = async () => ({
  tempFilePaths: ['data:image/png;base64,iVBORw0KGgo='],
  tempFiles: [{ path: 'data:image/png;base64,iVBORw0KGgo=', size: 8 }],
});

const defaultChooseVideo = async () => ({
  tempFilePath: 'data:video/mp4;base64,AAAA',
  duration: 1,
  size: 3,
  width: 0,
  height: 0,
});

export const chooseImage = vi.fn(defaultChooseImage);
export const chooseVideo = vi.fn(defaultChooseVideo);

export const getStorageSync = vi.fn((key: string) => {
  const value = storage.get(key);
  return value === undefined ? '' : value;
});

export const setStorageSync = vi.fn((key: string, value: unknown) => {
  storage.set(key, value);
});

export const removeStorageSync = vi.fn((key: string) => {
  storage.delete(key);
});

export const useRouter = vi.fn(() => ({
  path: '/',
  params: routerParams,
}));

export const useLoad = vi.fn();
export const useDidShow = vi.fn();
export const useDidHide = vi.fn();

export function setRouterParams(params: Record<string, string | undefined>): void {
  routerParams = { ...params };
}

export function setRequestBodyHandler(handler: RequestHandler): void {
  requestHandler = handler;
}

export function resetTaroMock(): void {
  storage.clear();
  routerParams = {};
  requestHandler = async () => ({ statusCode: 200, data: { status: 'ok' } });
  redirectTo.mockClear();
  reLaunch.mockClear();
  navigateTo.mockClear();
  navigateBack.mockClear();
  setClipboardData.mockReset().mockImplementation(async () => ({}));
  requestPayment.mockClear();
  scanCode.mockReset().mockImplementation(async () => ({ result: '' }));
  request.mockClear();
  chooseImage.mockReset().mockImplementation(defaultChooseImage);
  chooseVideo.mockReset().mockImplementation(defaultChooseVideo);
  getStorageSync.mockClear();
  setStorageSync.mockClear();
  removeStorageSync.mockClear();
  useRouter.mockClear();
}

export function readStorage(key: string): unknown {
  return storage.get(key);
}

const Taro = {
  getStorageSync,
  setStorageSync,
  removeStorageSync,
  request,
  chooseImage,
  chooseVideo,
  redirectTo,
  reLaunch,
  navigateTo,
  navigateBack,
  setClipboardData,
  requestPayment,
  scanCode,
  useRouter,
  useLoad,
  useDidShow,
  useDidHide,
};

export default Taro;
