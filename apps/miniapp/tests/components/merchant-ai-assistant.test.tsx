import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import MerchantAiBusinessPage from '../../src/pages/merchant/ai-business';
import MerchantAiMaterialPage from '../../src/pages/merchant/ai-material';
import MerchantDashboardPage from '../../src/pages/merchant/dashboard';
import { AI_DEGRADED_NOTICE } from '../../src/config/ai-assistant';
import type { AiAdvice } from '../../src/services/ai-assistant';
import type { AiStatusResponse } from '../../src/services/ai-assistant';
import {
  aiAssistantState,
  createAiAdvice,
  feedbackAiAdvice,
  getAiAdvice,
  getAiStatus,
  listAiAdvice,
} from '../mocks/ai-assistant-service';
import { redirectTo, setClipboardData } from '../mocks/taro';
import { renderWithAuth } from './helpers';
import { loginAsOwner, loginAsStaff } from './merchant-helpers';

function degradedStatus(): AiStatusResponse {
  return {
    status: 'degraded',
    provider: 'degraded',
    configured: false,
    degraded: true,
    reason: 'provider_not_configured',
    message: AI_DEGRADED_NOTICE,
    assistants: { material: true, business: true, city: true },
  };
}

function seedHistoryAdvice(overrides: Partial<AiAdvice> = {}): AiAdvice {
  const advice: AiAdvice = {
    id: 'history-1',
    created_at: '2026-12-20T10:00:00Z',
    updated_at: '2026-12-20T10:00:00Z',
    assistant_type: 'material',
    task_type: 'material.copywriting',
    scope_type: 'merchant',
    scope_id: 'm-1',
    status: 'succeeded',
    content_json: {
      task_type: 'material.copywriting',
      text: '历史群文案正文',
      variants: ['历史备选'],
      evidence: { window_start: '2026-11-01', window_end: '2026-11-30', sample_size: 20 },
      uncertainty_note: '历史样本说明',
    },
    evidence_window: { window_start: '2026-11-01', window_end: '2026-11-30', sample_size: 20 },
    sample_size: 20,
    uncertainty_note: '历史样本说明',
    degraded: false,
    provider: 'mock',
    ...overrides,
  };
  aiAssistantState.advices = [advice, ...aiAssistantState.advices];
  return advice;
}

