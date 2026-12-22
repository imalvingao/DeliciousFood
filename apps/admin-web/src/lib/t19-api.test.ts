import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ADMIN_TOKEN_STORAGE_KEY } from './auth';

const NativeRequest = globalThis.Request;
class RelativeUrlRequest extends NativeRequest {
  constructor(input: RequestInfo | URL, init?: RequestInit) {
    if (typeof input === 'string' && input.startsWith('/')) {
      super(new URL(input, 'http://localhost').toString(), init);
    } else {
      super(input, init);
    }
  }
}

interface Captured {
  url: string;
  method: string;
  headers: Headers;
  body: unknown;
}

let captured: Captured[] = [];
let fetchMock: ReturnType<typeof vi.fn>;
let nextResponse: Response;

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

async function loadApi() {
  vi.resetModules();
  const apiModule = await import('./api');
  return { apiModule };
}

describe('T19 管理端 API 封装（渠道矩阵 / 渠道账号 / 内容池与授权 / 分发任务全流程）', () => {
  const originalLocalStorageDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const storageData = new Map<string, string>();

  beforeEach(() => {
    captured = [];
    storageData.clear();
    storageData.set(ADMIN_TOKEN_STORAGE_KEY, 'platform-token');
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: (key: string) => storageData.get(key) ?? null,
        setItem: (key: string, value: string) => {
          storageData.set(key, value);
        },
        removeItem: (key: string) => {
          storageData.delete(key);
        },
      },
      configurable: true,
      writable: true,
    });
    nextResponse = jsonResponse({});
    fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request = input instanceof NativeRequest ? input : new NativeRequest(input, init);
      const text = request.body ? await request.clone().text() : '';
      captured.push({
        url: request.url,
        method: request.method,
        headers: new Headers(request.headers),
        body: text ? JSON.parse(text) : undefined,
      });
      return nextResponse.clone();
    });
    vi.stubGlobal('fetch', fetchMock);
    vi.stubGlobal('Request', RelativeUrlRequest);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    if (originalLocalStorageDescriptor) {
      Object.defineProperty(globalThis, 'localStorage', originalLocalStorageDescriptor);
    } else {
      delete (globalThis as { localStorage?: unknown }).localStorage;
    }
  });

  it('渠道能力矩阵与渠道账号：路径 / 方法 / 查询参数 / 请求体正确且仅发送令牌引用字段', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listChannels();
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.url).toBe('http://localhost/api/v1/channels');
    expect(captured[0]?.headers.get('Authorization')).toBe('Bearer platform-token');

    await apiModule.listChannelAccounts({
      page: 2,
      pageSize: 20,
      ownerType: 'merchant',
      ownerId: 'm-1',
    });
    expect(captured[1]?.method).toBe('GET');
    expect(captured[1]?.url).toBe(
      'http://localhost/api/v1/channel-accounts?page=2&page_size=20&owner_type=merchant&owner_id=m-1',
    );

    await apiModule.listChannelAccounts();
    expect(captured[2]?.url).toBe('http://localhost/api/v1/channel-accounts');

    await apiModule.createChannelAccount({
      channel_code: 'wechat',
      owner_type: 'merchant',
      owner_id: 'm-1',
      display_name: '夜宵共创微信账号',
      external_account_id: 'wx-open-id',
      access_token_ref: 'vault://channel/wechat/m-1/access',
      refresh_token_ref: 'vault://channel/wechat/m-1/refresh',
      expires_at: '2026-12-31T00:00:00Z',
    });
    expect(captured[3]?.method).toBe('POST');
    expect(captured[3]?.url).toBe('http://localhost/api/v1/channel-accounts');
    expect(captured[3]?.body).toEqual({
      channel_code: 'wechat',
      owner_type: 'merchant',
      owner_id: 'm-1',
      display_name: '夜宵共创微信账号',
      external_account_id: 'wx-open-id',
      access_token_ref: 'vault://channel/wechat/m-1/access',
      refresh_token_ref: 'vault://channel/wechat/m-1/refresh',
      expires_at: '2026-12-31T00:00:00Z',
    });
    expect(Object.keys(captured[3]?.body as Record<string, unknown>)).not.toContain('access_token');
    expect(Object.keys(captured[3]?.body as Record<string, unknown>)).not.toContain('secret');

    await apiModule.updateChannelAccount('acc-1', {
      display_name: '新名称',
      access_token_ref: 'vault://channel/wechat/m-1/access-v2',
    });
    expect(captured[4]?.method).toBe('PATCH');
    expect(captured[4]?.url).toBe('http://localhost/api/v1/channel-accounts/acc-1');
    expect(captured[4]?.body).toEqual({
      display_name: '新名称',
      access_token_ref: 'vault://channel/wechat/m-1/access-v2',
    });

    await apiModule.revokeChannelAccount('acc-1');
    expect(captured[5]?.method).toBe('POST');
    expect(captured[5]?.url).toBe('http://localhost/api/v1/channel-accounts/acc-1/revoke');
  });

  it('内容池与内容授权：列表 / 新增授权 / 撤回授权 / 城市过滤参数正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listContentLicenses({ page: 1, pageSize: 10 });
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/content-licenses?page=1&page_size=10',
    );

    await apiModule.listContentLicenses();
    expect(captured[1]?.url).toBe('http://localhost/api/v1/content-licenses');

    await apiModule.createContentLicense('content-1', {
      licensee_type: 'city_operator',
      licensee_id: 'city-1',
      scope: 'city_pool',
      expires_at: '2026-12-31T00:00:00Z',
    });
    expect(captured[2]?.method).toBe('POST');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/content/content-1/license');
    expect(captured[2]?.body).toEqual({
      licensee_type: 'city_operator',
      licensee_id: 'city-1',
      scope: 'city_pool',
      expires_at: '2026-12-31T00:00:00Z',
    });

    await apiModule.revokeContentLicense('lic-1');
    expect(captured[3]?.method).toBe('POST');
    expect(captured[3]?.url).toBe('http://localhost/api/v1/content-licenses/lic-1/revoke');

    await apiModule.listContentPool({ page: 1, pageSize: 20, cityId: 'city-1' });
    expect(captured[4]?.method).toBe('GET');
    expect(captured[4]?.url).toBe(
      'http://localhost/api/v1/content-pool?page=1&page_size=20&city_id=city-1',
    );

    await apiModule.listContentPool();
    expect(captured[5]?.url).toBe('http://localhost/api/v1/content-pool');
  });

  it('分发任务全流程：创建 / 列表 / 详情 / 编辑 / 提交 / 撤回 / 人工发布回填 / 归因请求正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listDistributionTasks({
      page: 2,
      pageSize: 10,
      status: 'ready',
      accountId: 'acc-1',
    });
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/distribution-tasks?page=2&page_size=10&status=ready&account_id=acc-1',
    );

    await apiModule.listDistributionTasks();
    expect(captured[1]?.url).toBe('http://localhost/api/v1/distribution-tasks');

    await apiModule.createDistributionTask({
      content_id: 'content-1',
      channel_account_id: 'acc-1',
      license_id: 'lic-1',
      title: '周末活动',
      body: '本周六晚市活动',
      media_urls: ['https://cdn.example.com/a.jpg'],
      scheduled_at: '2026-12-26T12:00:00Z',
    });
    expect(captured[2]?.method).toBe('POST');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/distribution-tasks');
    expect(captured[2]?.body).toEqual({
      content_id: 'content-1',
      channel_account_id: 'acc-1',
      license_id: 'lic-1',
      title: '周末活动',
      body: '本周六晚市活动',
      media_urls: ['https://cdn.example.com/a.jpg'],
      scheduled_at: '2026-12-26T12:00:00Z',
    });

    await apiModule.getDistributionTask('dt-1');
    expect(captured[3]?.method).toBe('GET');
    expect(captured[3]?.url).toBe('http://localhost/api/v1/distribution-tasks/dt-1');

    await apiModule.updateDistributionTask('dt-1', {
      title: '新标题',
      body: '新正文',
      media_urls: ['https://cdn.example.com/b.jpg'],
      scheduled_at: '2026-12-27T12:00:00Z',
    });
    expect(captured[4]?.method).toBe('PATCH');
    expect(captured[4]?.url).toBe('http://localhost/api/v1/distribution-tasks/dt-1');
    expect(captured[4]?.body).toEqual({
      title: '新标题',
      body: '新正文',
      media_urls: ['https://cdn.example.com/b.jpg'],
      scheduled_at: '2026-12-27T12:00:00Z',
    });

    await apiModule.submitDistributionTask('dt-1');
    expect(captured[5]?.method).toBe('POST');
    expect(captured[5]?.url).toBe('http://localhost/api/v1/distribution-tasks/dt-1/submit');

    await apiModule.withdrawDistributionTask('dt-1');
    expect(captured[6]?.method).toBe('POST');
    expect(captured[6]?.url).toBe('http://localhost/api/v1/distribution-tasks/dt-1/withdraw');

    await apiModule.manualPublishDistributionTask('dt-1', {
      publish_ref: 'note-20261222-001',
      publish_url: 'https://example.com/posts/1',
      published_at: '2026-12-22T10:00:00Z',
      result: { operator: 'ops' },
    });
    expect(captured[7]?.method).toBe('POST');
    expect(captured[7]?.url).toBe(
      'http://localhost/api/v1/distribution-tasks/dt-1/manual-publish',
    );
    expect(captured[7]?.body).toEqual({
      publish_ref: 'note-20261222-001',
      publish_url: 'https://example.com/posts/1',
      published_at: '2026-12-22T10:00:00Z',
      result: { operator: 'ops' },
    });

    await apiModule.getDistributionTaskAttribution('dt-1');
    expect(captured[8]?.method).toBe('GET');
    expect(captured[8]?.url).toBe(
      'http://localhost/api/v1/distribution-tasks/dt-1/attribution',
    );
  });
});
