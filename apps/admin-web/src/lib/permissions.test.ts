import { describe, expect, it } from 'vitest';
import { ADMIN_ROUTES } from '@/router/routes';
import {
  ALL_ROLES,
  BACKOFFICE_ROLES,
  OPS_ROLES,
  ROLE_CITY_AGENT,
  ROLE_CITY_OPERATOR,
  ROLE_CONTENT_CREATOR,
  ROLE_CUSTOMER,
  ROLE_LABELS,
  ROLE_MERCHANT_OWNER,
  ROLE_MERCHANT_STAFF,
  ROLE_PLATFORM_ADMIN,
  canAccessRoute,
  filterRoutesByRoles,
  firstAccessiblePath,
  hasAnyRole,
  isBackofficeRole,
} from './permissions';

describe('admin-web 角色与路由权限', () => {
  it('全部角色枚举与中文标签完整覆盖', () => {
    expect(ALL_ROLES).toEqual([
      ROLE_CUSTOMER,
      ROLE_MERCHANT_OWNER,
      ROLE_MERCHANT_STAFF,
      ROLE_CITY_AGENT,
      ROLE_CITY_OPERATOR,
      ROLE_PLATFORM_ADMIN,
      ROLE_CONTENT_CREATOR,
    ]);
    for (const role of ALL_ROLES) {
      expect(ROLE_LABELS[role]?.trim().length).toBeGreaterThan(0);
    }
  });

  it('hasAnyRole 对空角色、命中与未命中返回正确结果', () => {
    expect(hasAnyRole([], [ROLE_PLATFORM_ADMIN])).toBe(false);
    expect(hasAnyRole(undefined, [ROLE_PLATFORM_ADMIN])).toBe(false);
    expect(hasAnyRole([ROLE_PLATFORM_ADMIN], [ROLE_PLATFORM_ADMIN, ROLE_CITY_OPERATOR])).toBe(true);
    expect(hasAnyRole([ROLE_CUSTOMER], BACKOFFICE_ROLES)).toBe(false);
    expect(hasAnyRole([ROLE_MERCHANT_OWNER], BACKOFFICE_ROLES)).toBe(true);
  });

  it('平台管理员可访问全部 22 条受保护路由', () => {
    const accessible = filterRoutesByRoles(ADMIN_ROUTES, [ROLE_PLATFORM_ADMIN]);
    expect(accessible.map((route) => route.path)).toEqual(ADMIN_ROUTES.map((route) => route.path));
  });

  it('商户老板仅可访问总览菜单，后台管理路由均被裁剪', () => {
    const accessible = filterRoutesByRoles(ADMIN_ROUTES, [ROLE_MERCHANT_OWNER]);
    expect(accessible.map((route) => route.path)).toEqual(['/dashboard']);
    for (const path of ['/cities', '/merchants', '/role-grants', '/users', '/feature-flags', '/audit-logs']) {
      const route = ADMIN_ROUTES.find((item) => item.path === path);
      expect(route).toBeDefined();
      expect(canAccessRoute(route!, [ROLE_MERCHANT_OWNER])).toBe(false);
    }
  });

  it('总览允许全部后台角色，运营支持路由允许运营/代理角色，其余管理路由仅允许平台管理员', () => {
    const opsPaths = ['/leads', '/training', '/inspections', '/tickets'];
    for (const route of ADMIN_ROUTES) {
      if (route.path === '/dashboard') {
        expect(route.roles).toEqual([...BACKOFFICE_ROLES]);
      } else if (opsPaths.includes(route.path)) {
        expect(route.roles).toEqual([...OPS_ROLES]);
      } else {
        expect(route.roles).toEqual([ROLE_PLATFORM_ADMIN]);
      }
    }
  });

  it('城市运营/代理角色可见运营支持菜单，不可见平台管理与计费账本路由', () => {
    for (const role of [ROLE_CITY_OPERATOR, ROLE_CITY_AGENT]) {
      const paths = filterRoutesByRoles(ADMIN_ROUTES, [role]).map((route) => route.path);
      expect(paths).toEqual(['/dashboard', '/leads', '/training', '/inspections', '/tickets']);
      for (const path of ['/bills', '/tariffs', '/agent-ledger', '/templates', '/cities', '/agents']) {
        const route = ADMIN_ROUTES.find((item) => item.path === path);
        expect(route).toBeDefined();
        expect(canAccessRoute(route!, [role])).toBe(false);
      }
    }
  });

  it('顾客/内容创作者无任何可访问后台路由', () => {
    for (const role of [ROLE_CUSTOMER, ROLE_CONTENT_CREATOR]) {
      expect(filterRoutesByRoles(ADMIN_ROUTES, [role])).toEqual([]);
      expect(firstAccessiblePath(ADMIN_ROUTES, [role])).toBeUndefined();
      expect(isBackofficeRole([role])).toBe(false);
    }
  });

  it('多角色账号取并集（平台管理员 + 其他角色仍可访问全部）', () => {
    expect(filterRoutesByRoles(ADMIN_ROUTES, [ROLE_MERCHANT_OWNER, ROLE_PLATFORM_ADMIN])).toHaveLength(ADMIN_ROUTES.length);
    expect(firstAccessiblePath(ADMIN_ROUTES, [ROLE_CITY_OPERATOR, ROLE_CITY_AGENT])).toBe('/dashboard');
  });

  it('isBackofficeRole 对后台角色返回 true', () => {
    for (const role of BACKOFFICE_ROLES) {
      expect(isBackofficeRole([role])).toBe(true);
    }
  });
});
