import { useCallback, useEffect, useState } from 'react';
import { View, Text, Navigator } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import LogoutButton from '../../../components/LogoutButton';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import { isAssistantEnabled, type AiAssistantKey } from '../../../config/ai-assistant';
import { formatDateTime, formatMetricValue } from '../../../config/merchant';
import {
  PERMISSION_LABELS,
  merchantRoutesFor,
  roleLabel,
  type AccessContext,
} from '../../../config/roles';
import {
  HOME_ROUTE_PATH,
  MERCHANT_AI_BUSINESS_ROUTE_PATH,
  MERCHANT_AI_MATERIAL_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  getRoute,
} from '../../../config/routes';
import { getAiStatus, type AiStatusResponse } from '../../../services/ai-assistant';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isFeatureUnavailableError,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import { getMerchantDashboard, type MerchantDashboardResponse } from '../../../services/merchant-trade';
import './index.css';

const route = getRoute(MERCHANT_DASHBOARD_ROUTE_PATH);

type DashboardPhase = 'loading' | 'ready' | 'unavailable' | 'error';

const AI_ENTRY_ASSISTANTS: Record<string, AiAssistantKey> = {
  [MERCHANT_AI_MATERIAL_ROUTE_PATH]: 'material',
  [MERCHANT_AI_BUSINESS_ROUTE_PATH]: 'business',
};

function DashboardContent() {
  const auth = useAuth();
  const [phase, setPhase] = useState<DashboardPhase>('loading');
  const [dashboard, setDashboard] = useState<MerchantDashboardResponse | null>(null);
  const [dashboardError, setDashboardError] = useState<ApiErrorDisplay | null>(null);
  const [aiStatus, setAiStatus] = useState<AiStatusResponse | null>(null);
  const clearSession = auth.clearSession;

  const loadDashboard = useCallback(async () => {
    setPhase('loading');
    setDashboardError(null);
    try {
      const data = await getMerchantDashboard();
      setDashboard(data);
      setPhase('ready');
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      const display = describeApiError(caught);
      setDashboardError(display);
      setPhase(isFeatureUnavailableError(caught) ? 'unavailable' : 'error');
    }
  }, [auth]);

  useEffect(() => {
    void loadDashboard();
  }, [loadDashboard]);

  const loadAiStatus = useCallback(async () => {
    try {
      const status = await getAiStatus();
      setAiStatus(status);
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      // 状态接口异常时隐藏 AI 入口（安全降级），不影响工作台其他功能。
      setAiStatus(null);
    }
  }, [clearSession]);

  useEffect(() => {
    void loadAiStatus();
  }, [loadAiStatus]);

  const context: AccessContext = {
    authenticated: true,
    roles: auth.roles,
    merchant_context: auth.merchantContext,
    permissions: auth.me?.permissions,
  };
  const navRoutes = merchantRoutesFor(context).filter((item) => {
    if (item.path === MERCHANT_DASHBOARD_ROUTE_PATH) {
      return false;
    }
    const assistant = AI_ENTRY_ASSISTANTS[item.path];
    if (assistant) {
      // 功能开关关闭（或状态未知/加载失败）时隐藏 AI 助手入口。
      return isAssistantEnabled(aiStatus, assistant);
    }
    return true;
  });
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

      <View className="workbench__nav" data-testid="dashboard-card">
        <Text className="workbench__nav-title">经营看板（/v1/merchant/dashboard）</Text>
        {phase === 'loading' ? (
          <Text className="workbench__meta" data-testid="dashboard-loading">
            看板数据加载中…
          </Text>
        ) : null}
        {phase === 'unavailable' && dashboardError ? (
          <Notice
            variant="info"
            title="经营看板数据暂未开放"
            message={`${dashboardError.message} 场次与入口功能不受影响，待看板接口开放后自动展示。`}
            code={dashboardError.code}
            testId="dashboard-unavailable-notice"
          />
        ) : null}
        {phase === 'error' && dashboardError ? (
          <View className="workbench__dashboard-error" data-testid="dashboard-error">
            <Notice
              variant="error"
              title="看板数据加载失败"
              message={dashboardError.message}
              code={dashboardError.code}
            />
            <AppButton
              label="重试"
              variant="secondary"
              testId="dashboard-retry"
              onClick={() => void loadDashboard()}
            />
          </View>
        ) : null}
        {phase === 'ready' && dashboard ? (
          dashboard.metrics.length === 0 ? (
            <Text className="workbench__meta" data-testid="dashboard-empty">
              暂无看板指标数据
            </Text>
          ) : (
            <View data-testid="dashboard-metrics">
              {dashboard.metrics.map((metric) => (
                <View key={metric.key} className="workbench__metric" data-testid={`metric-${metric.key}`}>
                  <Text className="workbench__metric-label">{metric.label || metric.key}</Text>
                  <Text className="workbench__metric-value">{formatMetricValue(metric)}</Text>
                  {typeof metric.delta_bp === 'number' ? (
                    <Text className="workbench__meta">环比 {metric.delta_bp} bp</Text>
                  ) : null}
                </View>
              ))}
              {dashboard.generated_at ? (
                <Text className="workbench__meta">生成时间：{formatDateTime(dashboard.generated_at)}</Text>
              ) : null}
            </View>
          )
        ) : null}
      </View>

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
 * 商户工作台首页（T08 角色分流落点 + T13 看板 + T21 AI 助手入口）：
 * - 展示商户上下文、角色与生效权限，并按权限过滤工作台入口（不展示无权限入口）；
 * - 接入 GET /v1/merchant/dashboard：CONTENT 指标卡片展示，501/FEATURE_DISABLED 时展示降级提示，不阻断工作台功能入口；
 * - 接入 GET /v1/ai/status：素材助手/经营助手开关关闭时隐藏对应入口。
 */
export default function MerchantDashboardPage() {
  return (
    <RouteGuard route={route}>
      <DashboardContent />
    </RouteGuard>
  );
}
