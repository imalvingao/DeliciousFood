import { useMemo } from 'react';
import { Button, Layout, Menu, Space, Tag, Typography, type MenuProps } from 'antd';
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router-dom';
import { clearAdminToken, isAdminAuthenticated } from '@/lib/auth';
import { resolveProductName } from '@/lib/product';
import { LOGIN_PATH, findAdminRoute, groupAdminRoutes } from '@/router/routes';

const { Header, Sider, Content } = Layout;

/**
 * 受保护布局骨架（T03）：
 * - 未登录（无令牌）访问任意受保护路由时重定向到 /login，并记录来源路径；
 * - 左侧菜单由架构 §8.2 路由清单分组生成；
 * - 菜单/按钮按 role_grant 权限隐藏由后续认证任务接入（服务端仍会校验权限）。
 */
export default function ProtectedLayout() {
  const location = useLocation();
  const navigate = useNavigate();
  const productName = resolveProductName(import.meta.env.VITE_PRODUCT_NAME);
  const authenticated = isAdminAuthenticated();

  const menuItems = useMemo<MenuProps['items']>(
    () =>
      groupAdminRoutes().map((group) => ({
        type: 'group' as const,
        key: `group:${group.title}`,
        label: group.title,
        children: group.routes.map((route) => ({
          key: route.path,
          label: route.label,
        })),
      })),
    [],
  );

  if (!authenticated) {
    return <Navigate to={LOGIN_PATH} replace state={{ from: location.pathname }} />;
  }

  const currentRoute = findAdminRoute(location.pathname);
  const selectedKeys = [currentRoute?.path ?? location.pathname];

  const handleLogout = () => {
    clearAdminToken();
    navigate(LOGIN_PATH, { replace: true });
  };

  return (
    <Layout style={{ minHeight: '100vh' }}>
      <Sider width={232} theme="light" style={{ borderRight: '1px solid #f0f0f0' }}>
        <div style={{ padding: '16px 20px', fontSize: 16, fontWeight: 600 }}>
          {productName} · 运营后台
        </div>
        <Menu
          mode="inline"
          selectedKeys={selectedKeys}
          items={menuItems}
          onClick={({ key }) => navigate(key)}
          style={{ borderInlineEnd: 'none' }}
        />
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
            <Tag>路由骨架</Tag>
          </Space>
          <Space>
            <Typography.Text type="secondary">占位登录（待 T06 接入真实认证）</Typography.Text>
            <Button onClick={handleLogout}>退出登录</Button>
          </Space>
        </Header>
        <Content style={{ padding: 24 }}>
          <Outlet />
        </Content>
      </Layout>
    </Layout>
  );
}
