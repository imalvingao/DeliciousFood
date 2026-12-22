import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import MerchantDashboardPage from '../../src/pages/merchant/dashboard';
import MerchantIdeasPage from '../../src/pages/merchant/ideas';
import MerchantReviewsPage from '../../src/pages/merchant/reviews';
import { merchantState } from '../mocks/merchant-state';
import {
  launchIdea,
  listMerchantIdeas,
  listMerchantReviews,
  reportReview,
  replyIdea,
  replyReview,
} from '../mocks/merchant-content-service';
import { getMerchantDashboard } from '../mocks/merchant-trade-service';
import { redirectTo } from '../mocks/taro';
import { renderWithAuth } from './helpers';
import { loginAsOwner, loginAsStaff, seedDishMock } from './merchant-helpers';

function changeInput(label: string, value: string): void {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe('商户提议管理页（组件）', () => {
  it('回复、采纳、试做/拒绝、上架并关联菜品（含授权同意记录）', async () => {
    loginAsOwner();
    seedDishMock({ id: 'dish-1', name: '测试烤串' });
    merchantState.ideas = [
      {
        id: 'idea-1',
        merchant_id: 'm-1',
        author_user_id: 'user-1',
        title: 'TEST_提议',
        description: '想吃烤脑花',
        status: 'submitted',
        vote_count: 5,
        comment_count: 2,
        created_at: '2026-12-21T10:00:00Z',
      },
    ];
    renderWithAuth(<MerchantIdeasPage />);

    const card = await screen.findByTestId('idea-idea-1');
    expect(card.textContent).toContain('TEST_提议');
    expect(card.textContent).toContain('待处理');
    expect(screen.getByTestId('idea-ref-dish-dish-1').textContent).toContain('dish-1');

    changeInput('回复内容 TEST_提议', '感谢建议');
    fireEvent.click(screen.getByTestId('idea-reply-idea-1'));
    await waitFor(() => {
      expect(screen.getByTestId('idea-idea-1').textContent).toContain('商户回复：感谢建议');
    });
    expect(replyIdea).toHaveBeenCalledWith('idea-1', '感谢建议');

    changeInput('处理备注 TEST_提议', '计划下周试做');
    fireEvent.click(screen.getByTestId('idea-accept-idea-1'));
    await waitFor(() => {
      expect(screen.getByTestId('idea-idea-1').textContent).toContain('已采纳');
    });

    changeInput('关联菜品 ID TEST_提议', 'dish-1');
    changeInput('授权同意记录 TEST_提议', '命名授权已确认');
    fireEvent.click(screen.getByTestId('idea-launch-idea-1'));
    await waitFor(() => {
      const updated = screen.getByTestId('idea-idea-1');
      expect(updated.textContent).toContain('已上架');
      expect(updated.textContent).toContain('已关联菜品 dish-1');
    });
    expect(launchIdea).toHaveBeenCalledWith('idea-1', {
      dish_id: 'dish-1',
      consent_record: '命名授权已确认',
      note: '计划下周试做',
    });
  });

  it('上架校验：缺少关联菜品或授权记录时不调用接口并提示', async () => {
    loginAsOwner();
    merchantState.ideas = [
      {
        id: 'idea-1',
        merchant_id: 'm-1',
        author_user_id: 'user-1',
        title: 'TEST_提议',
        status: 'submitted',
      },
    ];
    renderWithAuth(<MerchantIdeasPage />);
    await screen.findByTestId('idea-idea-1');

    fireEvent.click(screen.getByTestId('idea-launch-idea-1'));
    expect((await screen.findByTestId('ideas-error')).textContent).toContain('请填写上架关联的菜品 ID');

    changeInput('关联菜品 ID TEST_提议', 'dish-1');
    fireEvent.click(screen.getByTestId('idea-launch-idea-1'));
    expect((await screen.findByTestId('ideas-error')).textContent).toContain('请填写命名/授权同意记录');
    expect(launchIdea).not.toHaveBeenCalled();
  });

  it('共创功能关闭（FEATURE_DISABLED）时展示降级提示', async () => {
    loginAsOwner();
    listMerchantIdeas.mockRejectedValueOnce(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        message: '共创功能未开启',
        details: { feature_key: 'co_creation.enabled' },
      }),
    );
    renderWithAuth(<MerchantIdeasPage />);
    const errorBox = await screen.findByTestId('ideas-error');
    expect(errorBox.textContent).toContain('共创功能未开启');
    expect(errorBox.textContent).toContain('FEATURE_DISABLED');
  });
});

