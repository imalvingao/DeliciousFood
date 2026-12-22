/**
 * Taro 路由跳转安全封装：吞掉重复跳转/栈异常的 Promise rejection，
 * 保证页面内仍保留可点击的兜底入口。
 */

import Taro from '@tarojs/taro';

function swallow(promise: unknown): void {
  if (promise && typeof (promise as Promise<unknown>).catch === 'function') {
    (promise as Promise<unknown>).catch(() => undefined);
  }
}

/** 关闭当前页并打开目标页（登录回跳 / 权限跳转常用）。 */
export function safeRedirect(url: string): void {
  try {
    swallow(Taro.redirectTo({ url }));
  } catch {
    // 导航失败时保留当前页及其兜底入口
  }
}

/** 保留当前页打开新页。 */
export function safeNavigate(url: string): void {
  try {
    swallow(Taro.navigateTo({ url }));
  } catch {
    // 导航失败时保留当前页
  }
}

/** 关闭所有页面并打开目标页（退出登录后回首页）。 */
export function safeRelaunch(url: string): void {
  try {
    swallow(Taro.reLaunch({ url }));
  } catch {
    // 导航失败时保留当前页
  }
}

/** 返回上一页；无页面栈时回退到指定页面。 */
export function safeNavigateBack(fallbackUrl: string): void {
  try {
    const result = Taro.navigateBack({ delta: 1 }) as unknown as Promise<unknown> | undefined;
    if (result && typeof result.catch === 'function') {
      result.catch(() => safeRedirect(fallbackUrl));
      return;
    }
  } catch {
    // fallthrough
  }
  safeRedirect(fallbackUrl);
}
