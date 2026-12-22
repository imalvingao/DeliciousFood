import { screen, waitFor } from '@testing-library/react';
import { expect } from 'vitest';

// AntD Form 校验在点击后异步执行；慢速 CI runner 下默认 1s findByText 超时不稳定。
// 使用显式超时轮询校验错误节点出现，不改变断言内容与校验强度。
export async function expectValidationText(text: string): Promise<void> {
  await waitFor(() => expect(screen.getByText(text)).toBeTruthy(), {
    timeout: 10_000,
    interval: 50,
  });
}
