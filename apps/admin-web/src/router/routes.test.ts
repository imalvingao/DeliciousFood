import { describe, expect, it } from 'vitest';
import { BACKOFFICE_ROLES, OPS_ROLES, ROLE_PLATFORM_ADMIN } from '@/lib/permissions';
import {
  ADMIN_ROUTES,
  DEFAULT_AUTHENTICATED_PATH,
  LOGIN_PATH,
  findAdminRoute,
  getAdminRoute,
  groupAdminRoutes,
} from './routes';

// 架构 §8.2 管理后台路由清单（20 条）+ T16 增补的 /leads、/inspections（共 22 条）。
const ARCHITECTURE_PROTECTED_PATHS = [
  '/dashboard',
  '/cities',
  '/merchants',
  '/agents',
  '/role-grants',
  '/users',
  '/feature-flags',
  '/moderation',
  '/reconcile',
  '/templates',
  '/training',
  '/tickets',
  '/bills',
  '/tariffs',
  '/agent-ledger',
  '/knowledge',
  '/ai-advice',
  '/distribution-tasks',
  '/audit-logs',
  '/analytics',
  '/leads',
  '/inspections',
];

describe('admin-web 路由清单', () => {
  it('登录路径与默认首页常量正确', () => {
    expect(LOGIN_PATH).toBe('/login');
    expect(DEFAULT_AUTHENTICATED_PATH).toBe('/dashboard');
  });

  it('预置 22 条受保护路由（架构 §8.2 的 20 条 + T16 增补 2 条）', () => {
    expect(ADMIN_ROUTES).toHaveLength(22);
    expect(ADMIN_ROUTES.map((route) => route.path).sort()).toEqual(
      [...ARCHITECTURE_PROTECTED_PATHS].sort(),
    );
    expect(findAdminRoute(LOGIN_PATH)).toBeUndefined();
  });

  it('路由路径唯一、以 / 开头、无尾部斜杠且为小写短横线格式', () => {
    const paths = ADMIN_ROUTES.map((route) => route.path);
    expect(new Set(paths).size).toBe(paths.length);
    for (const path of paths) {
      expect(path).toMatch(/^\/[a-z][a-z-]*$/);
    }
  });

  it('每条路由均有非空中文标题、分组与职责说明', () => {
    for (const route of ADMIN_ROUTES) {
      expect(route.label.trim().length).toBeGreaterThan(0);
      expect(route.group.trim().length).toBeGreaterThan(0);
      expect(route.description.trim().length).toBeGreaterThan(0);
    }
  });

  it('默认受保护首页在路由清单内，登录路径不在其中', () => {
    expect(findAdminRoute(DEFAULT_AUTHENTICATED_PATH)).toBeDefined();
    expect(ADMIN_ROUTES.some((route) => route.path === LOGIN_PATH)).toBe(false);
  });

  it('findAdminRoute / getAdminRoute 查询行为', () => {
    expect(findAdminRoute('/bills')?.label).toBe('营业日账单');
    expect(findAdminRoute('/not-exists')).toBeUndefined();
    expect(getAdminRoute('/role-grants').path).toBe('/role-grants');
    expect(() => getAdminRoute('/not-exists')).toThrow(/未登记的后台路由/);
  });

  it('菜单分组覆盖全部路由且不重不漏、保持声明顺序', () => {
    const groups = groupAdminRoutes();
    const flattened = groups.flatMap((group) => group.routes.map((route) => route.path));
    expect(flattened).toEqual(ADMIN_ROUTES.map((route) => route.path));
    for (const group of groups) {
      expect(group.routes.length).toBeGreaterThan(0);
      for (const route of group.routes) {
        expect(route.group).toBe(group.title);
      }
    }
    expect(new Set(groups.map((group) => group.title)).size).toBe(groups.length);
  });

  it('每条路由声明角色权限：总览允许后台角色，运营支持允许运营/代理角色，其余管理路由仅平台管理员', () => {
    const opsPaths = ['/leads', '/training', '/inspections', '/tickets'];
    for (const route of ADMIN_ROUTES) {
      expect(route.roles.length).toBeGreaterThan(0);
      if (route.path === '/dashboard') {
        expect(route.roles).toEqual([...BACKOFFICE_ROLES]);
      } else if (opsPaths.includes(route.path)) {
        expect(route.roles).toEqual([...OPS_ROLES]);
      } else {
        expect(route.roles).toEqual([ROLE_PLATFORM_ADMIN]);
      }
    }
  });

  it('T16 路由声明功能开关依赖：city_agent / billing.saas_fee / agent_revenue.enabled', () => {
    const byPath = Object.fromEntries(ADMIN_ROUTES.map((route) => [route.path, route]));
    expect(byPath['/leads']?.requiresFlags).toEqual(['city_agent.enabled']);
    expect(byPath['/training']?.requiresFlags).toEqual(['city_agent.enabled']);
    expect(byPath['/inspections']?.requiresFlags).toEqual(['city_agent.enabled']);
    expect(byPath['/tickets']?.requiresFlags).toEqual(['city_agent.enabled']);
    expect(byPath['/bills']?.requiresFlags).toEqual(['billing.saas_fee']);
    expect(byPath['/tariffs']?.requiresFlags).toEqual(['billing.saas_fee']);
    expect(byPath['/agent-ledger']?.requiresFlags).toEqual(['agent_revenue.enabled']);
    expect(byPath['/templates']?.requiresFlags).toBeUndefined();
    expect(byPath['/cities']?.requiresFlags).toBeUndefined();
  });
});
