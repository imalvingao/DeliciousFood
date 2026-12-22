import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import MerchantSessionEditPage from '../../src/pages/merchant/session-edit';
import { copySession, createSession, listSessions, publishSession } from '../mocks/merchant-trade-service';
import { redirectTo } from '../mocks/taro';
import { renderWithAuth } from './helpers';
import { loginAsOwner, loginAsStaff, seedDishMock, seedSessionMock } from './merchant-helpers';

function changeInput(label: string, value: string): void {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe('商户场次编辑页（组件）', () => {
  it('完整流程：新增菜品 → 加入菜单/时段 → 创建草稿 → 发布 → 标记售罄 → 地点变更通知 → 取消营业批量退款提示', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantSessionEditPage />);

    expect(await screen.findByTestId('merchant-session-edit-page')).toBeTruthy();
    expect(await screen.findByTestId('session-empty')).toBeTruthy();

    changeInput('新菜品名称', '测试烤串');
    changeInput('新菜品参考价(元)', '28');
    fireEvent.click(screen.getByTestId('create-dish'));
    const addBtn = await screen.findByTestId('add-dish-dish-1');
    fireEvent.click(addBtn);

    await screen.findByTestId('form-item-0');
    expect(screen.getByTestId('form-item-0').textContent).toContain('测试烤串');
    expect(screen.getByTestId('form-item-0').textContent).toContain('28.00 元');

    fireEvent.click(screen.getByTestId('add-slot'));
    await screen.findByTestId('form-slot-0');

    fireEvent.click(screen.getByTestId('session-create'));
    expect(await screen.findByTestId('session-active-status')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByTestId('session-active-status').textContent).toBe('草稿');
    });
    expect(createSession).toHaveBeenCalledWith(
      expect.objectContaining({
        day: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/),
        start_at: expect.stringMatching(/T18:00:00Z$/),
        end_at: expect.stringMatching(/T22:00:00Z$/),
        items: [expect.objectContaining({ dish_id: 'dish-1', price_fen: 2800, total_qty: 10 })],
        slots: [expect.objectContaining({ capacity: 20 })],
      }),
    );

    fireEvent.click(screen.getByTestId('session-publish'));
    await waitFor(() => {
      expect(screen.getByTestId('session-active-status').textContent).toBe('已发布');
    });
    expect(publishSession).toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('dish-soldout'));
    const soldOutTag = await screen.findByTestId('dish-soldout-tag');
    expect(soldOutTag.textContent).toBe('已售罄');
    expect(screen.getByText('已标记售罄')).toBeTruthy();

    changeInput('新地点', 'TEST_新地点');
    fireEvent.click(screen.getByRole('button', { name: '确认变更' }));
    const locationNotice = await screen.findByTestId('session-location-notice');
    expect(locationNotice.textContent).toContain('已通知顾客');

    fireEvent.click(screen.getByTestId('session-cancel'));
    expect(screen.getByText(/取消营业将通知该场次全部已预订顾客/)).toBeTruthy();
    fireEvent.click(screen.getByTestId('session-cancel-confirm'));
    const cancelResult = await screen.findByTestId('session-cancel-result');
    expect(cancelResult.textContent).toContain('已通知顾客');
    expect(cancelResult.textContent).toContain('批量全额退款');
    await waitFor(() => {
      expect(screen.getByTestId('session-active-status').textContent).toBe('已取消');
    });
  });

  it('复制昨日菜单：调用 copySession 并选中新草稿', async () => {
    loginAsOwner();
    seedDishMock();
    seedSessionMock();
    renderWithAuth(<MerchantSessionEditPage />);

    await screen.findByTestId('session-active-status');
    fireEvent.click(screen.getByTestId('copy-yesterday'));

    await waitFor(() => {
      expect(copySession).toHaveBeenCalledTimes(1);
    });
    const success = await screen.findByTestId('session-edit-success');
    expect(success.textContent).toContain('已复制昨日菜单为新草稿');
    await waitFor(() => {
      expect(screen.getByTestId('session-active-status').textContent).toBe('草稿');
    });
  });

  it('本地表单校验：非法营业日不调用创建接口并展示字段错误', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantSessionEditPage />);
    await screen.findByTestId('merchant-session-edit-page');

    changeInput('营业日', '2026/12/23');
    fireEvent.click(screen.getByTestId('session-create'));

    const errorBox = await screen.findByTestId('session-edit-error');
    expect(errorBox.textContent).toContain('请检查场次表单填写');
    expect(errorBox.textContent).toContain('VALIDATION_FAILED');
    expect(screen.getByTestId('session-edit-field-errors').textContent).toContain('day');
    expect(createSession).not.toHaveBeenCalled();
  });

  it('发布校验失败：展示服务端字段错误（至少 1 个可售菜品 / 时段）', async () => {
    loginAsOwner();
    seedSessionMock({
      session: { status: 'draft' },
      items: [],
      slots: [],
    });
    renderWithAuth(<MerchantSessionEditPage />);

    await screen.findByTestId('session-active-status');
    fireEvent.click(screen.getByTestId('session-publish'));

    const errorBox = await screen.findByTestId('session-edit-error');
    expect(errorBox.textContent).toContain('场次发布校验失败');
    expect(errorBox.textContent).toContain('VALIDATION_FAILED');
    const fieldErrors = await screen.findByTestId('session-edit-field-errors');
    expect(fieldErrors.textContent).toContain('items');
    expect(fieldErrors.textContent).toContain('slots');
  });

  it('权限守卫：无 session.edit 权限的员工访问被拒绝，不渲染页面', async () => {
    loginAsStaff();
    renderWithAuth(<MerchantSessionEditPage />);
    const denied = await screen.findByTestId('permission-denied');
    expect(denied.textContent).toContain('无权限访问「场次编辑」');
    expect(screen.queryByTestId('merchant-session-edit-page')).toBeNull();
  });

  it('会话失效：加载场次返回 401 时清理会话并跳转商户登录（带 redirect）', async () => {
    loginAsOwner();
    listSessions.mockRejectedValueOnce(
      new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '登录状态已失效' }),
    );
    renderWithAuth(<MerchantSessionEditPage />);

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/merchant/login/index?redirect=%2Fpages%2Fmerchant%2Fsession-edit%2Findex',
      });
    });
    expect(await screen.findByTestId('login-required')).toBeTruthy();
  });
});