describe('素材助手页（组件）', () => {
  it('展示任务选项，生成海报文案并展示证据/样本/不确定性，可编辑复制且不自动发布', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantAiMaterialPage />);
    await screen.findByTestId('ai-form-card');

    for (const label of ['群文案', '海报文案', '短视频脚本', '直播提纲']) {
      expect(screen.getByRole('button', { name: label })).toBeTruthy();
    }
    expect(screen.queryByTestId('ai-result')).toBeNull();
    expect(await screen.findByTestId('ai-history-empty')).toBeTruthy();
    expect(listAiAdvice).toHaveBeenCalledWith({
      scope_type: 'merchant',
      scope_id: 'm-1',
      assistant_type: 'material',
      page: 1,
      page_size: 10,
    });

    fireEvent.click(screen.getByTestId('ai-task-material.poster_copy'));
    fireEvent.change(screen.getByLabelText('主题 / 卖点（可选）'), {
      target: { value: '周末夜宵' },
    });
    fireEvent.click(screen.getByTestId('ai-generate'));

    const result = await screen.findByTestId('ai-result');
    expect(createAiAdvice).toHaveBeenCalledWith({
      assistant_type: 'material',
      task_type: 'material.poster_copy',
      scope_type: 'merchant',
      scope_id: 'm-1',
      constraints: { topic: '周末夜宵' },
    });
    expect(getAiAdvice).toHaveBeenCalledWith('ai-job-1');
    expect(screen.getByTestId('ai-result-window').textContent).toContain(
      '证据窗口：2026-12-01 ~ 2026-12-15',
    );
    expect(screen.getByTestId('ai-result-sample').textContent).toContain('样本量：12 条');
    expect(screen.getByTestId('ai-result-uncertainty').textContent).toContain('不确定性说明：');
    expect(result.textContent).toContain('周末夜宵 · 今日场次上线');
    expect(screen.getByTestId('ai-result-no-auto-publish').textContent).toContain('不会自动发布');
    expect(screen.queryByTestId('ai-result-degraded')).toBeNull();

    const editor = screen.getByLabelText('可编辑生成结果') as HTMLTextAreaElement;
    expect(editor.value).toContain('标题：周末夜宵 · 今日场次上线');
    fireEvent.change(editor, { target: { value: '我改过的海报文案' } });
    fireEvent.click(screen.getByTestId('ai-copy'));
    await waitFor(() => {
      expect(setClipboardData).toHaveBeenCalledWith({ data: '我改过的海报文案' });
    });
    expect((await screen.findByTestId('ai-success')).textContent).toContain('已复制到剪贴板');

    fireEvent.click(screen.getByTestId('ai-reset-text'));
    expect((screen.getByLabelText('可编辑生成结果') as HTMLTextAreaElement).value).toContain(
      '行动号召：立即查看今日场次',
    );

    const historyRow = await screen.findByTestId('ai-history-ai-advice-1');
    expect(historyRow.textContent).toContain('海报文案 · 已生成');
    fireEvent.click(screen.getByTestId('ai-history-view-ai-advice-1'));
    expect((await screen.findByTestId('ai-result')).textContent).toContain('立即查看今日场次');
  });

  it('群文案按 tone 约束提交，反馈采纳携带效果说明', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantAiMaterialPage />);
    await screen.findByTestId('ai-form-card');

    fireEvent.change(screen.getByLabelText('文案风格（可选）'), {
      target: { value: '热情接地气' },
    });
    fireEvent.click(screen.getByTestId('ai-generate'));
    const result = await screen.findByTestId('ai-result');
    expect(createAiAdvice).toHaveBeenCalledWith({
      assistant_type: 'material',
      task_type: 'material.copywriting',
      scope_type: 'merchant',
      scope_id: 'm-1',
      constraints: { tone: '热情接地气' },
    });
    expect(result.textContent).toContain('风格：热情接地气');
    expect(result.textContent).toContain('备选群文案一');

    fireEvent.change(screen.getByLabelText('效果说明（可选）'), {
      target: { value: ' 群发后咨询增加 ' },
    });
    fireEvent.click(screen.getByTestId('ai-feedback-adopt'));
    await waitFor(() => {
      expect(feedbackAiAdvice).toHaveBeenCalledWith('ai-advice-1', {
        adopted: true,
        effect_note: '群发后咨询增加',
      });
    });
    expect((await screen.findByTestId('ai-feedback-result')).textContent).toContain(
      '已反馈：已采纳',
    );
  });

  it('降级模式：顶部与结果均显式展示固定模板化提示', async () => {
    loginAsOwner();
    aiAssistantState.status = degradedStatus();
    renderWithAuth(<MerchantAiMaterialPage />);

    const banner = await screen.findByTestId('ai-degraded-banner');
    expect(banner.textContent).toContain(AI_DEGRADED_NOTICE);
    fireEvent.click(screen.getByTestId('ai-generate'));
    const result = await screen.findByTestId('ai-result');
    expect(screen.getByTestId('ai-result-degraded').textContent).toContain(AI_DEGRADED_NOTICE);
    expect(screen.getByTestId('ai-result-degraded-badge').textContent).toContain('降级输出');
    expect(screen.getByTestId('ai-result-degraded-reason').textContent).toContain(
      'provider_not_configured',
    );
    expect(result.textContent).toContain(AI_DEGRADED_NOTICE);
    expect(createAiAdvice).toHaveBeenCalledTimes(1);
  });

  it('功能开关关闭时隐藏生成表单并展示禁用提示', async () => {
    loginAsOwner();
    aiAssistantState.status = {
      status: 'disabled',
      degraded: false,
      message: 'AI 助手功能开关均已关闭',
      assistants: { material: false, business: false, city: false },
    };
    renderWithAuth(<MerchantAiMaterialPage />);

    const disabled = await screen.findByTestId('ai-assistant-disabled');
    expect(disabled.textContent).toContain('AI 助手功能开关均已关闭');
    expect(screen.queryByTestId('ai-form-card')).toBeNull();
    expect(screen.queryByTestId('ai-generate')).toBeNull();
    expect(screen.queryByTestId('ai-history-card')).toBeNull();
    expect(listAiAdvice).not.toHaveBeenCalled();
    expect(createAiAdvice).not.toHaveBeenCalled();
  });

  it('任务提交后轮询任务状态：running 后 succeeded 展示结果', async () => {
    loginAsOwner();
    const running: AiAdvice = {
      id: 'ai-job-1',
      assistant_type: 'material',
      task_type: 'material.live_outline',
      scope_type: 'merchant',
      scope_id: 'm-1',
      status: 'running',
    };
    const completed: AiAdvice = {
      id: 'polled-advice',
      assistant_type: 'material',
      task_type: 'material.live_outline',
      scope_type: 'merchant',
      scope_id: 'm-1',
      status: 'succeeded',
      content_json: {
        task_type: 'material.live_outline',
        title: '夜宵档口直播提纲',
        sections: [{ heading: '开场暖场', points: ['门店介绍'], duration_min: 5 }],
        evidence: { window_start: '2026-12-01', window_end: '2026-12-15', sample_size: 3 },
        uncertainty_note: '样本较小',
      },
      sample_size: 3,
      uncertainty_note: '样本较小',
      provider: 'mock',
    };
    getAiAdvice.mockResolvedValueOnce(running).mockResolvedValueOnce(completed);
    renderWithAuth(<MerchantAiMaterialPage />);
    await screen.findByTestId('ai-form-card');
    fireEvent.click(screen.getByTestId('ai-task-material.live_outline'));
    fireEvent.click(screen.getByTestId('ai-generate'));

    const result = await screen.findByTestId('ai-result', {}, { timeout: 3000 });
    expect(result.textContent).toContain('直播提纲：夜宵档口直播提纲');
    expect(screen.getByTestId('ai-result-sample').textContent).toContain('样本量：3 条');
    expect(getAiAdvice).toHaveBeenCalledTimes(2);
  });
});

