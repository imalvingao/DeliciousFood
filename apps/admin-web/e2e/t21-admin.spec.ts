import { expect, request as playwrightRequest, test, type APIRequestContext, type Page } from '@playwright/test';

/**
 * T21 admin-web 真实浏览器冒烟（Chromium + 真实 Go API + worker + 隔离 MySQL + TEST_ 数据）：
 * - 登录后从菜单进入 /ai-advice，验证城市助手与内容计划生成、证据窗口/样本量/不确定性/降级标记；
 * - AI 建议列表/详情展示证据与降级标记，完成通过、驳回（必填校验）与反馈持久化；
 * - /knowledge 新建草稿 → 提交审核 → 发布 → 归档 生命周期。
 * 通过 T21_E2E_AI_PROVIDER=mock|degraded 切换正常/模板降级模式（由 global-setup 重启 API 与 worker）。
 */

test.describe.configure({ mode: 'serial' });

const AI_MODE = (process.env.T21_E2E_AI_PROVIDER ?? 'mock').trim().toLowerCase();
const DEGRADED = AI_MODE === 'degraded';
const DEGRADED_NOTICE = 'AI 模型未配置，以下为模板化结果';
const API_BASE =
  process.env.T21_E2E_API_TARGET ??
  `http://127.0.0.1:${process.env.T21_E2E_API_PORT ?? 18087}`;
const PLATFORM_USERNAME = process.env.T21_E2E_PLATFORM_USERNAME ?? 'TEST_platform_admin';
const PLATFORM_PASSWORD = process.env.T21_E2E_PLATFORM_PASSWORD ?? 'TEST_Platform#Passw0rd';

let apiCtx: APIRequestContext;
let adminToken = '';

