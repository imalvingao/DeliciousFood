import { useCallback, useEffect, useRef, useState } from 'react';
import { View, Text, Navigator, Button } from '@tarojs/components';
import { useRouter } from '@tarojs/taro';
import { ApiError } from 'api-client';
import AppButton from '../../../components/AppButton';
import LoginPanel from '../../../components/LoginPanel';
import MerchantHome from '../../../components/MerchantHome';
import LogoutButton from '../../../components/LogoutButton';
import Notice from '../../../components/Notice';
import {
  formatFenAsYuan,
  resolveProductName,
  SAAS_DAY_FEE_FEN,
} from '../../../config/product';
import {
  customerRoutesFor,
  orderRoles,
  resolveMerchantAccess,
  roleLabel,
  type AccessContext,
} from '../../../config/roles';
import {
  CUSTOMER_PROFILE_ROUTE_PATH,
  HOME_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  MERCHANT_LOGIN_ROUTE_PATH,
  getRoute,
} from '../../../config/routes';
import { resolvePostLoginDestination, sanitizeRedirectPath } from '../../../config/auth-flow';
import { fetchHealth } from '../../../services/api';
import type { LoginResponse } from '../../../services/auth';
import { useAuth } from '../../../services/auth-context';
import { safeRedirect } from '../../../services/navigation';
import './index.css';

type HealthState =
  | { phase: 'loading' }
  | { phase: 'ok'; status: string }
  | { phase: 'error'; message: string };

const homeRoute = getRoute(HOME_ROUTE_PATH);
const merchantLoginRoute = getRoute(MERCHANT_LOGIN_ROUTE_PATH);

/**
 * 顾客端首页（T08/T12）：
 * - 展示产品名称与 SaaS 日费口径（6.60 元 / 有效营业日 = 660 分），并通过 api-client 调用 GET /healthz；
 * - 携带 share_token / merchant_id 进入时渲染商户专属主页（MerchantHome，T12）；
 * - 未登录：提供登录入口（账号密码 / Mock 授权 / 微信授权）与商户登录入口；
 * - 已登录：展示用户信息、顾客端入口、个人中心、退出登录；仅具备商户权限时展示商户工作台入口；
 *   无商户角色仅提示可申请入驻，不展示商户工作台入口。
 */
