import type { ReactElement } from 'react';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { AuthProvider } from '../../src/services/auth-context';
import { clearToken, setToken } from '../../src/services/api';
import { loginWithPassword, type LoginResponse } from '../../src/services/auth';
import { AI_DEGRADED_NOTICE } from '../../src/config/ai-assistant';
import {
  getAiStatus,
  listAiAdvice,
  type AiAdvice,
  type AiStatusResponse,
} from '../../src/services/ai-assistant';
import MerchantAiMaterialPage from '../../src/pages/merchant/ai-material/index';
import MerchantAiBusinessPage from '../../src/pages/merchant/ai-business/index';
import MerchantDashboardPage from '../../src/pages/merchant/dashboard/index';
import { setClipboardData } from '../mocks/taro';

/**
 * T21 真实后端集成测试（商户 AI 助手，H5 运行时链路）：
 * 真实 Go API + MySQL 隔离测试库 + 真实 worker + 真实 api-client/fetch/services；
 * 仅替换 Taro 运行时与 @tarojs/components 为 DOM 替身。
 *
 * 前置：迁移 + seed（--prod 与 --test）；API 与 worker 使用同一 DATABASE_URL，
 * AI_PROVIDER=mock（正常模式）或留空（降级模板模式），WORKER_POLL_INTERVAL=200ms。
 * 环境变量：MINIAPP_API_BASE_URL（默认 http://127.0.0.1:8080）。
 * 登录限流 10 次/分钟/IP：本文件仅 1 次登录（owner）。
 */

const OWNER_USERNAME = 'TEST_merchant_owner';
const OWNER_PASSWORD = 'TEST_Merchant#Passw0rd';

let ownerLogin: LoginResponse;
let ownerToken = '';
let ownerMerchantId = '';

function renderInAuth(ui: ReactElement) {
  return render(<AuthProvider>{ui}</AuthProvider>);
}

function makeSuffix(): string {
  return `${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 6)}`;
}

function isDegradedStatus(status: AiStatusResponse): boolean {
  return status.status === 'degraded' || status.status === 'disabled';
}

async function waitForAdvice(
  predicate: (advice: AiAdvice) => boolean,
  assistant: 'material' | 'business',
  timeoutMs = 8000,
): Promise<AiAdvice> {
  const started = Date.now();
  while (Date.now() - started < timeoutMs) {
    const page = await listAiAdvice({
      scope_type: 'merchant',
      scope_id: ownerMerchantId,
      assistant_type: assistant,
      page: 1,
      page_size: 10,
    });
    const items = Array.isArray(page.items) ? page.items : [];
    const matched = items.find(predicate);
    if (matched) return matched;
    await new Promise((resolve) => setTimeout(resolve, 150));
  }
  throw new Error('未在历史 AI 建议中找到符合条件的记录');
}

beforeAll(async () => {
  ownerLogin = await loginWithPassword(OWNER_USERNAME, OWNER_PASSWORD);
  ownerToken = ownerLogin.access_token;
  ownerMerchantId = ownerLogin.merchant_context?.merchant_id ?? '';
  if (!ownerMerchantId) {
    throw new Error('owner 登录响应缺少 merchant_context.merchant_id');
  }
});

afterAll(() => {
  clearToken();
});

