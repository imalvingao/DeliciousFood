// 受保护布局：会话恢复中/未登录/异常处理 + 按角色过滤菜单 + 顶栏用户信息与退出登录。

import { useMemo, useState } from 'react';
import { Button, Card, Layout, Menu, Space, Spin, Tag, Typography, type MenuProps } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router-dom';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import { listFeatureFlags } from '@/lib/api';
import { useAuth } from '@/lib/auth-context';
import { ROLE_LABELS } from '@/lib/permissions';
import { resolveProductName } from '@/lib/product';
import { filterRoutesByRoles } from '@/lib/permissions';
import { ADMIN_ROUTES, LOGIN_PATH, findAdminRoute, groupAdminRoutes } from '@/router/routes';

const { Header, Sider, Content } = Layout;

export default function ProtectedLayout() {
  const location = useLocation();
  const navigate = useNavigate();
  const { status, me, roles, error, reload, logout } = useAuth();
  const [loggingOut, setLoggingOut] = useState(false);
  const productName = resolveProductName(import.meta.env.VITE_PRODUCT_NAME);

  const isPlatformAdmin = roles.includes('platform_admin');
  const flagsQuery = useQuery({
    queryKey: ['feature-flags', 'global'],
    queryFn: () => listFeatureFlags({ scopeType: 'global' }),
    enabled: isPlatformAdmin,
    staleTime: 30000,
    retry: false,
  });

  const accessibleRoutes = useMemo(() => {
    const roleAllowed = filterRoutesByRoles(ADMIN_ROUTES, roles);
    if (!isPlatformAdmin) return roleAllowed;
    const flagsKnown = flagsQuery.isSuccess || flagsQuery.isError;
    const flagMap: Record<string, boolean> = {};
    for (const flag of flagsQuery.data ?? []) {
      if (flag.scope_type === 'global') {
        flagMap[flag.feature_key] = flag.enabled;
      }
    }
    return roleAllowed.filter((route) => {
      if (!route.requiresFlags || route.requiresFlags.length === 0) return true;
      // 旗标未知（加载中）先隐藏开关类菜单；加载失败时保守放行，页面内统一展示错误态。
      if (!flagsKnown) return false;
      if (flagsQuery.isError) return true;
      return route.requiresFlags.every((key) => flagMap[key] !== false);
    });
  }, [roles, isPlatformAdmin, flagsQuery.data, flagsQuery.isError, flagsQuery.isSuccess]);

  const menuItems = useMemo<MenuProps['items']>(
    () =>
      groupAdminRoutes(accessibleRoutes).map((group) => ({
        type: 'group' as const,
        key: `group:${group.title}`,
        label: group.title,
        children: group.routes.map((route) => ({
          key: route.path,
          label: <span data-testid={`nav-${route.path.slice(1)}`}>{route.label}</span>,
        })),
      })),
    [accessibleRoutes],
  );

  if (status === 'checking') {
    return (
      <div
        style={{
          minHeight: '100vh',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          justifyContent: 'center',
          gap: 12,
        }}
      >
        <Spin size="large" />
        <Typography.Text type="secondary">正在恢复登录态…</Typography.Text>
      </div>
    );
  }

  if (status === 'unauthenticated') {
    return <Navigate to={LOGIN_PATH} replace state={{ from: location.pathname }} />;
  }

  if (status === 'error') {
    return (
      <div style={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', padding: 24 }}>
        <Card style={{ width: 560, maxWidth: '100%' }}>
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Title level={4} style={{ margin: 0 }}>
              无法恢复登录态
            </Typography.Title>
            <ApiErrorAlert error={error} />
            <Space>
              <Button type="primary" onClick={() => void reload()}>
                重试
              </Button>
              <Button
                onClick={() => {
                  void logout().then(() => navigate(LOGIN_PATH, { replace: true }));
                }}
              >
                重新登录
              </Button>
            </Space>
          </Space>
        </Card>
      </div>
    );
  }

  const currentRoute = findAdminRoute(location.pathname);
  const selectedKeys = [currentRoute?.path ?? location.pathname];
  const nickname = me?.user.nickname?.trim();
  const userLabel = nickname || me?.user.id || '未知用户';

  const handleLogout = async () => {
    setLoggingOut(true);
    try {
      await logout();
      navigate(LOGIN_PATH, { replace: true });
    } finally {
      setLoggingOut(false);
    }
  };

  return (
    <Layout data-testid="admin-layout" style={{ minHeight: '100vh' }}>
      <Sider width={240} theme="light" style={{ borderRight: '1px solid #f0f0f0' }}>
        <div style={{ padding: '16px 20px', fontSize: 16, fontWeight: 600 }}>
          {productName} · 运营后台
        </div>
        {menuItems && menuItems.length > 0 ? (
          <Menu
            mode="inline"
            selectedKeys={selectedKeys}
            items={menuItems}
            onClick={({ key }) => navigate(key)}
            style={{ borderInlineEnd: 'none' }}
          />
        ) : (
          <div style={{ padding: '0 20px' }}>
            <Typography.Text type="secondary">当前账号没有可用的后台菜单</Typography.Text>
          </div>
        )}
      </Sider>
      <Layout>
        <Header
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            padding: '0 24px',
            background: '#fff',
            borderBottom: '1px solid #f0f0f0',
          }}
        >
          <Space>
            <Typography.Text strong>{currentRoute?.label ?? '运营后台'}</Typography.Text>
          </Space>
          <Space size="middle">
            <Space size={4}>
              <Typography.Text>{userLabel}</Typography.Text>
              {roles.map((role) => (
                <Tag key={role} color={role === 'platform_admin' ? 'blue' : 'default'}>
                  {ROLE_LABELS[role] ?? role}
                </Tag>
              ))}
            </Space>
            <Button onClick={() => void handleLogout()} loading={loggingOut}>
              退出登录
            </Button>
          </Space>
        </Header>
        <Content style={{ padding: 24 }}>
          <Outlet />
        </Content>
      </Layout>
    </Layout>
  );
}
