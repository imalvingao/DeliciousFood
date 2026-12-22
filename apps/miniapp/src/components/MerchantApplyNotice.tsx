import { View, Text } from '@tarojs/components';
import AppButton from './AppButton';
import { HOME_ROUTE_PATH } from '../config/routes';
import { useAuth } from '../services/auth-context';
import { safeRelaunch } from '../services/navigation';

/**
 * 无商户角色提示（AC-04）：明确说明需申请入驻，不展示任何商户工作台入口/菜单。
 */
export default function MerchantApplyNotice() {
  const auth = useAuth();
  const handleBackHome = () => {
    safeRelaunch(`/${HOME_ROUTE_PATH}`);
  };
  const handleLogout = async () => {
    await auth.signOut();
    safeRelaunch(`/${HOME_ROUTE_PATH}`);
  };

  return (
    <View className="merchant-apply" data-testid="merchant-apply-notice">
      <Text className="merchant-apply__eyebrow">商户工作台</Text>
      <Text className="merchant-apply__title">尚未开通商户角色，可申请入驻</Text>
      <Text className="merchant-apply__desc">
        当前账号（{auth.user?.nickname || '未命名用户'}）没有商户角色授权。如需使用商户工作台，请联系平台运营提交入驻申请，审核通过并授予 merchant_owner / merchant_staff 角色后再进入。
      </Text>
      <Text className="merchant-apply__hint">未获授权前，不展示商户工作台入口与菜单。</Text>
      <View className="merchant-apply__actions">
        <AppButton
          label="返回顾客端首页"
          variant="secondary"
          testId="merchant-apply-home"
          onClick={handleBackHome}
        />
        <AppButton
          label="退出登录"
          variant="text"
          testId="merchant-apply-logout"
          onClick={() => {
            void handleLogout();
          }}
        />
      </View>
    </View>
  );
}