describe('T21 真实后端 AI 助手（素材助手 / 经营助手 / 工作台入口）', () => {
  it('素材助手：真实生成海报文案 → 证据窗口/样本量/不确定性 → 编辑复制 → 采纳反馈并持久化', async () => {
    setToken(ownerToken);
    const status = await getAiStatus();
    expect(status.assistants?.material).toBe(true);
    const degraded = isDegradedStatus(status);

    const view = renderInAuth(<MerchantAiMaterialPage />);
    expect(await screen.findByTestId('merchant-ai-material-page', {}, { timeout: 8000 })).toBeTruthy();
    await screen.findByTestId('ai-form-card', {}, { timeout: 8000 });

    if (degraded) {
      const banner = await screen.findByTestId('ai-degraded-banner');
      expect(banner.textContent).toContain(AI_DEGRADED_NOTICE);
    } else {
      expect(screen.queryByTestId('ai-degraded-banner')).toBeNull();
    }

    // 任务选项：群文案 / 海报文案 / 短视频脚本 / 直播提纲
    for (const label of ['群文案', '海报文案', '短视频脚本', '直播提纲']) {
      expect(screen.getByRole('button', { name: label })).toBeTruthy();
    }

    const suffix = makeSuffix();
    const topic = `T21集成测试海报-${suffix}`;
    fireEvent.click(screen.getByTestId('ai-task-material.poster_copy'));
    fireEvent.change(screen.getByLabelText('主题 / 卖点（可选）'), { target: { value: topic } });
    fireEvent.click(screen.getByTestId('ai-generate'));

    const result = await screen.findByTestId('ai-result', {}, { timeout: 15000 });
    expect(result.textContent ?? '').not.toContain('（无内容）');
    expect(screen.getByTestId('ai-result-window').textContent ?? '').toMatch(/证据窗口：.+/);
    expect(screen.getByTestId('ai-result-window').textContent ?? '').not.toContain('未提供证据窗口');
    expect(screen.getByTestId('ai-result-sample').textContent ?? '').toMatch(/样本量：.+/);
    expect(screen.getByTestId('ai-result-uncertainty').textContent ?? '').toMatch(/不确定性说明：.+/);
    expect(screen.getByTestId('ai-result-no-auto-publish').textContent ?? '').toContain('不会自动发布');

    if (degraded) {
      expect(screen.getByTestId('ai-result-degraded-badge').textContent).toContain('降级输出');
      expect(screen.getByTestId('ai-result-degraded').textContent).toContain(AI_DEGRADED_NOTICE);
      expect(screen.getByTestId('ai-result-degraded-reason').textContent ?? '').toContain(
        'provider_not_configured',
      );
    } else {
      expect(screen.queryByTestId('ai-result-degraded')).toBeNull();
    }

    const editor = screen.getByLabelText('可编辑生成结果') as HTMLTextAreaElement;
    expect(editor.value.trim().length).toBeGreaterThan(0);
    const originalText = editor.value;
    const editedText = `T21 集成测试编辑后的海报文案 ${suffix}`;
    fireEvent.change(editor, { target: { value: editedText } });
    fireEvent.click(screen.getByTestId('ai-copy'));
    await waitFor(() => {
      expect(setClipboardData).toHaveBeenCalledWith({ data: editedText });
    });
    expect((await screen.findByTestId('ai-success')).textContent ?? '').toContain('已复制');

    fireEvent.click(screen.getByTestId('ai-reset-text'));
    expect((screen.getByLabelText('可编辑生成结果') as HTMLTextAreaElement).value).toBe(originalText);

    // 反馈：采纳并填写效果说明，真实后端持久化
    const note = `T21集成测试反馈-${suffix}`;
    fireEvent.change(screen.getByLabelText('效果说明（可选）'), { target: { value: note } });
    fireEvent.click(screen.getByTestId('ai-feedback-adopt'));
    expect(await screen.findByTestId('ai-feedback-result', {}, { timeout: 8000 }).then((el) => el.textContent)).toContain(
      '已采纳',
    );

    const persisted = await waitForAdvice(
      (item) =>
        item.task_type === 'material.poster_copy' &&
        item.feedback?.adopted === true &&
        item.feedback?.effect_note === note,
      'material',
    );
    expect(persisted.degraded).toBe(degraded);
    expect(persisted.evidence_window ?? persisted.content_json).toBeTruthy();
    // 历史列表可看到刚生成的建议
    const historyButton = await screen.findByTestId(`ai-history-view-${persisted.id}`, {}, { timeout: 8000 });
    fireEvent.click(historyButton);
    expect((await screen.findByTestId('ai-result')).textContent ?? '').toContain(topic);

    view.unmount();
  });

  it('经营助手：真实生成试做建议 → 证据/不确定性展示 → 未采纳反馈并持久化', async () => {
    setToken(ownerToken);
    const status = await getAiStatus();
    expect(status.assistants?.business).toBe(true);
    const degraded = isDegradedStatus(status);

    renderInAuth(<MerchantAiBusinessPage />);
    await screen.findByTestId('merchant-ai-business-page', {}, { timeout: 8000 });
    await screen.findByTestId('ai-form-card', {}, { timeout: 8000 });

    for (const label of ['备菜预测', '发布时机', '试做建议']) {
      expect(screen.getByRole('button', { name: label })).toBeTruthy();
    }
    if (degraded) {
      expect((await screen.findByTestId('ai-degraded-banner')).textContent).toContain(AI_DEGRADED_NOTICE);
    }

    const suffix = makeSuffix();
    const input = `T21集成测试试做-${suffix}`;
    fireEvent.click(screen.getByTestId('ai-task-business.trial_suggestion'));
    fireEvent.change(screen.getByLabelText('试做方向（可选）'), { target: { value: input } });
    fireEvent.click(screen.getByTestId('ai-generate'));

    const result = await screen.findByTestId('ai-result', {}, { timeout: 15000 });
    expect(screen.getByTestId('ai-result-window').textContent ?? '').toMatch(/证据窗口：.+/);
    expect(screen.getByTestId('ai-result-sample').textContent ?? '').toMatch(/样本量：.+/);
    expect(screen.getByTestId('ai-result-uncertainty').textContent ?? '').toMatch(/不确定性说明：.+/);
    expect(result.textContent ?? '').not.toContain('（无内容）');
    if (degraded) {
      expect(screen.getByTestId('ai-result-degraded').textContent).toContain(AI_DEGRADED_NOTICE);
    }
    expect((screen.getByLabelText('可编辑生成结果') as HTMLTextAreaElement).value.trim().length).toBeGreaterThan(0);

    const note = `T21集成测试未采纳-${suffix}`;
    fireEvent.change(screen.getByLabelText('效果说明（可选）'), { target: { value: note } });
    fireEvent.click(screen.getByTestId('ai-feedback-not-adopt'));
    expect(
      (await screen.findByTestId('ai-feedback-result', {}, { timeout: 8000 })).textContent ?? '',
    ).toContain('未采纳');

    const persisted = await waitForAdvice(
      (item) =>
        item.task_type === 'business.trial_suggestion' &&
        item.feedback?.adopted === false &&
        item.feedback?.effect_note === note,
      'business',
    );
    expect(persisted.degraded).toBe(degraded);
  });

  it('商户工作台：AI 状态正常时展示素材助手与经营助手入口，不影响既有入口', async () => {
    setToken(ownerToken);
    const status = await getAiStatus();
    expect(status.assistants?.material).toBe(true);
    expect(status.assistants?.business).toBe(true);

    renderInAuth(<MerchantDashboardPage />);
    expect(await screen.findByTestId('workbench-nav-ai-material', {}, { timeout: 8000 })).toBeTruthy();
    expect(screen.getByTestId('workbench-nav-ai-business')).toBeTruthy();
    expect(screen.getByTestId('workbench-nav-orders')).toBeTruthy();
  });
});
