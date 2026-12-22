import {
  PRODUCT_NAME_PLACEHOLDER,
  SAAS_DAY_FEE_FEN,
  formatFenAsYuan,
  formatSaasDayFee,
  resolveProductName,
} from './product.ts';

const assert = (cond: boolean, msg: string) => {
  if (!cond) {
    throw new Error(msg);
  }
};

assert(resolveProductName(undefined) === PRODUCT_NAME_PLACEHOLDER, '未配置时应回退到占位名称');
assert(resolveProductName('  ') === PRODUCT_NAME_PLACEHOLDER, '空白配置应回退到占位名称');
assert(resolveProductName('自定义名称') === '自定义名称', '已配置名称应生效');
assert(PRODUCT_NAME_PLACEHOLDER === '夜宵共创', '产品名称占位应为“夜宵共创”');
assert(SAAS_DAY_FEE_FEN === 660, '首期 SaaS 日费应为 660 分');
assert(formatFenAsYuan(660) === '6.60', '660 分应展示为 6.60 元');
assert(formatFenAsYuan(0) === '0.00', '0 分应展示为 0.00 元');
assert(formatFenAsYuan(1234) === '12.34', '1234 分应展示为 12.34 元');
assert(formatSaasDayFee() === '6.60 元 / 有效营业日', '默认 SaaS 日费文案应为 6.60 元 / 有效营业日');
assert(formatSaasDayFee(SAAS_DAY_FEE_FEN) === '6.60 元 / 有效营业日', '显式传参口径一致');

console.log('miniapp product.test.ts: all assertions passed');
