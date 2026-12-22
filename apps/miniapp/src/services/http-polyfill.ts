/**
 * 小程序（weapp 等无原生 fetch 的运行环境）HTTP 基础类型 polyfill。
 *
 * openapi-fetch 运行时依赖全局 Headers / Request / Response / FormData，
 * 微信小程序没有这些对象，因此：
 * - 本模块提供纯 JS 实现（不依赖 Taro，可在 node:test 中直接测试）；
 * - 构建配置（config/index.ts）通过 webpack ProvidePlugin 在 weapp 产物中
 *   把 openapi-fetch 等依赖里的自由变量映射到本模块导出；
 * - 实际网络请求由 createTaroFetch 适配到 Taro.request（见 api.ts）。
 */

export type HeaderTuple = [string, string];

export type MiniHeaderInit =
  | MiniHeaders
  | Record<string, string | string[] | undefined>
  | HeaderTuple[]
  | { entries(): Iterable<[string, string]> };

interface HeaderEntry {
  name: string;
  values: string[];
}

/** 大小写不敏感的 Headers 实现（覆盖 openapi-fetch 使用到的 get/set/delete/append/entries）。 */
export class MiniHeaders {
  private readonly store = new Map<string, HeaderEntry>();

  constructor(init?: MiniHeaderInit) {
    if (!init) return;
    if (init instanceof MiniHeaders) {
      for (const [name, value] of init.rawEntries()) this.append(name, value);
      return;
    }
    if (Array.isArray(init)) {
      for (const entry of init) {
        if (Array.isArray(entry) && entry.length >= 2) this.append(String(entry[0]), String(entry[1]));
      }
      return;
    }
    if (typeof (init as { entries?: unknown }).entries === 'function') {
      const iterable = (init as { entries(): Iterable<[string, string]> }).entries();
      for (const entry of iterable) this.append(String(entry[0]), String(entry[1]));
      return;
    }
    for (const [name, value] of Object.entries(init as Record<string, string | string[] | undefined>)) {
      if (value === undefined) continue;
      if (Array.isArray(value)) {
        for (const item of value) this.append(name, String(item));
      } else {
        this.set(name, String(value));
      }
    }
  }

  private static key(name: string): string {
    return name.toLowerCase();
  }

  append(name: string, value: string): void {
    const key = MiniHeaders.key(name);
    const existing = this.store.get(key);
    if (existing) {
      existing.values.push(String(value));
    } else {
      this.store.set(key, { name, values: [String(value)] });
    }
  }

  set(name: string, value: string): void {
    this.store.set(MiniHeaders.key(name), { name, values: [String(value)] });
  }

  get(name: string): string | null {
    const entry = this.store.get(MiniHeaders.key(name));
    return entry ? entry.values.join(', ') : null;
  }

  has(name: string): boolean {
    return this.store.has(MiniHeaders.key(name));
  }

  delete(name: string): void {
    this.store.delete(MiniHeaders.key(name));
  }

  /** 保留多个同名头（append 场景）的原始键值对。 */
  rawEntries(): HeaderTuple[] {
    const result: HeaderTuple[] = [];
    for (const entry of this.store.values()) {
      for (const value of entry.values) result.push([entry.name, value]);
    }
    return result;
  }

  entries(): IterableIterator<HeaderTuple> {
    return this.rawEntries()[Symbol.iterator]();
  }

  [Symbol.iterator](): IterableIterator<HeaderTuple> {
    return this.entries();
  }

  /** 转为普通对象（Taro.request 的 header 字段要求）。 */
  toObject(): Record<string, string> {
    const result: Record<string, string> = {};
    for (const entry of this.store.values()) {
      result[entry.name] = entry.values.join(', ');
    }
    return result;
  }

  clone(): MiniHeaders {
    return new MiniHeaders(this);
  }
}

/** FormData 占位：仅用于满足 openapi-fetch 的 `instanceof FormData` 判定；当前阶段不发起 multipart 上传。 */
export class MiniFormData {
  private readonly items: Array<[string, unknown]> = [];

  append(name: string, value: unknown): void {
    this.items.push([String(name), value]);
  }

  get(name: string): unknown {
    const found = this.items.find(([key]) => key === name);
    return found ? found[1] : null;
  }

  has(name: string): boolean {
    return this.items.some(([key]) => key === name);
  }

  entries(): IterableIterator<[string, unknown]> {
    return this.items[Symbol.iterator]();
  }
}

export interface MiniRequestInit {
  method?: string;
  headers?: MiniHeaderInit;
  body?: unknown;
  [key: string]: unknown;
}

function serializeRequestBody(body: unknown): string | MiniFormData | undefined {
  if (body === undefined || body === null) return undefined;
  if (body instanceof MiniFormData) return body;
  if (typeof body === 'string') return body;
  return JSON.stringify(body);
}

