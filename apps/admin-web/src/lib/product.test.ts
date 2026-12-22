import { describe, expect, it } from 'vitest';
import {
  formatFenAsYuan,
  PRODUCT_NAME_PLACEHOLDER,
  resolveProductName,
  SAAS_DAY_FEE_FEN,
} from './product';

describe('product 配置', () => {
  it('未配置产品名称时回退到占位名称“夜宵共创”', () => {
    expect(PRODUCT_NAME_PLACEHOLDER).toBe('夜宵共创');
    expect(resolveProductName(undefined)).toBe('夜宵共创');
    expect(resolveProductName('   ')).toBe('夜宵共创');
  });

  it('配置了产品名称时使用配置值', () => {
    expect(resolveProductName('自定义名称')).toBe('自定义名称');
  });

  it('首期 SaaS 日费为 660 分（6.6 元/有效营业日）', () => {
    expect(SAAS_DAY_FEE_FEN).toBe(660);
    expect(formatFenAsYuan(SAAS_DAY_FEE_FEN)).toBe('6.60');
    expect(formatFenAsYuan(0)).toBe('0.00');
  });
});
