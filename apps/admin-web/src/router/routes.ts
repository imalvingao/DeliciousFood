// 运营后台路由清单与菜单分组（依据架构 §8.2 管理后台路由清单）。
// 每条路由声明允许访问的角色（roles）；菜单与受保护路由按当前会话角色过滤。
// 前端权限裁剪仅为表现层，服务端仍以 role_grant 校验并可能返回 403 FORBIDDEN。

import { BACKOFFICE_ROLES, OPS_ROLES, PLATFORM_ADMIN_ONLY } from '@/lib/permissions';

export const LOGIN_PATH = '/login';
export const DEFAULT_AUTHENTICATED_PATH = '/dashboard';

export type AdminRouteGroupTitle =
  | '总览'
  | '组织与权限'
  | '内容与分发'
  | '经营与财务'
  | '平台配置'
  | '运营支持'
  | '审计与分析';

export interface AdminRoute {
  /** 绝对路径（以 / 开头、无尾部斜杠，与架构 §8.2 一致） */
  path: string;
  /** 菜单与页面标题 */
  label: string;
  /** 菜单分组 */
  group: AdminRouteGroupTitle;
  /** 页面职责说明（占位页展示，后续业务页面沿用） */
  description: string;
  /** 允许访问的角色（任意角色命中即可见/可访问） */
  roles: readonly string[];
  /** 依赖的平台级功能开关（全局关闭时菜单隐藏；页面直访由服务端返回 FEATURE_DISABLED） */
  requiresFlags?: readonly string[];
}

/** 全部受保护路由（架构 §8.2 的 20 条 + T16 增补的 /leads、/inspections，共 22 条，顺序即菜单顺序）。 */
export const ADMIN_ROUTES: readonly AdminRoute[] = [
  {
    path: '/dashboard',
    label: '运营总览',
    group: '总览',
    description: '平台运行概览：服务健康检查（/healthz、/readyz）与经营关键指标。',
    roles: BACKOFFICE_ROLES,
  },
  {
    path: '/cities',
    label: '城市运营',
    group: '组织与权限',
    description: '城市列表、启用状态与城市运营配置。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/merchants',
    label: '商户管理',
    group: '组织与权限',
    description: '商户开通、归属审核、绑定代理与跨城迁移审批记录。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/agents',
    label: '代理管理',
    group: '组织与权限',
    description: '代理主体管理及其代理城市授权与收回。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/role-grants',
    label: '角色授权',
    group: '组织与权限',
    description: 'role_grant 授权、撤销与生效范围（platform / city / merchant）。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/users',
    label: '用户管理',
    group: '组织与权限',
    description: '用户检索、跨平台身份绑定查看与冻结处理。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/moderation',
    label: '内容审核',
    group: '内容与分发',
    description: '内容审核、举报处理与申诉决定。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/distribution-tasks',
    label: '分发任务',
    group: '内容与分发',
    description: '渠道分发任务审核与人工发布结果登记。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/bills',
    label: '营业日账单',
    group: '经营与财务',
    description: '商家 SaaS 日费账单（6.6 元/有效营业日，fee_type=saas_day_fee）确认、减免、标记已付与调整。',
    roles: PLATFORM_ADMIN_ONLY,
    requiresFlags: ['billing.saas_fee'],
  },
  {
    path: '/tariffs',
    label: '费率版本',
    group: '经营与财务',
    description: '费率版本（tariff）配置、生效时间与历史版本。',
    roles: PLATFORM_ADMIN_ONLY,
    requiresFlags: ['billing.saas_fee'],
  },
  {
    path: '/agent-ledger',
    label: '代理收益账本',
    group: '经营与财务',
    description: '代理收益入账、退款调整、平台确认与结算登记。',
    roles: PLATFORM_ADMIN_ONLY,
    requiresFlags: ['agent_revenue.enabled'],
  },
  {
    path: '/reconcile',
    label: '对账',
    group: '经营与财务',
    description: '支付与退款对账、差异核查与处理记录。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/feature-flags',
    label: '功能开关',
    group: '平台配置',
    description: '功能开关配置、历史记录、回滚与紧急关闭。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/templates',
    label: '模板管理',
    group: '平台配置',
    description: '消息与内容模板管理及发布。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/knowledge',
    label: '知识库',
    group: '平台配置',
    description: '运营知识库内容维护。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/leads',
    label: '招募线索',
    group: '运营支持',
    description: '线索看板、入驻跟踪（阶段推进）与线索转化商户入驻。',
    roles: OPS_ROLES,
    requiresFlags: ['city_agent.enabled'],
  },
  {
    path: '/training',
    label: '培训任务',
    group: '运营支持',
    description: '商户培训任务下发与完成情况跟踪。',
    roles: OPS_ROLES,
    requiresFlags: ['city_agent.enabled'],
  },
  {
    path: '/inspections',
    label: '巡检记录',
    group: '运营支持',
    description: '商户巡检记录、得分与整改状态，支持现场巡检提交。',
    roles: OPS_ROLES,
    requiresFlags: ['city_agent.enabled'],
  },
  {
    path: '/tickets',
    label: '服务工单',
    group: '运营支持',
    description: '商户服务工单受理、指派、处理与关闭进度。',
    roles: OPS_ROLES,
    requiresFlags: ['city_agent.enabled'],
  },
  {
    path: '/ai-advice',
    label: 'AI 建议',
    group: '运营支持',
    description: 'AI 经营建议审批与反馈。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/audit-logs',
    label: '审计日志',
    group: '审计与分析',
    description: '敏感操作审计日志查询。',
    roles: PLATFORM_ADMIN_ONLY,
  },
  {
    path: '/analytics',
    label: '数据统计',
    group: '审计与分析',
    description: '城市与平台经营数据对比分析。',
    roles: PLATFORM_ADMIN_ONLY,
  },
];

export interface AdminRouteGroup {
  title: AdminRouteGroupTitle;
  routes: AdminRoute[];
}

/** 按首次出现顺序将路由聚合为菜单分组。 */
export function groupAdminRoutes(routes: readonly AdminRoute[] = ADMIN_ROUTES): AdminRouteGroup[] {
  const groups: AdminRouteGroup[] = [];
  for (const route of routes) {
    let group = groups.find((item) => item.title === route.group);
    if (!group) {
      group = { title: route.group, routes: [] };
      groups.push(group);
    }
    group.routes.push(route);
  }
  return groups;
}

export function findAdminRoute(path: string): AdminRoute | undefined {
  return ADMIN_ROUTES.find((route) => route.path === path);
}

export function getAdminRoute(path: string): AdminRoute {
  const route = findAdminRoute(path);
  if (!route) {
    throw new Error(`未登记的后台路由：${path}`);
  }
  return route;
}