export default function CustomerHome() {
  const productName = resolveProductName(process.env.TARO_APP_PRODUCT_NAME);
  const auth = useAuth();
  const router = useRouter<{
    login?: string;
    redirect?: string;
    share_token?: string;
    token?: string;
    share?: string;
    merchant_id?: string;
    session_id?: string;
  }>();
  const loginParam = router.params?.login;
  const redirectParam = router.params?.redirect;
  const shareToken = (router.params?.share_token ?? router.params?.token ?? router.params?.share ?? '').trim() || undefined;
  const merchantIdParam = (router.params?.merchant_id ?? '').trim() || undefined;
  const sessionIdParam = (router.params?.session_id ?? '').trim() || undefined;
  const hasMerchantContext = Boolean(shareToken || merchantIdParam);
  const safeRedirectTarget = sanitizeRedirectPath(redirectParam);

  const [health, setHealth] = useState<HealthState>({ phase: 'loading' });
  const [showLogin, setShowLogin] = useState(loginParam === '1');
  const redirectedRef = useRef(false);

  const loadHealth = useCallback(async () => {
    setHealth({ phase: 'loading' });
    try {
      const data = await fetchHealth();
      setHealth({ phase: 'ok', status: data.status });
    } catch (error) {
      const message = error instanceof ApiError ? error.userMessage : '健康检查失败，请稍后重试';
      setHealth({ phase: 'error', message });
    }
  }, []);

  useEffect(() => {
    if (!hasMerchantContext) {
      void loadHealth();
    }
  }, [hasMerchantContext, loadHealth]);

  const redirectOnce = useCallback((url: string) => {
    if (redirectedRef.current) {
      return;
    }
    redirectedRef.current = true;
    safeRedirect(url);
  }, []);

  // 已登录用户直接访问带 redirect 的首页时，回跳白名单内的目标页
  useEffect(() => {
    if (auth.status === 'authenticated' && safeRedirectTarget) {
      redirectOnce(`/${safeRedirectTarget}`);
    }
  }, [auth.status, safeRedirectTarget, redirectOnce]);

  const handleLoginSuccess = useCallback(
    (result: LoginResponse) => {
      const access = resolveMerchantAccess({
        roles: result.roles,
        merchant_context: result.merchant_context,
      });
      const destination = resolvePostLoginDestination({
        section: 'customer',
        redirect: redirectParam,
        hasMerchantAccess: access.hasContext,
      });
      if (destination) {
        redirectOnce(destination);
      } else {
        setShowLogin(false);
      }
    },
    [redirectParam, redirectOnce],
  );

  const authenticated = auth.status === 'authenticated';
  const accessContext: AccessContext = {
    authenticated,
    roles: auth.roles,
    merchant_context: auth.merchantContext,
    permissions: auth.me?.permissions,
  };
  const navRoutes = authenticated ? customerRoutesFor(accessContext) : [];
  const nickname = auth.user?.nickname?.trim() || '未命名用户';
  const roleText = orderRoles(auth.roles).map(roleLabel).join(' / ') || '顾客';

  return (
    <View className={`home ${hasMerchantContext ? 'home--merchant' : ''}`} data-testid="customer-home">
      {!hasMerchantContext ? (
        <View className="home__hero">
          <View className="home__hero-mark">
            <Text>夜</Text>
          </View>
          <Text className="home__title">{productName}</Text>
          <Text className="home__subtitle">{homeRoute.description}</Text>
          <Text className="home__hint">
            商家端 SaaS 日费：{formatFenAsYuan(SAAS_DAY_FEE_FEN)} 元 / 有效营业日（
            {SAAS_DAY_FEE_FEN} 分）
          </Text>
        </View>
      ) : null}

      {hasMerchantContext ? (
        <MerchantHome
          shareToken={shareToken}
          merchantId={merchantIdParam}
          sessionId={sessionIdParam}
          showLogin={showLogin}
          onShowLogin={() => setShowLogin(true)}
          onLoginSuccess={handleLoginSuccess}
        />
      ) : null}

      {!hasMerchantContext && auth.status === 'checking' ? (
        <View className="home__card" data-testid="home-auth-checking">
          <Text className="home__status">正在校验登录状态…</Text>
        </View>
      ) : null}

      {!hasMerchantContext && auth.status === 'error' ? (
        <View className="home__card" data-testid="home-auth-error">
          <Notice
            variant="error"
            title="登录状态校验失败"
            message={auth.error?.message ?? '请稍后重试'}
            code={auth.error?.code}
          />
          <AppButton
            label="重试"
            variant="secondary"
            testId="home-auth-retry"
            onClick={() => {
              void auth.reload();
            }}
          />
        </View>
      ) : null}

      {!hasMerchantContext && !authenticated && auth.status !== 'checking' ? (
        <View className="home__card" data-testid="home-guest">
          {showLogin ? (
            <LoginPanel section="customer" onSuccess={handleLoginSuccess} />
          ) : (
            <View
              className="home__entry"
              data-testid="login-entry"
              onClick={() => setShowLogin(true)}
            >
              <Text className="home__entry-title">登录 / 注册</Text>
              <Text className="home__entry-desc">
                支持账号密码、Mock 授权与微信授权；登录后可预约、查看订单与个人中心。
              </Text>
            </View>
          )}
        </View>
      ) : null}

      {!hasMerchantContext && authenticated ? (
        <View className="home__card home__member" data-testid="home-member">
          <View className="home__member-head">
            <View className="home__avatar">
              <Text className="home__avatar-text">{nickname.slice(0, 1)}</Text>
            </View>
            <View className="home__member-info">
              <Text className="home__member-name">{nickname}</Text>
              <Text className="home__member-meta">{roleText}</Text>
              {auth.user?.phone_masked ? (
                <Text className="home__member-meta">{auth.user.phone_masked}</Text>
              ) : null}
            </View>
          </View>
          <View className="home__member-actions">
            <Navigator
              className="home__nav-item"
              url={`/${CUSTOMER_PROFILE_ROUTE_PATH}`}
              data-testid="home-profile-entry"
            >
              我的（个人中心）
            </Navigator>
            <LogoutButton />
          </View>
        </View>
      ) : null}

      {!hasMerchantContext && authenticated ? (
        <View className="home__nav" data-testid="home-customer-nav">
          <Text className="home__nav-title">顾客端</Text>
          {navRoutes.map((route) => (
            <Navigator
              key={route.path}
              className="home__nav-item"
              url={`/${route.path}`}
              data-testid={`home-nav-${route.path.split('/')[2]}`}
            >
              {route.title}（{route.description}）
            </Navigator>
          ))}
        </View>
      ) : null}

      {!hasMerchantContext ? (
        <>
          <View className="home__nav" data-testid="home-merchant-section">
            <Text className="home__nav-title">商户工作台</Text>
            {authenticated && auth.hasMerchantAccess ? (
              <Navigator
                className="home__nav-item"
                url={`/${MERCHANT_DASHBOARD_ROUTE_PATH}`}
                data-testid="home-merchant-workbench"
              >
                进入商户工作台（{auth.merchantAccess.merchantName || auth.merchantAccess.merchantId}）
              </Navigator>
            ) : null}
            {authenticated && !auth.hasMerchantAccess ? (
              <Text className="home__apply-hint" data-testid="home-merchant-apply">
                当前账号未开通商户角色；如需使用商户工作台，可申请入驻，经平台审核并授予 merchant_owner /
                merchant_staff 角色后开放入口。
              </Text>
            ) : null}
            {!authenticated && auth.status !== 'checking' ? (
              <Navigator
                className="home__nav-item"
                url={`/${merchantLoginRoute.path}`}
                data-testid="home-merchant-login"
              >
                {merchantLoginRoute.title}（{merchantLoginRoute.description}）
              </Navigator>
            ) : null}
          </View>

          <View className="home__card">
            <Text className="home__card-title">服务连通性（GET /healthz）</Text>
            {health.phase === 'loading' ? <Text className="home__status">检查中…</Text> : null}
            {health.phase === 'ok' ? (
              <Text className="home__status home__status--ok">服务正常：{health.status}</Text>
            ) : null}
            {health.phase === 'error' ? (
              <View className="home__error">
                <Text className="home__status home__status--error">{health.message}</Text>
                <Button
                  className="home__retry"
                  size="mini"
                  onClick={() => {
                    void loadHealth();
                  }}
                >
                  重试
                </Button>
              </View>
            ) : null}
          </View>
        </>
      ) : null}
    </View>
  );
}
