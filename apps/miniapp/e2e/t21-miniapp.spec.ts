import { expect, request as playwrightRequest, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';

/**
 * T21 miniapp H5 真实浏览器冒烟（Chromium + dist/h5 + 真实 Go API + worker + 隔离 MySQL + TEST_ 数据）：
 * - 商户登录 → 工作台入口 → 素材助手 4 个任务（群文案/海报文案/短视频脚本/直播提纲）
 *   → 经营助手 3 个任务（备菜预测/发布时机/试做建议）；
 * - 正常（T21_E2E_AI_PROVIDER=mock）与降级（degraded）模式：降级固定提示“AI 模型未配置，以下为模板化结果”；
 * - 结果可编辑/复制/恢复、证据窗口/样本量/不确定性、不自动发布（校验商户内容未被自动创建）；
 * - 功能开关关闭（ai.material/ai.business=false）时工作台入口隐藏、直访页面显示禁用提示。
 */

test.describe.configure({ mode: 'serial' });

const AI_MODE = (process.env.T21_E2E_AI_PROVIDER ?? 'mock').trim().toLowerCase();
const DEGRADED = AI_MODE === 'degraded';
const DEGRADED_NOTICE = 'AI 模型未配置，以下为模板化结果';
const API_BASE =
  process.env.T21_E2E_API_TARGET ??
  `http://127.0.0.1:${process.env.T21_E2E_API_PORT ?? 18087}`;
const MERCHANT_USERNAME = process.env.T21_E2E_MERCHANT_USERNAME ?? 'TEST_merchant_owner';
const MERCHANT_PASSWORD = process.env.T21_E2E_MERCHANT_PASSWORD ?? 'TEST_Merchant#Passw0rd';
const PLATFORM_USERNAME = process.env.T21_E2E_PLATFORM_USERNAME ?? 'TEST_platform_admin';
const PLATFORM_PASSWORD = process.env.T21_E2E_PLATFORM_PASSWORD ?? 'TEST_Platform#Passw0rd';

const MATERIAL_TASKS: Array<{ value: string; label: string; input: string }> = [
  { value: 'material.copywriting', label: '群文案', input: '热情接地气' },
  { value: 'material.poster_copy', label: '海报文案', input: '周末夜宵双人套餐' },
  { value: 'material.short_video_script', label: '短视频脚本', input: '招牌烤串制作过程' },
  { value: 'material.live_outline', label: '直播提纲', input: '周五夜宵档口直播' },
];

const BUSINESS_TASKS: Array<{ value: string; label: string; input: string }> = [
  { value: 'business.prep_forecast', label: '备菜预测', input: '周末客流预计增加' },
  { value: 'business.publish_timing', label: '发布时机', input: '覆盖晚市前预热' },
  { value: 'business.trial_suggestion', label: '试做建议', input: '小份尝鲜组合' },
];

let apiCtx: APIRequestContext;

function auth(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

function uniqueSuffix(): string {
  return `${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`;
}

async function apiLogin(username: string, password: string): Promise<string> {
  const response = await apiCtx.post('/v1/auth/login', {
    data: { provider: 'password', username, password },
  });
  expect(response.ok(), `API 登录失败：${username}`).toBeTruthy();
  const payload = (await response.json()) as { access_token?: string };
  expect(payload.access_token).toBeTruthy();
  return payload.access_token as string;
}

// Taro H5 路由切换后旧页面仍保留在 DOM（display:none），按可见元素定位并取最新页面。
function tidAll(page: Page, testId: string): Locator {
  return page.getByTestId(testId).filter({ visible: true });
}

function tid(page: Page, testId: string): Locator {
  return tidAll(page, testId).last();
}

async function loginMerchantViaUi(page: Page): Promise<void> {
  await page.goto('/pages/merchant/login/index');
  await expect(tid(page, 'login-panel')).toBeVisible();
  await tid(page, 'login-username').fill(MERCHANT_USERNAME);
  await tid(page, 'login-password').fill(MERCHANT_PASSWORD);
  await tid(page, 'login-submit').click();
  await expect(tid(page, 'merchant-workbench')).toBeVisible({ timeout: 20_000 });
}

async function merchantContentsTotal(token: string): Promise<number> {
  const response = await apiCtx.get('/v1/merchant/contents?page=1&page_size=100', { headers: auth(token) });
  expect(response.ok(), '查询商户内容失败').toBeTruthy();
  const payload = (await response.json()) as { total?: number; items?: unknown[] };
  return typeof payload.total === 'number' ? payload.total : (payload.items ?? []).length;
}

async function verifyDegradedBanner(page: Page): Promise<void> {
  if (DEGRADED) {
    const banner = tid(page, 'ai-degraded-banner');
    await expect(banner).toBeVisible();
    await expect(banner).toContainText(DEGRADED_NOTICE);
  } else {
    await expect(tidAll(page, 'ai-degraded-banner')).toHaveCount(0);
  }
}

async function generateTask(
  page: Page,
  task: { value: string; label: string; input: string },
  suffix: string,
  options: { editCopy?: boolean; feedback?: boolean } = {},
): Promise<void> {
  const taskButton = tid(page, `ai-task-${task.value}`);
  await expect(taskButton).toBeVisible();
  await expect(taskButton).toContainText(task.label);
  await taskButton.click();
  await tid(page, 'ai-input').fill(`${task.input} ${suffix}`);
  await tid(page, 'ai-generate').click();

  const result = tid(page, 'ai-result');
  await expect(result).toBeVisible({ timeout: 30_000 });
  await expect(result).toContainText(`生成结果 · ${task.label}`);
  await expect(tid(page, 'ai-result-window')).toContainText('证据窗口：');
  await expect(tid(page, 'ai-result-window')).not.toContainText('未提供证据窗口');
  await expect(tid(page, 'ai-result-sample')).toContainText('样本量：');
  await expect(tid(page, 'ai-result-sample')).not.toContainText('未提供');
  await expect(tid(page, 'ai-result-uncertainty')).toContainText('不确定性说明：');
  await expect(tid(page, 'ai-result-uncertainty')).not.toContainText('未提供不确定性说明');
  await expect(tid(page, 'ai-result-no-auto-publish')).toContainText('不会自动发布');

  if (DEGRADED) {
    await expect(tid(page, 'ai-result-degraded-badge')).toContainText('降级输出');
    await expect(tid(page, 'ai-result-degraded')).toContainText(DEGRADED_NOTICE);
    await expect(tid(page, 'ai-result-degraded-reason')).toContainText('provider_not_configured');
  } else {
    await expect(tidAll(page, 'ai-result-degraded')).toHaveCount(0);
  }

  const editor = tid(page, 'ai-result-editor');
  await expect(editor).toBeVisible();
  const original = await editor.inputValue();
  expect(original.trim().length).toBeGreaterThan(0);

  if (options.editCopy) {
    const edited = `T21 E2E 编辑后的${task.label} ${suffix}`;
    await editor.fill(edited);
    await expect(editor).toHaveValue(edited);
    await tid(page, 'ai-copy').click();
    await expect(tid(page, 'ai-success')).toContainText('已复制');
    const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
    expect(clipboardText).toBe(edited);
    await tid(page, 'ai-reset-text').click();
    await expect(editor).toHaveValue(original);
  }

  if (options.feedback) {
    await tid(page, 'ai-feedback-note').fill(`T21 E2E 反馈-${suffix}`);
    await tid(page, 'ai-feedback-adopt').click();
    await expect(tid(page, 'ai-feedback-result')).toContainText('已采纳');
  }
}

test.beforeAll(async () => {
  apiCtx = await playwrightRequest.newContext({ baseURL: API_BASE });
});

test.afterAll(async () => {
  await apiCtx.dispose();
});

test('素材助手 4 任务与经营助手 3 任务：生成、证据/降级提示、编辑复制与不自动发布', async ({ page }) => {
  // 独立账号查询商户内容总数，用于验证 AI 结果不会自动发布为商户内容
  const merchantToken = await apiLogin(MERCHANT_USERNAME, MERCHANT_PASSWORD);
  const contentsBefore = await merchantContentsTotal(merchantToken);
  const suffix = uniqueSuffix();

  await loginMerchantViaUi(page);

  // 工作台入口可见
  const materialEntry = tid(page, 'workbench-nav-ai-material');
  const businessEntry = tid(page, 'workbench-nav-ai-business');
  await expect(materialEntry).toBeVisible();
  await expect(businessEntry).toBeVisible();
  await materialEntry.click();

  await expect(tid(page, 'merchant-ai-material-page')).toBeVisible({ timeout: 15_000 });
  await verifyDegradedBanner(page);

  for (const task of MATERIAL_TASKS) {
    await expect(tid(page, `ai-task-${task.value}`)).toBeVisible();
  }
  await expect(tid(page, 'ai-task-material.copywriting')).toContainText('群文案');
  await expect(tid(page, 'ai-task-material.poster_copy')).toContainText('海报文案');
  await expect(tid(page, 'ai-task-material.short_video_script')).toContainText('短视频脚本');
  await expect(tid(page, 'ai-task-material.live_outline')).toContainText('直播提纲');

  // 素材助手 4 个任务逐一生成本地可编辑结果；第一个任务验证编辑/复制/恢复与采纳反馈
  for (let index = 0; index < MATERIAL_TASKS.length; index += 1) {
    const task = MATERIAL_TASKS[index];
    await generateTask(page, task, `${suffix}-m${index}`, {
      editCopy: index === 0,
      feedback: index === 0,
    });
  }

  // 返回工作台并从入口进入经营助手
  await tid(page, 'merchant-back-workbench').click();
  await expect(tid(page, 'merchant-workbench')).toBeVisible({ timeout: 15_000 });
  await expect(tid(page, 'workbench-nav-ai-business')).toBeVisible();
  await tid(page, 'workbench-nav-ai-business').click();
  await expect(tid(page, 'merchant-ai-business-page')).toBeVisible({ timeout: 15_000 });
  await verifyDegradedBanner(page);

  for (const task of BUSINESS_TASKS) {
    await expect(tid(page, `ai-task-${task.value}`)).toBeVisible();
  }
  await expect(tid(page, 'ai-task-business.prep_forecast')).toContainText('备菜预测');
  await expect(tid(page, 'ai-task-business.publish_timing')).toContainText('发布时机');
  await expect(tid(page, 'ai-task-business.trial_suggestion')).toContainText('试做建议');

  for (let index = 0; index < BUSINESS_TASKS.length; index += 1) {
    const task = BUSINESS_TASKS[index];
    await generateTask(page, task, `${suffix}-b${index}`);
  }

  // 不自动发布：生成素材/经营建议不会创建商户内容
  const contentsAfter = await merchantContentsTotal(merchantToken);
  expect(contentsAfter).toBe(contentsBefore);
});

test('功能开关关闭：工作台隐藏 AI 入口，直访页面显示禁用', async ({ page }) => {
  const adminToken = await apiLogin(PLATFORM_USERNAME, PLATFORM_PASSWORD);
  const listFlags = async (): Promise<Array<{ feature_key: string; scope_type: string; enabled: boolean }>> => {
    const response = await apiCtx.get('/v1/admin/feature-flags?scope_type=global', {
      headers: auth(adminToken),
    });
    expect(response.ok()).toBeTruthy();
    return (await response.json()) as Array<{ feature_key: string; scope_type: string; enabled: boolean }>;
  };
  const setFlag = async (key: string, enabled: boolean): Promise<void> => {
    const response = await apiCtx.put('/v1/admin/feature-flags', {
      headers: auth(adminToken),
      data: {
        feature_key: key,
        scope_type: 'global',
        enabled,
        reason: 'T21 E2E 验证 AI 助手功能开关关闭隐藏入口',
      },
    });
    expect(response.ok(), `更新开关 ${key} 失败`).toBeTruthy();
  };

  const before = await listFlags();
  const originalMaterial =
    before.find((flag) => flag.feature_key === 'ai.material' && flag.scope_type === 'global')?.enabled ?? true;
  const originalBusiness =
    before.find((flag) => flag.feature_key === 'ai.business' && flag.scope_type === 'global')?.enabled ?? true;

  try {
    await setFlag('ai.material', false);
    await setFlag('ai.business', false);

    await loginMerchantViaUi(page);
    await expect(tid(page, 'workbench-nav-orders')).toBeVisible();
    await expect(tid(page, 'merchant-workbench')).toBeVisible();

    // 等待 /v1/ai/status 返回后断言两个入口均不再展示（其他入口保留）
    const statusResponsePromise = page.waitForResponse(
      (response) => response.url().includes('/v1/ai/status') && response.ok(),
    );
    await page.reload();
    const statusResponse = await statusResponsePromise;
    const statusBody = (await statusResponse.json()) as {
      assistants?: { material?: boolean; business?: boolean };
    };
    expect(statusBody.assistants?.material).toBe(false);
    expect(statusBody.assistants?.business).toBe(false);
    await expect(tid(page, 'merchant-workbench')).toBeVisible();
    await expect(tid(page, 'workbench-nav-orders')).toBeVisible();
    await page.waitForTimeout(500);
    await expect(tidAll(page, 'workbench-nav-ai-material')).toHaveCount(0);
    await expect(tidAll(page, 'workbench-nav-ai-business')).toHaveCount(0);

    // 直接访问素材助手/经营助手页面：显示禁用提示且不渲染生成表单
    await page.goto('/pages/merchant/ai-material/index');
    await expect(tid(page, 'merchant-ai-material-page')).toBeVisible({ timeout: 15_000 });
    await expect(tid(page, 'ai-assistant-disabled')).toBeVisible();
    await expect(tid(page, 'ai-assistant-disabled')).toContainText('AI 助手暂未开启');
    await expect(tidAll(page, 'ai-form-card')).toHaveCount(0);

    await page.goto('/pages/merchant/ai-business/index');
    await expect(tid(page, 'merchant-ai-business-page')).toBeVisible({ timeout: 15_000 });
    await expect(tid(page, 'ai-assistant-disabled')).toBeVisible();
    await expect(tidAll(page, 'ai-form-card')).toHaveCount(0);
  } finally {
    await setFlag('ai.material', originalMaterial);
    await setFlag('ai.business', originalBusiness);
  }
});
