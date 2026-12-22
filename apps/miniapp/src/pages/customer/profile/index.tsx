import { View, Text, Navigator } from '@tarojs/components';
import IdentityPanel from '../../../components/IdentityPanel';
import LogoutButton from '../../../components/LogoutButton';
import RouteGuard from '../../../components/RouteGuard';
import { orderRoles, roleLabel } from '../../../config/roles';
import {
  CUSTOMER_BOOKINGS_ROUTE_PATH,
  CUSTOMER_IDEAS_ROUTE_PATH,
  CUSTOMER_PROFILE_ROUTE_PATH,
  HOME_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  getRoute,
} from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import './index.css';

const route = getRoute(CUSTOMER_PROFILE_ROUTE_PATH);

const ACCOUNT_STATUS_LABELS: Record<string, string> = {
  active: '正常',
  frozen: '已冻结',
};

function ProfileContent() {
  const auth = useAuth();
  const user = auth.user;
  const roleText = orderRoles(auth.roles).map(roleLabel).join(' / ') || '顾客';

  return (
    <View className="profile-page" data-testid="customer-profile">
      <Text className="profile-page__eyebrow">个人中心</Text>
      <Text className="profile-page__title">我的</Text>

      <View className="profile-card" data-testid="profile-info">
        <Text className="profile-card__title">账号资料</Text>
        <View className="profile-row">
          <Text className="profile-row__label">昵称</Text>
          <Text className="profile-row__value" data-testid="profile-nickname">
            {user?.nickname?.trim() || '未命名用户'}
          </Text>
        </View>
        <View className="profile-row">
          <Text className="profile-row__label">用户 ID</Text>
          <Text className="profile-row__value">{user?.id ?? '—'}</Text>
        </View>
        <View className="profile-row">
          <Text className="profile-row__label">手机号</Text>
          <Text className="profile-row__value" data-testid="profile-phone">
            {user?.phone_masked || '未绑定'}
          </Text>
        </View>
        <View className="profile-row">
          <Text className="profile-row__label">账号状态</Text>
          <Text className="profile-row__value">
            {user ? (ACCOUNT_STATUS_LABELS[user.status] ?? user.status) : '—'}
          </Text>
        </View>
        <View className="profile-row">
          <Text className="profile-row__label">角色</Text>
          <Text className="profile-row__value" data-testid="profile-roles">
            {roleText}
          </Text>
        </View>
      </View>

      <View className="profile-card">
        <Text className="profile-card__title">我的服务</Text>
        <Navigator
          className="profile-link"
          url={`/${CUSTOMER_BOOKINGS_ROUTE_PATH}`}
          data-testid="profile-orders-entry"
        >
          我的订单（预约记录 / 核销码 / 退款）
        </Navigator>
        <Navigator
          className="profile-link"
          url={`/${CUSTOMER_IDEAS_ROUTE_PATH}`}
          data-testid="profile-ideas-entry"
        >
          我的提议（共创提议 / 投票 / 进度）
        </Navigator>
        {auth.hasMerchantAccess ? (
          <Navigator
            className="profile-link"
            url={`/${MERCHANT_DASHBOARD_ROUTE_PATH}`}
            data-testid="profile-merchant-entry"
          >
            进入商户工作台
          </Navigator>
        ) : (
          <Text className="profile-card__hint" data-testid="profile-merchant-hint">
            当前账号未开通商户角色；如需使用商户工作台，可申请入驻。
          </Text>
        )}
        <Navigator className="profile-link" url={`/${HOME_ROUTE_PATH}`} data-testid="profile-home-entry">
          返回首页
        </Navigator>
      </View>

      <View className="profile-card">
        <IdentityPanel />
      </View>

      <View className="profile-card profile-card--actions">
        <LogoutButton />
      </View>
    </View>
  );
}

/**
 * 我的（个人中心，T08）：
 * 展示账号资料、我的订单入口、我的提议入口、登录方式管理（显式绑定/解绑）与退出登录；对应 T06 接口。
 */
export default function CustomerProfilePage() {
  return (
    <RouteGuard route={route}>
      <ProfileContent />
    </RouteGuard>
  );
}
