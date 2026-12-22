import { PRODUCT_NAME_PLACEHOLDER, resolveProductName, SAAS_DAY_FEE_FEN } from './product.ts';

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

console.log('miniapp product.test.ts: all assertions passed');
