import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import Taro from '@tarojs/taro';
import { View, Text, Navigator } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import LogoutButton from '../../../components/LogoutButton';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import { isAssistantEnabled, type AiAssistantKey } from '../../../config/ai-assistant';
import {
  extractRedeemCodeFromScan,
  formatDateTime,
  formatMetricValue,
  formatYuan,
  merchantBookingStatusLabel,
} from '../../../config/merchant';
import {
  PERMISSION_LABELS,
  PERM_TRADE_REDEEM,
  merchantRoutesFor,
  roleLabel,
  type AccessContext,
} from '../../../config/roles';
import {
  HOME_ROUTE_PATH,
  MERCHANT_AI_BUSINESS_ROUTE_PATH,
  MERCHANT_AI_MATERIAL_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  buildRedeemConfirmPath,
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
import {
  confirmMerchantOrder,
  getMerchantDashboard,
  listMerchantOrders,
  type Booking,
  type MerchantDashboardResponse,
} from '../../../services/merchant-trade';
import { safeNavigate } from '../../../services/navigation';
import './index.css';

const route = getRoute(MERCHANT_DASHBOARD_ROUTE_PATH);

type DashboardPhase = 'loading' | 'ready' | 'unavailable' | 'error';

const AI_ENTRY_ASSISTANTS: Record<string, AiAssistantKey> = {
  [MERCHANT_AI_MATERIAL_ROUTE_PATH]: 'material',
  [MERCHANT_AI_BUSINESS_ROUTE_PATH]: 'business',
};

function todayLabel(): string {
  const now = new Date();
  const weekdays = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
  return `${now.getMonth() + 1}月${now.getDate()}日 ${weekdays[now.getDay()]}`;
}

function DashboardContent() {
  const auth = useAuth();
  const [phase, setPhase] = useState<DashboardPhase>('loading');
  const [dashboard, setDashboard] = useState<MerchantDashboardResponse | null>(null);
  const [dashboardError, setDashboardError] = useState<ApiErrorDisplay | null>(null);
  const [aiStatus, setAiStatus] = useState<AiStatusResponse | null>(null);
  const [paidOrders, setPaidOrders] = useState<Booking[]>([]);
  const [confirmedOrders, setConfirmedOrders] = useState<Booking[]>([]);
  const [ordersLoaded, setOrdersLoaded] = useState(false);
  const [confirmingId, setConfirmingId] = useState<string | null>(null);
  const [actionNotice, setActionNotice] = useState<{ variant: 'success' | 'error' | 'info'; title: string; message: string } | null>(null);
  const [scanning, setScanning] = useState(false);
  const confirmingRef = useRef(false);
  const scanningRef = useRef(false);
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

  const loadWorkbenchOrders = useCallback(async () => {
    try {
      const [paidPage, confirmedPage] = await Promise.all([
        listMerchantOrders({ status: 'paid', page: 1, page_size: 5 }),
        listMerchantOrders({ status: 'confirmed', page: 1, page_size: 5 }),
      ]);
      setPaidOrders(paidPage.items ?? []);
      setConfirmedOrders(confirmedPage.items ?? []);
      setOrdersLoaded(true);
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      // 工作台订单概览失败不阻断扫码、看板降级与功能入口。
      setOrdersLoaded(false);
    }
  }, [clearSession]);

  useEffect(() => {
    void loadWorkbenchOrders();
  }, [loadWorkbenchOrders]);

  const handleScan = useCallback(async () => {
    if (scanningRef.current) {
      return;
    }
    scanningRef.current = true;
    setScanning(true);
    setActionNotice(null);
    try {
      const result = await Taro.scanCode({ onlyFromCamera: false, scanType: ['qrCode'] });
      const code = extractRedeemCodeFromScan(result?.result ?? '');
      if (!code) {
        setActionNotice({
          variant: 'error',
          title: '未识别到有效核销码',
          message: '请重新扫描顾客出示的预约核销码，或使用下方手工输入备用入口。',
        });
        return;
      }
      safeNavigate(buildRedeemConfirmPath(code));
    } catch (caught) {
      const errMsg = String((caught as { errMsg?: string })?.errMsg ?? '');
      if (/cancel/i.test(errMsg)) {
        setActionNotice({ variant: 'info', title: '已取消扫码', message: '未发起核销，可重新扫码或手工输入。' });
      } else {
        setActionNotice({
          variant: 'error',
          title: '当前环境无法调用扫码',
          message: '请在微信小程序内使用扫码，或点击下方手工输入订单号 / 核销码备用入口。',
        });
      }
    } finally {
      scanningRef.current = false;
      setScanning(false);
    }
  }, []);

  const handleConfirmOrder = useCallback(
    async (order: Booking) => {
      if (confirmingRef.current) {
        return;
      }
      confirmingRef.current = true;
      setConfirmingId(order.id);
      setActionNotice(null);
      try {
        const updated = await confirmMerchantOrder(order.id);
        setPaidOrders((prev) => prev.filter((item) => item.id !== order.id));
        setConfirmedOrders((prev) => [updated, ...prev.filter((item) => item.id !== order.id)]);
        setActionNotice({
          variant: 'success',
          title: '已确认接单',
          message: `订单 ${updated.booking_no || order.booking_no} 状态已更新为${merchantBookingStatusLabel(updated.status)}，到店后仍需扫码并点击确认核销。`,
        });
      } catch (caught) {
        if (isSessionExpiredError(caught)) {
          clearSession();
          return;
        }
        const display = describeApiError(caught);
        setActionNotice({ variant: 'error', title: '确认接单失败', message: `${display.message}${display.code ? `（${display.code}）` : ''}` });
      } finally {
        confirmingRef.current = false;
        setConfirmingId(null);
      }
    },
    [clearSession],
  );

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
  const canRedeem = access.permissions.includes(PERM_TRADE_REDEEM);
  const paidDepositFen = useMemo(
    () => paidOrders.reduce((sum, item) => sum + (item.deposit_amount_fen ?? 0), 0),
    [paidOrders],
  );

  return (
    <View className="workbench" data-testid="merchant-workbench">
      <View className="workbench__hero">
        <View className="workbench__hero-top">
          <View className="workbench__brand">
            <Text className="workbench__brand-mark">夜</Text>
            <Text className="workbench__brand-text">夜焰 · 商户工作台</Text>
          </View>
          <Text className="workbench__status-chip">营业中</Text>
        </View>
        <Text className="workbench__eyebrow">老板工作台 · {todayLabel()}</Text>
        <Text className="workbench__title">{access.merchantName || route.title}</Text>
        <View className="workbench__identity">
          <Text className="workbench__meta workbench__meta--light" data-testid="workbench-merchant-id">
            商户 ID：{access.merchantId ?? '—'}
          </Text>
          <Text className="workbench__meta workbench__meta--light" data-testid="workbench-role">
            当前角色：{access.role ? roleLabel(access.role) : '—'}
            {auth.user?.nickname ? ` · ${auth.user.nickname}` : ''}
          </Text>
          <Text className="workbench__meta workbench__meta--light" data-testid="workbench-permissions">
            生效权限：{permissionText}
          </Text>
        </View>
      </View>

      <View className="workbench__body">
        {canRedeem ? (
          <View className="workbench__scan-panel" data-testid="dashboard-scan-panel">
            <View className="workbench__scan-head">
              <View>
                <Text className="workbench__section-kicker">到店核销</Text>
                <Text className="workbench__scan-title">顾客到店？先扫码核对订单</Text>
              </View>
              <Text className="workbench__scan-safety">仅查看，不会自动核销</Text>
            </View>
            <AppButton
              label={scanning ? '正在调起扫码…' : '扫码核销'}
              testId="dashboard-scan"
              disabled={scanning}
              onClick={() => void handleScan()}
            />
            <Navigator
              className="workbench__manual-link"
              url="/pages/merchant/redeem/index"
              data-testid="dashboard-manual-entry"
            >
              手工输入订单号 / 核销码 备用入口 ›
            </Navigator>
            {actionNotice ? (
              <Notice
                variant={actionNotice.variant}
                title={actionNotice.title}
                message={actionNotice.message}
                testId="dashboard-action-notice"
              />
            ) : null}
          </View>
        ) : actionNotice ? (
          <View className="workbench__notice-wrap">
            <Notice
              variant={actionNotice.variant}
              title={actionNotice.title}
              message={actionNotice.message}
              testId="dashboard-action-notice"
            />
          </View>
        ) : null}

        <View className="workbench__card" data-testid="dashboard-card">
          <View className="workbench__card-head">
            <Text className="workbench__nav-title">经营看板（/v1/merchant/dashboard）</Text>
            {phase === 'ready' && dashboard?.generated_at ? (
              <Text className="workbench__card-meta">生成时间：{formatDateTime(dashboard.generated_at)}</Text>
            ) : null}
          </View>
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
              <View className="workbench__metrics" data-testid="dashboard-metrics">
                {dashboard.metrics.map((metric) => (
                  <View key={metric.key} className="workbench__metric" data-testid={`metric-${metric.key}`}>
                    <Text className="workbench__metric-label">{metric.label || metric.key}</Text>
                    <Text className="workbench__metric-value">{formatMetricValue(metric)}</Text>
                    {typeof metric.delta_bp === 'number' ? (
                      <Text className="workbench__metric-delta">环比 {metric.delta_bp} bp</Text>
                    ) : null}
                  </View>
                ))}
                {dashboard.generated_at ? (
                  <Text className="workbench__metrics-time">数据生成时间：{formatDateTime(dashboard.generated_at)}</Text>
                ) : null}
              </View>
            )
          ) : null}
        </View>

        {ordersLoaded && paidOrders.length > 0 ? (
          <View className="workbench__card workbench__orders" data-testid="dashboard-paid-orders">
            <View className="workbench__card-head">
              <Text className="workbench__nav-title">待你确认 · {paidOrders.length} 单</Text>
              <Navigator
                className="workbench__card-link"
                url="/pages/merchant/orders/index"
                data-testid="dashboard-orders-link"
              >
                全部订单 ›
              </Navigator>
            </View>
            <Text className="workbench__orders-hint">
              顾客已支付订金，订单待接单。请核对后点击「确认接单」，不会自动确认或核销。
            </Text>
            {paidOrders.map((order) => (
              <View key={order.id} className="workbench__order" data-testid={`dashboard-paid-${order.id}`}>
                <View className="workbench__order-main">
                  <Text className="workbench__order-no">{order.booking_no}</Text>
                  <Text className="workbench__order-meta" data-testid={`dashboard-paid-${order.id}-meta`}>
                    {order.party_size} 人 · 合计 {formatYuan(order.items_amount_fen)} · 订金 {formatYuan(order.deposit_amount_fen)} · 到店余款{' '}
                    {formatYuan(order.payable_amount_fen)} · {merchantBookingStatusLabel(order.status)}
                  </Text>
                </View>
                <View className="workbench__order-actions">
                  <AppButton
                    label={confirmingId === order.id ? '确认中…' : '确认接单'}
                    variant="secondary"
                    testId={`dashboard-confirm-order-${order.id}`}
                    disabled={confirmingId !== null}
                    onClick={() => void handleConfirmOrder(order)}
                  />
                  <Navigator
                    className="workbench__order-link"
                    url={buildRedeemConfirmPath(order.booking_no)}
                    data-testid={`dashboard-redeem-link-${order.id}`}
                  >
                    核对并核销 ›
                  </Navigator>
                </View>
              </View>
            ))}
            <Text className="workbench__orders-foot" data-testid="dashboard-paid-deposit-total">
              待接单订金合计 {formatYuan(paidDepositFen)}（已付订金按 deposit_amount_fen 合计，到店余款以订单详情为准）
            </Text>
          </View>
        ) : null}

        {ordersLoaded && confirmedOrders.length > 0 ? (
          <View className="workbench__card workbench__orders" data-testid="dashboard-upcoming">
            <View className="workbench__card-head">
              <Text className="workbench__nav-title">今晚待到店 · {confirmedOrders.length} 单</Text>
              <Navigator className="workbench__card-link" url="/pages/merchant/orders/index">
                按时段查看 ›
              </Navigator>
            </View>
            {confirmedOrders.map((order) => (
              <View key={order.id} className="workbench__order" data-testid={`dashboard-upcoming-${order.id}`}>
                <View className="workbench__order-main">
                  <Text className="workbench__order-no">{order.booking_no}</Text>
                  <Text className="workbench__order-meta" data-testid={`dashboard-upcoming-${order.id}-meta`}>
                    {order.party_size} 人 · 合计 {formatYuan(order.items_amount_fen)} · 订金 {formatYuan(order.deposit_amount_fen)} · 到店余款{' '}
                    {formatYuan(order.payable_amount_fen)} · {merchantBookingStatusLabel(order.status)}
                  </Text>
                </View>
                <Navigator
                  className="workbench__order-link"
                  url={buildRedeemConfirmPath(order.booking_no)}
                  data-testid={`dashboard-upcoming-redeem-${order.id}`}
                >
                  扫码/核对核销 ›
                </Navigator>
              </View>
            ))}
          </View>
        ) : null}

        <View className="workbench__card" data-testid="workbench-nav">
          <Text className="workbench__nav-title">常用功能（仅展示已授权）</Text>
          <View className="workbench__grid">
            {navRoutes.map((item) => (
              <Navigator
                key={item.path}
                className="workbench__nav-item"
                url={`/${item.path}`}
                data-testid={`workbench-nav-${item.path.split('/')[2]}`}
              >
                <Text className="workbench__nav-icon">{item.title.slice(0, 1)}</Text>
                <Text className="workbench__nav-name">{item.title}</Text>
                <Text className="workbench__nav-desc">{item.description}</Text>
              </Navigator>
            ))}
          </View>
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
    </View>
  );
}

/**
 * 商户工作台首页（T08 角色分流落点 + T13 看板 + T21 AI 助手入口）：
 * - 展示商户上下文、角色与生效权限，并按权限过滤工作台入口（不展示无权限入口）；
 * - 接入 GET /v1/merchant/dashboard：CONTENT 指标卡片展示，501/FEATURE_DISABLED 时展示降级提示，不阻断工作台功能入口；
 * - 接入 GET /v1/ai/status：素材助手/经营助手开关关闭时隐藏对应入口；
 * - 扫码核销（先核对后确认）、手工输入备用入口与待接单/待到店订单来自真实接口，不伪造数据。
 */
export default function MerchantDashboardPage() {
  return (
    <RouteGuard route={route}>
      <DashboardContent />
    </RouteGuard>
  );
}