function auth(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

function uniqueSuffix(): string {
  return `${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function loginViaUi(page: Page): Promise<void> {
  await page.goto('/login');
  await expect(page.getByPlaceholder('请输入账号')).toBeVisible();
  await page.getByPlaceholder('请输入账号').fill(PLATFORM_USERNAME);
  await page.getByPlaceholder('请输入密码').fill(PLATFORM_PASSWORD);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await expect(page.getByTestId('admin-layout')).toBeVisible({ timeout: 20_000 });
  const token = await page.evaluate(() => window.localStorage.getItem('df_admin_token'));
  expect(token, '登录后 localStorage 应写入 df_admin_token').toBeTruthy();
  adminToken = token as string;
}

async function prepareAuthenticatedPage(page: Page): Promise<void> {
  if (!adminToken) {
    await loginViaUi(page);
    return;
  }
  await page.addInitScript((token) => {
    try {
      window.localStorage.setItem('df_admin_token', token);
    } catch {
      // 忽略存储不可用
    }
  }, adminToken);
}

async function listApprovalAdvice(token: string): Promise<Array<Record<string, unknown>>> {
  const response = await apiCtx.get('/v1/ai/advice?page=1&page_size=100&assistant_type=city&scope_type=city', {
    headers: auth(token),
  });
  expect(response.ok(), '列表查询 AI 建议失败').toBeTruthy();
  const payload = (await response.json()) as { items?: Array<Record<string, unknown>> };
  return payload.items ?? [];
}

async function waitForAdvice(
  token: string,
  id: string,
  predicate: (advice: Record<string, unknown>) => boolean,
  timeoutMs = 10_000,
): Promise<Record<string, unknown>> {
  const started = Date.now();
  let latest: Record<string, unknown> = {};
  while (Date.now() - started < timeoutMs) {
    const response = await apiCtx.get(`/v1/ai/advice/${id}`, { headers: auth(token) });
    if (response.ok()) {
      latest = (await response.json()) as Record<string, unknown>;
      if (predicate(latest)) return latest;
    }
    await sleep(200);
  }
  throw new Error(`等待 AI 建议 ${id} 状态超时，最后响应：${JSON.stringify(latest)}`);
}

async function createPendingCityAdvice(
  token: string,
  suffix: string,
  taskType: 'city.content_plan' | 'city.training_task',
): Promise<Record<string, unknown>> {
  const citiesResponse = await apiCtx.get('/v1/admin/cities?page=1&page_size=100', { headers: auth(token) });
  expect(citiesResponse.ok(), '查询城市失败').toBeTruthy();
  const cities = (await citiesResponse.json()) as { items?: Array<{ id: string; status?: string }> };
  const city = (cities.items ?? []).find((item) => item.status === 'active') ?? cities.items?.[0];
  expect(city?.id, '缺少可用城市，请先执行 seed').toBeTruthy();

  const createResponse = await apiCtx.post('/v1/ai/advice', {
    headers: auth(token),
    data: {
      assistant_type: 'city',
      task_type: taskType,
      scope_type: 'city',
      scope_id: city?.id,
      constraints: { topic: `T21 E2E 浏览器 ${suffix}` },
    },
  });
  expect(createResponse.status(), '创建 AI 生成任务应返回 202').toBe(202);
  const accepted = (await createResponse.json()) as { job_id: string };
  expect(accepted.job_id).toBeTruthy();

  const started = Date.now();
  while (Date.now() - started < 15_000) {
    const poll = await apiCtx.get(`/v1/ai/advice/${accepted.job_id}`, { headers: auth(token) });
    expect(poll.ok()).toBeTruthy();
    const body = (await poll.json()) as Record<string, unknown>;
    if (body.status === 'succeeded') return body;
    if (body.status === 'failed') throw new Error(`AI 生成任务失败：${JSON.stringify(body)}`);
    await sleep(250);
  }
  throw new Error('等待 AI worker 生成建议超时');
}

test.beforeAll(async () => {
  apiCtx = await playwrightRequest.newContext({ baseURL: API_BASE });
});

test.afterAll(async () => {
  await apiCtx.dispose();
});

test('城市助手与内容计划：真实浏览器生成并展示证据窗口/样本量/不确定性与降级标记', async ({ page }) => {
  await loginViaUi(page);

  // 从后台菜单进入 AI 建议页面（真实路由与受保护布局）
  await page.getByTestId('nav-ai-advice').click();
  await expect(page.getByTestId('ai-advice-page')).toBeVisible({ timeout: 15_000 });

  const statusCard = page.getByTestId('ai-status-card');
  await expect(statusCard).toContainText(DEGRADED ? '已降级' : '正常运行', { timeout: 10_000 });
  if (DEGRADED) {
    await expect(page.getByTestId('ai-degraded-banner')).toBeVisible();
    await expect(page.getByTestId('ai-degraded-banner')).toContainText(DEGRADED_NOTICE);
  } else {
    await expect(page.getByTestId('ai-degraded-banner')).toHaveCount(0);
  }

  const cityCard = page.getByTestId('city-assistant-card');
  await expect(cityCard).toBeVisible();
  await expect(cityCard).toContainText('不自动发布');
  const generateButton = page.getByTestId('city-assistant-generate');
  await expect(generateButton).toBeEnabled({ timeout: 10_000 });

  const suffix = uniqueSuffix();
  const beforeIds = new Set((await listApprovalAdvice(adminToken)).map((item) => String(item.id)));

  await page.getByTestId('city-assistant-topic').fill(`T21 E2E 城市计划-${suffix}`);
  await generateButton.click();

  const cityResult = page.getByTestId('city-assistant-result');
  await expect(cityResult).toBeVisible({ timeout: 30_000 });
  await expect(cityResult).toContainText('证据窗口');
  await expect(cityResult).toContainText('样本量');
  await expect(cityResult).toContainText('不确定性');
  if (DEGRADED) {
    await expect(page.getByTestId('city-assistant-degraded-notice')).toHaveText(DEGRADED_NOTICE);
  } else {
    await expect(page.getByTestId('city-assistant-degraded')).toHaveCount(0);
  }

  // 验证真实 API 写入的建议具备证据窗口/样本量/不确定性与降级标记
  const started = Date.now();
  let created: Record<string, unknown> | undefined;
  while (Date.now() - started < 10_000) {
    const items = await listApprovalAdvice(adminToken);
    created = items.find((item) => !beforeIds.has(String(item.id)));
    if (created) break;
    await sleep(200);
  }
  expect(created, '应能在建议列表中找到刚生成的城市建议').toBeTruthy();
  expect(created?.task_type).toBe('city.content_plan');
  expect(created?.degraded).toBe(DEGRADED);
  expect(created?.evidence_window ?? created?.content_json).toBeTruthy();
  expect(typeof created?.sample_size).toBe('number');
  expect(String(created?.uncertainty_note ?? '')).not.toBe('');
  if (DEGRADED) {
    expect(JSON.stringify(created?.content_json ?? {})).toContain(DEGRADED_NOTICE);
  }

  // 建议列表展示证据窗口与降级标记
  const evidenceCell = page.getByTestId(`ai-advice-evidence-${String(created?.id)}`);
  await expect(evidenceCell).toBeVisible({ timeout: 10_000 });
  await expect(evidenceCell).toContainText('证据窗口：');
  if (DEGRADED) {
    await expect(page.getByTestId(`ai-degraded-tag-${String(created?.id)}`)).toContainText('降级输出');
    await expect(page.getByTestId(`ai-degraded-notice-${String(created?.id)}`)).toContainText(DEGRADED_NOTICE);
  } else {
    await expect(page.getByTestId(`ai-degraded-tag-${String(created?.id)}`)).toHaveCount(0);
  }
});

test('AI 建议列表/详情：展示证据与降级标记，完成任务通过、驳回与反馈', async ({ page }) => {
  await prepareAuthenticatedPage(page);
  if (!adminToken) {
    await loginViaUi(page);
  }
  const suffix = uniqueSuffix();
  const approveTarget = await createPendingCityAdvice(adminToken, `${suffix}-approve`, 'city.content_plan');
  const rejectTarget = await createPendingCityAdvice(adminToken, `${suffix}-reject`, 'city.training_task');
  const approveId = String(approveTarget.id);
  const rejectId = String(rejectTarget.id);
  expect(approveTarget.approval_status).toBe('pending');
  expect(rejectTarget.approval_status).toBe('pending');

  await page.goto('/ai-advice');
  await expect(page.getByTestId('ai-advice-page')).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId('ai-status-card')).toContainText(DEGRADED ? '已降级' : '正常运行', {
    timeout: 10_000,
  });

  const approveEvidence = page.getByTestId(`ai-advice-evidence-${approveId}`);
  await expect(approveEvidence).toBeVisible({ timeout: 10_000 });
  await expect(approveEvidence).toContainText('证据窗口：');
  const approveRow = page.locator('tr', { hasText: approveId });
  await expect(approveRow).toContainText('样本量：');
  await expect(approveRow).toContainText('不确定性：');
  if (DEGRADED) {
    await expect(page.getByTestId(`ai-degraded-tag-${approveId}`)).toContainText('降级输出');
  } else {
    await expect(page.getByTestId(`ai-degraded-tag-${approveId}`)).toHaveCount(0);
  }

  // 详情弹窗：证据窗口/样本量/不确定性/降级标记
  await approveRow.getByRole('button', { name: '详情' }).click();
  const detailDialog = page.getByRole('dialog');
  await expect(detailDialog).toContainText('AI 建议详情');
  await expect(detailDialog).toContainText('证据窗口');
  await expect(detailDialog).toContainText('样本量');
  await expect(detailDialog).toContainText('不确定性说明');
  await expect(detailDialog).toContainText('降级标记');
  if (DEGRADED) {
    await expect(detailDialog.getByTestId('ai-detail-degraded-notice')).toHaveText(DEGRADED_NOTICE);
    await expect(detailDialog).toContainText('是（降级输出）');
  } else {
    await expect(detailDialog.getByTestId('ai-detail-degraded-banner')).toHaveCount(0);
  }
  await detailDialog.getByRole('button', { name: '关闭' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);

  // 审批通过
  await page.getByTestId(`ai-advice-approve-${approveId}`).click();
  const approveDialog = page.getByRole('dialog');
  await expect(approveDialog).toContainText(`审批通过 AI 建议 · ${approveId}`);
  const approveNote = `T21 E2E 审批说明-${suffix}`;
  await approveDialog.getByLabel('审批说明（可选）').fill(approveNote);
  await approveDialog.getByRole('button', { name: '确认通过' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const approved = await waitForAdvice(adminToken, approveId, (item) => item.approval_status === 'approved');
  expect(approved.approved_by).toBeTruthy();
  await expect(page.getByTestId(`ai-advice-approve-${approveId}`)).toHaveCount(0);

  // 反馈：采纳并填写实际效果
  await page.getByTestId(`ai-advice-feedback-${approveId}`).click();
  const feedbackDialog = page.getByRole('dialog');
  await expect(feedbackDialog).toContainText(`反馈 AI 建议 · ${approveId}`);
  const feedbackNote = `T21 E2E 实际效果-${suffix}`;
  await feedbackDialog.getByLabel('实际效果说明（可选）').fill(feedbackNote);
  await feedbackDialog.getByRole('button', { name: '提交反馈' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const feedbackSaved = await waitForAdvice(adminToken, approveId, (item) => {
    const feedback = item.feedback as { adopted?: boolean; effect_note?: string } | undefined;
    return feedback?.adopted === true && feedback?.effect_note === feedbackNote;
  });
  expect(feedbackSaved.approval_status).toBe('approved');

  // 驳回：必填校验 + 驳回理由持久化
  await page.getByTestId(`ai-advice-reject-${rejectId}`).click();
  const rejectDialog = page.getByRole('dialog');
  await expect(rejectDialog).toContainText(`驳回 AI 建议 · ${rejectId}`);
  await rejectDialog.getByRole('button', { name: '确认驳回' }).click();
  await expect(rejectDialog.getByText('请填写驳回理由')).toBeVisible();
  const rejectReason = `T21 E2E 驳回理由-${suffix}`;
  await rejectDialog.getByLabel('驳回理由').fill(rejectReason);
  await rejectDialog.getByRole('button', { name: '确认驳回' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const rejected = await waitForAdvice(adminToken, rejectId, (item) => item.approval_status === 'rejected');
  expect(rejected.approval_status).toBe('rejected');
  // 服务端 DTO 不返回 reject_reason；通过审计日志验证驳回理由已留痕
  let auditFound = false;
  const auditStarted = Date.now();
  while (Date.now() - auditStarted < 8_000) {
    const auditResponse = await apiCtx.get(
      '/v1/admin/audit-logs?action=ai_advice.reject&page=1&page_size=20',
      { headers: auth(adminToken) },
    );
    if (auditResponse.ok()) {
      const audits = (await auditResponse.json()) as { items?: unknown[] };
      auditFound = (audits.items ?? []).some((item) => JSON.stringify(item).includes(rejectReason));
      if (auditFound) break;
    }
    await sleep(200);
  }
  expect(auditFound, '驳回理由应写入审计日志').toBe(true);
});

test('知识条目生命周期：新建草稿 → 提交审核 → 发布 → 归档', async ({ page }) => {
  await prepareAuthenticatedPage(page);
  if (!adminToken) {
    await loginViaUi(page);
  }
  const suffix = uniqueSuffix();
  const title = `T21 E2E 知识条目-${suffix}`;
  const content = `T21 E2E 知识正文：证据窗口、样本量与不确定性必须随建议展示。${suffix}`;

  await page.goto('/knowledge');
  await expect(page.getByTestId('knowledge-page')).toBeVisible({ timeout: 15_000 });
  await page.getByTestId('knowledge-create-open').click();
  const createDialog = page.getByRole('dialog');
  await expect(createDialog).toContainText('新建知识条目');
  await createDialog.getByLabel('分类').fill('T21 E2E');
  await createDialog.getByLabel('标题').fill(title);
  await createDialog.getByLabel('内容').fill(content);
  await createDialog.getByLabel('标签（可选，逗号分隔）').fill('T21,E2E');
  await createDialog.getByRole('button', { name: '创建条目' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);

  const row = page.locator('tr', { hasText: title });
  await expect(row).toBeVisible({ timeout: 10_000 });
  const entryId = (await row.locator('code').first().innerText()).trim();
  expect(entryId).toBeTruthy();
  await expect(page.getByTestId(`knowledge-status-${entryId}`)).toHaveText('草稿');

  // 草稿 → 提交审核
  await page.getByTestId(`knowledge-submit-${entryId}`).click();
  const submitDialog = page.getByRole('dialog');
  await expect(submitDialog).toContainText(`提交审核 · ${title}`);
  await submitDialog.getByLabel('审核说明（可选）').fill('T21 E2E 提交审核');
  await submitDialog.getByRole('button', { name: '确认提交审核' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByTestId(`knowledge-status-${entryId}`)).toHaveText('待审核');

  // 待审核 → 发布（版本号递增）
  await page.getByTestId(`knowledge-publish-${entryId}`).click();
  const publishDialog = page.getByRole('dialog');
  await expect(publishDialog).toContainText(`发布知识条目 · ${title}`);
  await publishDialog.getByRole('button', { name: '确认发布' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByTestId(`knowledge-status-${entryId}`)).toHaveText('已发布');
  const publishedRow = page.locator('tr', { hasText: title });
  await expect(publishedRow).toContainText('v2');

  // 已发布 → 归档
  await page.getByTestId(`knowledge-archive-${entryId}`).click();
  const archiveDialog = page.getByRole('dialog');
  await expect(archiveDialog).toContainText(`归档知识条目 · ${title}`);
  await archiveDialog.getByRole('button', { name: '确认归档' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByTestId(`knowledge-status-${entryId}`)).toHaveText('已归档');
  await expect(page.getByTestId(`knowledge-submit-${entryId}`)).toHaveCount(0);
  await expect(page.getByTestId(`knowledge-publish-${entryId}`)).toHaveCount(0);
  await expect(page.getByTestId(`knowledge-archive-${entryId}`)).toHaveCount(0);

  // 真实 API 持久化校验
  const listResponse = await apiCtx.get('/v1/admin/knowledge/entries?status=archived&page=1&page_size=100', {
    headers: auth(adminToken),
  });
  expect(listResponse.ok()).toBeTruthy();
  const list = (await listResponse.json()) as {
    items?: Array<{ id: string; title: string; version?: number; published_at?: string | null }>;
  };
  const saved = (list.items ?? []).find((item) => item.id === entryId);
  expect(saved?.title).toBe(title);
  expect(saved?.version).toBe(2);
  expect(saved?.published_at).toBeTruthy();
});
