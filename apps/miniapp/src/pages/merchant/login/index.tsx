import { useCallback, useRef } from 'react';
import { View, Text, Navigator } from '@tarojs/components';
import { useRouter } from '@tarojs/taro';
import AppButton from '../../../components/AppButton';
import LoginPanel from '../../../components/LoginPanel';
import LogoutButton from '../../../components/LogoutButton';
import MerchantApplyNotice from '../../../components/MerchantApplyNotice';
import Notice from '../../../components/Notice';
import { resolvePostLoginDestination } from '../../../config/auth-flow';
import { resolveMerchantAccess, roleLabel } from '../../../config/roles';
import {
  HOME_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  MERCHANT_LOGIN_ROUTE_PATH,
  getRoute,
} from '../../../config/routes';
import type { LoginResponse } from '../../../services/auth';
import { useAuth } from '../../../services/auth-context';
import { safeRedirect } from '../../../services/navigation';
import './index.css';

const route = getRoute(MERCHANT_LOGIN_ROUTE_PATH);

/**
 * 商户登录（T08）：
 * - 未登录：账号密码 / Mock 授权 / 微信授权（经 ChannelAdapter）登录；
 * - 已登录且具备 merchant_owner / merchant_staff 授权：进入商户工作台（或回跳 redirect）；
 * - 已登录但无商户角色：展示「申请入驻」提示，不展示工作台入口/菜单。
 */
export default function MerchantLoginPage() {
  const auth = useAuth();
  const router = useRouter<{ redirect?: string }>();
  const redirectParam = router.params?.redirect;
  const redirectedRef = useRef(false);

  const handleLoginSuccess = useCallback(
    (result: LoginResponse) => {
      if (redirectedRef.current) {
        return;
      }
      const access = resolveMerchantAccess({
        roles: result.roles,
        merchant_context: result.merchant_context,
      });
      const destination = resolvePostLoginDestination({
        section: 'merchant',
        redirect: redirectParam,
        hasMerchantAccess: access.hasContext,
      });
      if (destination) {
        redirectedRef.current = true;
        safeRedirect(destination);
      }
    },
    [redirectParam],
  );

  const authenticated = auth.status === 'authenticated';

  return (
    <View className="merchant-login" data-testid="merchant-login-page">
      <Text className="merchant-login__eyebrow">商户工作台</Text>
      <Text className="merchant-login__title">{route.title}</Text>
      <Text className="merchant-login__desc">
        使用具备 merchant_owner / merchant_staff 授权的账号登录；未获授权的账号仅提示申请入驻，不展示商户工作台入口与菜单。
      </Text>

      {auth.status === 'checking' ? (
        <View className="merchant-login__card" data-testid="login-checking">
          <Text className="merchant-login__hint">正在校验登录状态…</Text>
        </View>
      ) : null}

      {auth.status === 'error' ? (
        <View className="merchant-login__card" data-testid="merchant-login-auth-error">
          <Notice
            variant="error"
            title="登录状态校验失败"
            message={auth.error?.message ?? '请稍后重试'}
            code={auth.error?.code}
          />
          <AppButton
            label="重试"
            variant="secondary"
            testId="merchant-login-auth-retry"
            onClick={() => {
              void auth.reload();
            }}
          />
        </View>
      ) : null}

      {auth.status === 'unauthenticated' ? (
        <View className="merchant-login__card">
          <LoginPanel section="merchant" onSuccess={handleLoginSuccess} />
        </View>
      ) : null}

      {authenticated && auth.hasMerchantAccess ? (
        <View className="merchant-login__card" data-testid="merchant-login-authenticated">
          <Text className="merchant-login__welcome">
            已登录商户账号：{auth.user?.nickname?.trim() || '未命名用户'}
          </Text>
          <Text className="merchant-login__hint">
            当前角色：{auth.merchantAccess.role ? roleLabel(auth.merchantAccess.role) : '—'} ·{' '}
            {auth.merchantAccess.merchantName || auth.merchantAccess.merchantId}
          </Text>
          <Navigator
            className="merchant-login__link"
            url={`/${MERCHANT_DASHBOARD_ROUTE_PATH}`}
            data-testid="merchant-login-enter-workbench"
          >
            进入商户工作台
          </Navigator>
          <LogoutButton />
        </View>
      ) : null}

      {authenticated && !auth.hasMerchantAccess ? <MerchantApplyNotice /> : null}

      <Navigator
        className="merchant-login__home-link"
        url={`/${HOME_ROUTE_PATH}`}
        data-testid="merchant-login-back-home"
      >
        返回顾客端首页
      </Navigator>
    </View>
  );
}
