/** 产品名称占位（配置项，最终名称待产品确认后替换）。 */
export const PRODUCT_NAME_PLACEHOLDER = '夜宵共创';

/** 读取配置的产品名称；未配置时回退到占位名称。 */
export function resolveProductName(configured?: string): string {
  const value = (configured ?? '').trim();
  return value.length > 0 ? value : PRODUCT_NAME_PLACEHOLDER;
}

/** 首期商家端 SaaS 日费（分/有效营业日，确认口径：6.6 元 = 660 分）。 */
export const SAAS_DAY_FEE_FEN = 660;

/** 分 → 元展示文本（保留两位小数，用于只读展示）。 */
export function formatFenAsYuan(fen: number): string {
  if (!Number.isFinite(fen)) return '0.00';
  return (fen / 100).toFixed(2);
}
