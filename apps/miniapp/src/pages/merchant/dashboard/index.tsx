import { View, Text, Navigator } from '@tarojs/components';
import LogoutButton from '../../../components/LogoutButton';
import RouteGuard from '../../../components/RouteGuard';
import {
  PERMISSION_LABELS,
  merchantRoutesFor,
  roleLabel,
  type AccessContext,
} from '../../../config/roles';
import {
  HOME_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  getRoute,
} from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import './index.css';

const route = getRoute(MERCHANT_DASHBOARD_ROUTE_PATH);

function DashboardContent() {
  const auth = useAuth();
  const context: AccessContext = {
    authenticated: true,
    roles: auth.roles,
    merchant_context: auth.merchantContext,
    permissions: auth.me?.permissions,
  };
  const navRoutes = merchantRoutesFor(context).filter(
    (item) => item.path !== MERCHANT_DASHBOARD_ROUTE_PATH,
  );
  const access = auth.merchantAccess;
  const permissionText = access.permissions.length
    ? access.permissions.map((item) => PERMISSION_LABELS[item] ?? item).join('、')
    : '—';

  return (
    <View className="workbench" data-testid="merchant-workbench">
      <Text className="workbench__eyebrow">商户工作台</Text>
      <Text className="workbench__title">{access.merchantName || route.title}</Text>
      <Text className="workbench__meta" data-testid="workbench-merchant-id">
        商户 ID：{access.merchantId ?? '—'}
      </Text>
      <Text className="workbench__meta" data-testid="workbench-role">
        当前角色：{access.role ? roleLabel(access.role) : '—'}
        {auth.user?.nickname ? ` · ${auth.user.nickname}` : ''}
      </Text>
      <Text className="workbench__meta" data-testid="workbench-permissions">
        生效权限：{permissionText}
      </Text>

      <View className="workbench__nav" data-testid="workbench-nav">
        <Text className="workbench__nav-title">功能入口（仅展示已授权）</Text>
        {navRoutes.map((item) => (
          <Navigator
            key={item.path}
            className="workbench__nav-item"
            url={`/${item.path}`}
            data-testid={`workbench-nav-${item.path.split('/')[2]}`}
          >
            <Text className="workbench__nav-name">{item.title}</Text>
            <Text className="workbench__nav-desc">{item.description}</Text>
          </Navigator>
        ))}
      </View>

      <View className="workbench__actions">
        <Navigator
          className="workbench__link"
          url={`/${HOME_ROUTE_PATH}`}
          data-testid="switch-to-customer"
        >
          切换到顾客端
        </Navigator>
        <LogoutButton />
      </View>
    </View>
  );
}

/**
 * 商户工作台首页（T08 角色分流落点）：
 * 展示商户上下文、角色与生效权限，并按权限过滤工作台入口（不展示无权限入口）。
 */
export default function MerchantDashboardPage() {
  return (
    <RouteGuard route={route}>
      <DashboardContent />
    </RouteGuard>
  );
}
