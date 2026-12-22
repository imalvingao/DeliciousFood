/** 小程序端页面路由定义（架构 §8.2 路由清单骨架）。
 * 仅包含纯数据，不依赖 Taro 运行时，便于在构建配置与 node:test 中复用/校验。
 */

export type MiniappSection = 'customer' | 'merchant';

export interface MiniappRoute {
  /** 页面路径（与 src/pages 下的目录一致，同时写入 app.config.ts pages） */
  path: string;
  section: MiniappSection;
  /** 页面标题（中文） */
  title: string;
  /** 页面职责说明（占位页展示，来源：架构 §8.2） */
  description: string;
}

/** Taro 页面路径约定：pages/<section>/<name>/index */
function route(section: MiniappSection, name: string, title: string, description: string): MiniappRoute {
  return { path: `pages/${section}/${name}/index`, section, title, description };
}

/** 顾客端页面（架构 §8.2） */
export const CUSTOMER_ROUTES: readonly MiniappRoute[] = [
  route('customer', 'home', '首页', '商户主页 / 今日场次入口'),
  route('customer', 'booking', '预约', '选时段 / 人数 / 菜品 / 规则确认 / 支付'),
  route('customer', 'bookings', '我的预约', '我的预约列表 / 详情 / 核销码 / 退款状态'),
  route('customer', 'review', '评价', '订单评价'),
  route('customer', 'ideas', '共创提议', '提议 / 投票 / 进度'),
  route('customer', 'profile', '我的', '个人中心'),
];

/** 商户工作台页面（架构 §8.2；可同小程序内按 role_grant 显示入口） */
export const MERCHANT_ROUTES: readonly MiniappRoute[] = [
  route('merchant', 'login', '商户登录', '商户工作台登录入口'),
  route('merchant', 'dashboard', '商户工作台', '工作台首页'),
  route('merchant', 'session-edit', '场次编辑', '复制昨日 / 菜单 / 时段 / 发布'),
  route('merchant', 'session-media', '场次素材', '采购 / 备菜上传与分享卡'),
  route('merchant', 'orders', '订单管理', '订单列表 / 时段 / 备菜汇总 / 确认 / 取消 / 改地点'),
  route('merchant', 'redeem', '核销', '扫码 / 输码核销'),
  route('merchant', 'refunds', '退款处理', '退款申请列表与处理'),
  route('merchant', 'ideas', '提议管理', '回复 / 采纳 / 试做 / 上架'),
  route('merchant', 'reviews', '评价回复', '回复顾客评价'),
  route('merchant', 'bills', '营业日账单', '营业日账单与数据'),
  route('merchant', 'ai-material', '素材助手', '生成可编辑的群文案 / 海报文案 / 短视频脚本 / 直播提纲'),
  route('merchant', 'ai-business', '经营助手', '备菜预测 / 发布时机 / 试做建议'),
];

/** 全部页面（顺序即 app.config.ts pages 顺序：首页必须排在第一位） */
export const ALL_ROUTES: readonly MiniappRoute[] = [...CUSTOMER_ROUTES, ...MERCHANT_ROUTES];

/** 首页路径（app.config.ts pages[0]） */
export const HOME_ROUTE_PATH = 'pages/customer/home/index';

/** 商户工作台入口路径（登录占位页） */
export const MERCHANT_LOGIN_ROUTE_PATH = 'pages/merchant/login/index';

/** 个人中心（T08） */
export const CUSTOMER_PROFILE_ROUTE_PATH = 'pages/customer/profile/index';

/** 我的预约 / 我的订单入口（T12 实现） */
export const CUSTOMER_BOOKINGS_ROUTE_PATH = 'pages/customer/bookings/index';

/** 我的提议入口（T10 实现） */
export const CUSTOMER_IDEAS_ROUTE_PATH = 'pages/customer/ideas/index';

/** 商户工作台首页（T08 角色分流落点） */
export const MERCHANT_DASHBOARD_ROUTE_PATH = 'pages/merchant/dashboard/index';

/** 营业日账单（T08 展示计费标准，T13/T15 接入明细） */
export const MERCHANT_BILLS_ROUTE_PATH = 'pages/merchant/bills/index';

/** 素材助手（T21 AI 助手界面） */
export const MERCHANT_AI_MATERIAL_ROUTE_PATH = 'pages/merchant/ai-material/index';

/** 经营助手（T21 AI 助手界面） */
export const MERCHANT_AI_BUSINESS_ROUTE_PATH = 'pages/merchant/ai-business/index';

/** 按路径查找路由定义 */
export function findRoute(path: string): MiniappRoute | undefined {
  return ALL_ROUTES.find((item) => item.path === path);
}

/** 按路径取路由定义；路径未登记时抛出错误（用于页面内静态引用自身路由）。 */
export function getRoute(path: string): MiniappRoute {
  const found = findRoute(path);
  if (!found) {
    throw new Error(`未登记的小程序路由：${path}`);
  }
  return found;
}

/** 路由所属端：customer/merchant；未知返回 undefined */
export function sectionOf(path: string): MiniappSection | undefined {
  return findRoute(path)?.section;
}
