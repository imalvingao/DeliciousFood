/** 产品名称占位（配置项，最终名称待产品确认后替换）。 */
export const PRODUCT_NAME_PLACEHOLDER = '夜宵共创';

/** 读取配置的产品名称；未配置时回退到占位名称。 */
export function resolveProductName(configured?: string): string {
  const value = (configured ?? '').trim();
  return value.length > 0 ? value : PRODUCT_NAME_PLACEHOLDER;
}

/** 首期商家端 SaaS 日费（分/有效营业日，确认口径：6.6 元 = 660 分）。 */
export const SAAS_DAY_FEE_FEN = 660;

/** 分 → 元（两位小数，展示口径：660 分 = 6.60 元）。 */
export function formatFenAsYuan(fen: number): string {
  return (fen / 100).toFixed(2);
}

/** SaaS 日费展示文案（不含已作废的 9.9 元/990 分/首期免费口径）。 */
export function formatSaasDayFee(fen: number = SAAS_DAY_FEE_FEN): string {
  return `${formatFenAsYuan(fen)} 元 / 有效营业日`;
}
