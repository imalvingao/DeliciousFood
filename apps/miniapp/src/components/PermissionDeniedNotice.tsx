import { View, Text, Navigator } from '@tarojs/components';
import { MERCHANT_DASHBOARD_ROUTE_PATH, HOME_ROUTE_PATH, type MiniappRoute } from '../config/routes';
import { useAuth } from '../services/auth-context';

/** 已登录但无当前页面权限时的提示（不展示页面内容与无权限入口）。 */
export default function PermissionDeniedNotice({ route }: { route: MiniappRoute }) {
  const auth = useAuth();
  return (
    <View className="permission-denied" data-testid="permission-denied">
      <Text className="permission-denied__title">无权限访问「{route.title}」</Text>
      <Text className="permission-denied__desc">
        当前账号没有被授予访问该页面的权限，对应入口已隐藏。如需使用，请联系商户老板或平台运营调整角色授权。
      </Text>
      {auth.hasMerchantAccess ? (
        <Navigator
          className="permission-denied__link"
          url={`/${MERCHANT_DASHBOARD_ROUTE_PATH}`}
          data-testid="permission-denied-back-workbench"
        >
          返回商户工作台
        </Navigator>
      ) : null}
      <Navigator
        className="permission-denied__link"
        url={`/${HOME_ROUTE_PATH}`}
        data-testid="permission-denied-back-home"
      >
        返回顾客端首页
      </Navigator>
    </View>
  );
}
