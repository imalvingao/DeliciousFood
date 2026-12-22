import type { ReactElement } from 'react';
import { expect } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { AuthProvider } from '../../src/services/auth-context';

/** 在 AuthProvider 内渲染页面（与 app.tsx 运行时一致）。 */
export function renderWithAuth(ui: ReactElement) {
  return render(<AuthProvider>{ui}</AuthProvider>);
}

/** 填写账号密码登录表单（可访问名称与 Playwright 用例一致：账号 / 密码）。 */
export function fillPasswordForm(username: string, password: string): void {
  fireEvent.change(screen.getByLabelText('账号'), { target: { value: username } });
  fireEvent.change(screen.getByLabelText('密码'), { target: { value: password } });
}

/** 点击可访问名称为「登录」的提交按钮（页面上唯一含该名称的 role=button）。 */
export function clickLogin(): void {
  fireEvent.click(screen.getByRole('button', { name: '登录' }));
}

/** 断言页面文本不含已作废的旧计费口径。 */
export function expectNoLegacyFeeText(container: HTMLElement): void {
  const text = container.textContent ?? '';
  expect(text).not.toMatch(/9\.9/);
  expect(text).not.toMatch(/990/);
  expect(text).not.toContain('首期免费');
}