/** Request 的最小实现：openapi-fetch 用它构造请求并由 createTaroFetch 读取。 */
export class MiniRequest {
  readonly url: string;
  readonly method: string;
  readonly headers: MiniHeaders;
  readonly body: string | MiniFormData | undefined;

  [key: string]: unknown;

  constructor(input: string, init: MiniRequestInit = {}) {
    this.url = String(input);
    this.method = (typeof init.method === 'string' && init.method.length > 0 ? init.method : 'GET').toUpperCase();
    this.headers = init.headers instanceof MiniHeaders ? init.headers : new MiniHeaders(init.headers);
    this.body = serializeRequestBody(init.body);
    for (const [key, value] of Object.entries(init)) {
      if (key === 'method' || key === 'headers' || key === 'body') continue;
      if (!(key in this) && value !== undefined) this[key] = value;
    }
  }
}

function normalizeResponseBody(body: unknown): string {
  if (body === undefined || body === null) return '';
  if (typeof body === 'string') return body;
  if (typeof body === 'object') {
    try {
      return JSON.stringify(body);
    } catch {
      return String(body);
    }
  }
  return String(body);
}

export interface MiniResponseInit {
  status?: number;
  statusText?: string;
  headers?: MiniHeaderInit;
  url?: string;
}

/** Response 的最小实现：覆盖 openapi-fetch 使用的 status/ok/headers/text/json/clone。 */
export class MiniResponse {
  readonly status: number;
  readonly statusText: string;
  readonly ok: boolean;
  readonly headers: MiniHeaders;
  readonly url: string;
  private readonly bodyText: string;

  constructor(body?: unknown, init: MiniResponseInit = {}) {
    this.status = init.status ?? 200;
    this.statusText = init.statusText ?? '';
    this.ok = this.status >= 200 && this.status < 300;
    this.headers = init.headers instanceof MiniHeaders ? init.headers : new MiniHeaders(init.headers);
    this.url = init.url ?? '';
    this.bodyText = normalizeResponseBody(body);
  }

  async text(): Promise<string> {
    return this.bodyText;
  }

  async json(): Promise<unknown> {
    return this.bodyText.length > 0 ? JSON.parse(this.bodyText) : undefined;
  }

  clone(): MiniResponse {
    return new MiniResponse(this.bodyText, {
      status: this.status,
      statusText: this.statusText,
      headers: this.headers.clone(),
      url: this.url,
    });
  }
}

/** Taro.request 入参的最小子集（与平台无关，便于单测注入替身）。 */
export interface TaroRequestOptions {
  url: string;
  method: string;
  header: Record<string, string>;
  data?: string;
  dataType: 'text';
  responseType: 'text';
}

export interface TaroRequestResult {
  statusCode: number;
  data: unknown;
  header?: Record<string, string> | null;
}

export type TaroRequestFn = (options: TaroRequestOptions) => Promise<TaroRequestResult>;

export type MiniFetch = (input: MiniRequest | string, init?: MiniRequestInit) => Promise<MiniResponse>;

function normalizeRequestError(error: unknown): Error {
  if (error instanceof Error) return error;
  if (typeof error === 'object' && error !== null) {
    const record = error as { errMsg?: unknown; message?: unknown };
    const message =
      typeof record.errMsg === 'string'
        ? record.errMsg
        : typeof record.message === 'string'
          ? record.message
          : undefined;
    if (message) return new Error(message);
  }
  return new Error('request failed');
}

/**
 * 把 fetch(request) 适配为 Taro.request：
 * - GET/HEAD 不携带 data；
 * - 其余方法把（JSON/表单）字符串 body 原样作为 data 发送；
 * - dataType 固定为 text，由 MiniResponse/JSON.parse 自行处理，
 *   保证非 JSON 错误响应体也能原样交给 api-client 的错误映射。
 */
export function createTaroFetch(requestFn: TaroRequestFn): MiniFetch {
  return async (input, init) => {
    const request = input instanceof MiniRequest ? input : new MiniRequest(String(input), init);
    const options: TaroRequestOptions = {
      url: request.url,
      method: request.method,
      header: request.headers.toObject(),
      dataType: 'text',
      responseType: 'text',
    };
    if (request.method !== 'GET' && request.method !== 'HEAD' && typeof request.body === 'string') {
      options.data = request.body;
    }

    let result: TaroRequestResult;
    try {
      result = await requestFn(options);
    } catch (error) {
      throw normalizeRequestError(error);
    }

    return new MiniResponse(normalizeResponseBody(result.data), {
      status: result.statusCode,
      headers: new MiniHeaders(result.header ?? {}),
      url: request.url,
    });
  };
}