describe('商户评价回复页（组件）', () => {
  it('展示评价、回复评价并提交举报', async () => {
    loginAsOwner();
    merchantState.reviews = [
      {
        id: 'review-1',
        booking_id: 'booking-1',
        merchant_id: 'm-1',
        user_id: 'user-1',
        rating: 5,
        content: '味道很好',
        status: 'approved',
        created_at: '2026-12-22T10:00:00Z',
      },
    ];
    renderWithAuth(<MerchantReviewsPage />);

    const card = await screen.findByTestId('review-review-1');
    expect(card.textContent).toContain('评分 5/5');
    expect(card.textContent).toContain('味道很好');
    expect(card.textContent).toContain('已发布');

    fireEvent.click(screen.getByTestId('review-report-review-1'));
    expect((await screen.findByTestId('reviews-error')).textContent).toContain('请填写举报原因');
    expect(reportReview).not.toHaveBeenCalled();

    changeInput('评价回复 review-1', '谢谢光临');
    fireEvent.click(screen.getByTestId('review-reply-review-1'));
    await waitFor(() => {
      expect(screen.getByTestId('review-review-1').textContent).toContain('已有回复：谢谢光临');
    });
    expect(replyReview).toHaveBeenCalledWith('review-1', '谢谢光临');

    changeInput('举报原因 review-1', '含广告内容');
    fireEvent.click(screen.getByTestId('review-report-review-1'));
    const reported = await screen.findByTestId('review-reported-review-1');
    expect(reported.textContent).toContain('已举报：含广告内容');
    expect(reportReview).toHaveBeenCalledWith('review-1', '含广告内容');
    expect((await screen.findByTestId('reviews-success')).textContent).toContain('举报已提交');
  });

  it('评价功能关闭（FEATURE_DISABLED）时展示提示；具备 content.publish 的员工可访问', async () => {
    loginAsStaff(['content.publish']);
    listMerchantReviews.mockRejectedValueOnce(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        message: '评价功能未开启',
        details: { feature_key: 'review.enabled' },
      }),
    );
    renderWithAuth(<MerchantReviewsPage />);

    expect(await screen.findByTestId('merchant-reviews-page')).toBeTruthy();
    const errorBox = await screen.findByTestId('reviews-error');
    expect(errorBox.textContent).toContain('评价功能未开启');
    expect(errorBox.textContent).toContain('FEATURE_DISABLED');
  });
});

describe('商户看板（组件）', () => {
  it('接口 501 时展示降级提示，且不影响工作台入口', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantDashboardPage />);

    const notice = await screen.findByTestId('dashboard-unavailable-notice');
    expect(notice.textContent).toContain('经营看板数据暂未开放');
    expect(notice.textContent).toContain('NOT_IMPLEMENTED');
    expect(screen.getByTestId('workbench-nav-session-edit')).toBeTruthy();
    expect(screen.getByTestId('workbench-nav-orders')).toBeTruthy();
  });

  it('接口可用时展示指标卡片（fen/ratio/count 与环比）', async () => {
    loginAsOwner();
    merchantState.dashboard = {
      from: '2026-12-01T00:00:00Z',
      to: '2026-12-22T00:00:00Z',
      generated_at: '2026-12-22T12:00:00Z',
      metrics: [
        { key: 'revenue', label: '今日营收', value: 6600, unit: 'fen', delta_bp: 120 },
        { key: 'conversion', label: '转化率', value: 0.125, unit: 'ratio' },
        { key: 'orders', label: '订单数', value: 12, unit: 'count' },
      ],
    };
    renderWithAuth(<MerchantDashboardPage />);

    const metrics = await screen.findByTestId('dashboard-metrics');
    expect(metrics).toBeTruthy();
    expect(screen.getByTestId('metric-revenue').textContent).toContain('今日营收');
    expect(screen.getByTestId('metric-revenue').textContent).toContain('66.00 元');
    expect(screen.getByTestId('metric-revenue').textContent).toContain('120 bp');
    expect(screen.getByTestId('metric-conversion').textContent).toContain('12.5%');
    expect(screen.getByTestId('metric-orders').textContent).toContain('12');
    expect(metrics.textContent).toContain('2026-12-22 12:00');
  });

  it('看板 500 错误展示重试，重试后进入 501 降级提示', async () => {
    loginAsOwner();
    getMerchantDashboard.mockRejectedValueOnce(
      new ApiError({ code: 'INTERNAL_ERROR', status: 500, message: '服务器内部错误' }),
    );
    renderWithAuth(<MerchantDashboardPage />);

    const errorBox = await screen.findByTestId('dashboard-error');
    expect(errorBox.textContent).toContain('服务器内部错误');
    expect(errorBox.textContent).toContain('INTERNAL_ERROR');
    fireEvent.click(screen.getByTestId('dashboard-retry'));
    expect(await screen.findByTestId('dashboard-unavailable-notice')).toBeTruthy();
  });

  it('看板 401 清理会话并跳转商户登录', async () => {
    loginAsOwner();
    getMerchantDashboard.mockRejectedValueOnce(
      new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '登录状态已失效' }),
    );
    renderWithAuth(<MerchantDashboardPage />);

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/merchant/login/index?redirect=%2Fpages%2Fmerchant%2Fdashboard%2Findex',
      });
    });
    expect(await screen.findByTestId('login-required')).toBeTruthy();
  });
});