describe('经营助手页（组件）', () => {
  it('商户员工可发起备菜预测、展示证据并提交未采纳反馈', async () => {
    loginAsStaff();
    renderWithAuth(<MerchantAiBusinessPage />);
    await screen.findByTestId('ai-form-card');

    for (const label of ['备菜预测', '发布时机', '试做建议']) {
      expect(screen.getByRole('button', { name: label })).toBeTruthy();
    }
    fireEvent.click(screen.getByTestId('ai-generate'));
    const result = await screen.findByTestId('ai-result');
    expect(createAiAdvice).toHaveBeenCalledWith({
      assistant_type: 'business',
      task_type: 'business.prep_forecast',
      scope_type: 'merchant',
      scope_id: 'm-1',
    });
    expect(result.textContent).toContain('备菜建议：');
    expect(result.textContent).toContain('测试烤串');
    expect(screen.getByTestId('ai-result-window').textContent).toContain('2026-12-01 ~ 2026-12-15');
    expect(screen.getByTestId('ai-result-uncertainty').textContent).toContain('不确定性说明：');

    fireEvent.click(screen.getByTestId('ai-feedback-not-adopt'));
    await waitFor(() => {
      expect(feedbackAiAdvice).toHaveBeenCalledWith('ai-advice-1', { adopted: false });
    });
    expect((await screen.findByTestId('ai-feedback-result')).textContent).toContain(
      '已反馈：未采纳',
    );
    expect(listAiAdvice).toHaveBeenCalledWith({
      scope_type: 'merchant',
      scope_id: 'm-1',
      assistant_type: 'business',
      page: 1,
      page_size: 10,
    });
  });

  it('试做建议按 topic 约束提交并支持查看历史建议', async () => {
    loginAsOwner();
    seedHistoryAdvice({
      id: 'history-business',
      assistant_type: 'business',
      task_type: 'business.trial_suggestion',
      content_json: {
        task_type: 'business.trial_suggestion',
        ideas: [
          {
            title: '历史试做方向小份试吃组合',
            rationale: '降低尝试门槛',
            evidence_refs: ['证据窗口 2026-11-01 ~ 2026-11-30'],
          },
        ],
        evidence: { window_start: '2026-11-01', window_end: '2026-11-30', sample_size: 9 },
        uncertainty_note: '历史不确定性说明',
      },
      feedback: { adopted: true, effect_note: '已试做' },
    });
    renderWithAuth(<MerchantAiBusinessPage />);
    await screen.findByTestId('ai-form-card');

    const historyRow = await screen.findByTestId('ai-history-history-business');
    expect(historyRow.textContent).toContain('试做建议 · 已生成');
    fireEvent.click(screen.getByTestId('ai-history-view-history-business'));
    expect((await screen.findByTestId('ai-result')).textContent).toContain(
      '历史试做方向小份试吃组合',
    );
    expect(screen.getByTestId('ai-result-window').textContent).toContain('2026-11-01 ~ 2026-11-30');
    expect(screen.getByTestId('ai-feedback-result').textContent).toContain('已反馈：已采纳');

    fireEvent.click(screen.getByTestId('ai-task-business.trial_suggestion'));
    fireEvent.change(screen.getByLabelText('试做方向（可选）'), {
      target: { value: '小份尝鲜' },
    });
    fireEvent.click(screen.getByTestId('ai-generate'));
    await waitFor(() => {
      expect(createAiAdvice).toHaveBeenCalledWith({
        assistant_type: 'business',
        task_type: 'business.trial_suggestion',
        scope_type: 'merchant',
        scope_id: 'm-1',
        constraints: { topic: '小份尝鲜' },
      });
    });
    expect((await screen.findByTestId('ai-result')).textContent).toContain(
      '小份尝鲜小份试吃组合',
    );
  });
});

