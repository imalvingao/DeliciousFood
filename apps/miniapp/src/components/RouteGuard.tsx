import { useEffect, type ReactNode } from 'react';
import { View, Text, Navigator } from '@tarojs/components';
import AppButton from './AppButton';
import MerchantApplyNotice from './MerchantApplyNotice';
import Notice from './Notice';
import PermissionDeniedNotice from './PermissionDeniedNotice';
import { buildLoginUrlForPath, evaluateRouteAccess, type AccessContext } from '../config/roles';
import { HOME_ROUTE_PATH, type MiniappRoute } from '../config/routes';
import { useAuth } from '../services/auth-context';
import { safeRedirect, safeRelaunch } from '../services/navigation';
import './RouteGuard.css';

interface RouteGuardProps {
  route: MiniappRoute;
  children: ReactNode;
  /** 未登录回跳的完整入口路径（可含受控 query，如核销确认页的 code） */
  entryPath?: string;
}

/**
 * 受保护页面守卫（T08 / AC-04）：
 * - 校验登录态中：展示加载态；
 * - 未登录：跳转登录入口（顾客端 → 首页登录面板；商户端 → 商户登录页）并带 redirect 回跳参数；
 * - 无商户角色：展示「申请入驻」提示，不渲染页面内容；
 * - 商户页面无对应权限：展示无权限提示，不渲染页面内容。
 */
export default function RouteGuard({ route, children, entryPath }: RouteGuardProps) {
  const auth = useAuth();
  const context: AccessContext = {
    authenticated: auth.status === 'authenticated',
    roles: auth.roles,
    merchant_context: auth.merchantContext,
    permissions: auth.me?.permissions,
  };
  const decision = evaluateRouteAccess(route.path, context);
  const loginUrl =
    decision.status === 'login-required'
      ? buildLoginUrlForPath(entryPath || route.path)
      : decision.loginUrl;

  useEffect(() => {
    if (auth.status === 'unauthenticated' && decision.status === 'login-required' && loginUrl) {
      safeRedirect(loginUrl);
    }
  }, [auth.status, decision.status, loginUrl]);

  if (auth.status === 'checking') {
    return (
      <View className="route-guard" data-testid="auth-checking">
        <Text className="route-guard__text">正在校验登录状态…</Text>
      </View>
    );
  }

  if (auth.status === 'error') {
    return (
      <View className="route-guard" data-testid="auth-error">
        <Notice
          variant="error"
          title="登录状态校验失败"
          message={auth.error?.message ?? '请稍后重试'}
          code={auth.error?.code}
        />
        <AppButton
          label="重试"
          testId="auth-retry"
          onClick={() => {
            void auth.reload();
          }}
        />
      </View>
    );
  }

  if (decision.status === 'login-required') {
    const target = loginUrl ?? `/${HOME_ROUTE_PATH}`;
    return (
      <View className="route-guard" data-testid="login-required">
        <Text className="route-guard__text">未登录，正在前往登录…</Text>
        <Navigator className="route-guard__link" url={target} data-testid="login-required-link">
          前往登录
        </Navigator>
      </View>
    );
  }

  if (decision.status === 'merchant-apply') {
    return <MerchantApplyNotice />;
  }

  if (decision.status === 'merchant-context-missing') {
    return (
      <View className="route-guard" data-testid="merchant-context-missing">
        <Notice
          variant="warning"
          title="商户信息待完善"
          message="当前账号已具备商户角色，但缺少商户工作台上下文（商户信息或授权关系不完整）。请联系平台运营核对商户与角色授权后再试。"
        />
        <AppButton
          label="返回顾客端首页"
          variant="secondary"
          testId="merchant-context-back"
          onClick={() => safeRelaunch(`/${HOME_ROUTE_PATH}`)}
        />
      </View>
    );
  }

  if (decision.status === 'forbidden') {
    return <PermissionDeniedNotice route={route} />;
  }

  return <>{children}</>;
}