describe('AI 助手错误处理与工作台入口', () => {
  it('状态接口失败展示错误与重试；429 生成失败展示限流等待提示', async () => {
    loginAsOwner();
    getAiStatus.mockRejectedValueOnce(
      new ApiError({ code: 'INTERNAL_ERROR', status: 500, message: '状态接口暂不可用' }),
    );
    renderWithAuth(<MerchantAiMaterialPage />);
    const statusError = await screen.findByTestId('ai-status-error');
    expect(statusError.textContent).toContain('状态接口暂不可用');
    expect(screen.queryByTestId('ai-form-card')).toBeNull();

    fireEvent.click(screen.getByTestId('ai-status-retry'));
    await screen.findByTestId('ai-form-card');

    createAiAdvice.mockRejectedValueOnce(
      new ApiError({
        code: 'RATE_LIMITED',
        status: 429,
        message: '今日 AI 生成次数已达上限',
        details: { retry_after_seconds: 30 },
      }),
    );
    fireEvent.click(screen.getByTestId('ai-generate'));
    const error = await screen.findByTestId('ai-error');
    expect(error.textContent).toContain('今日 AI 生成次数已达上限');
    expect(error.textContent).toContain('约 30 秒后可重试');
    expect(error.textContent).toContain('RATE_LIMITED');
  });

  it('生成任务返回 401 时清理会话并跳转商户登录', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantAiMaterialPage />);
    await screen.findByTestId('ai-form-card');
    createAiAdvice.mockRejectedValueOnce(
      new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '登录状态已失效' }),
    );
    fireEvent.click(screen.getByTestId('ai-generate'));
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/merchant/login/index?redirect=%2Fpages%2Fmerchant%2Fai-material%2Findex',
      });
    });
    expect(await screen.findByTestId('login-required')).toBeTruthy();
  });

  it('工作台根据 AI 状态显示/隐藏素材助手与经营助手入口', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantDashboardPage />);
    expect(await screen.findByTestId('workbench-nav-ai-material')).toBeTruthy();
    expect(screen.getByTestId('workbench-nav-ai-business')).toBeTruthy();
  });

  it('工作台在 AI 助手开关关闭或状态异常时隐藏入口且不影响其他入口', async () => {
    loginAsOwner();
    aiAssistantState.status = {
      status: 'disabled',
      degraded: false,
      assistants: { material: false, business: false, city: false },
    };
    renderWithAuth(<MerchantDashboardPage />);
    await screen.findByTestId('dashboard-unavailable-notice');
    await waitFor(() => {
      expect(getAiStatus).toHaveBeenCalled();
    });
    expect(screen.getByTestId('workbench-nav-orders')).toBeTruthy();
    expect(screen.queryByTestId('workbench-nav-ai-material')).toBeNull();
    expect(screen.queryByTestId('workbench-nav-ai-business')).toBeNull();
  });

  it('工作台 AI 状态接口失败时隐藏 AI 入口', async () => {
    loginAsOwner();
    getAiStatus.mockRejectedValueOnce(
      new ApiError({ code: 'INTERNAL_ERROR', status: 500, message: '状态接口异常' }),
    );
    renderWithAuth(<MerchantDashboardPage />);
    await screen.findByTestId('dashboard-unavailable-notice');
    await waitFor(() => {
      expect(getAiStatus).toHaveBeenCalled();
    });
    expect(screen.getByTestId('workbench-nav-reviews')).toBeTruthy();
    expect(screen.queryByTestId('workbench-nav-ai-material')).toBeNull();
    expect(screen.queryByTestId('workbench-nav-ai-business')).toBeNull();
  });
});
