import { useCallback, useEffect, useRef, useState } from 'react';
import { View, Text } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import {
  BOOKING_STATUS_LABELS,
  REFUND_STATUS_LABELS,
  formatDateTime,
  formatYuan,
  statusLabel,
} from '../../../config/merchant';
import { getRoute } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  getBookingDetail,
  listMerchantOrders,
  requestBookingRefund,
  type Booking,
  type BookingDetail,
  type RefundBookingResponse,
} from '../../../services/merchant-trade';
import './index.css';

const route = getRoute('pages/merchant/refunds/index');

const REFUND_FILTERS: Array<{ value: string; label: string }> = [
  { value: 'all', label: '全部订单' },
  { value: 'refundable', label: '可退款' },
  { value: 'refund_pending', label: '退款中' },
  { value: 'refunded', label: '已退款' },
];

function matchesFilter(order: Booking, filter: string): boolean {
  if (filter === 'all') return true;
  if (filter === 'refundable') return order.status === 'paid' || order.status === 'confirmed';
  if (filter === 'refund_pending') return order.status === 'refund_pending';
  if (filter === 'refunded') return order.status === 'refunded';
  return true;
}

function RefundsContent() {
  const auth = useAuth();
  const [orders, setOrders] = useState<Booking[]>([]);
  const [filter, setFilter] = useState('all');
  const [loading, setLoading] = useState(true);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [successMessage, setSuccessMessage] = useState('');
  const [amountInputs, setAmountInputs] = useState<Record<string, string>>({});
  const [reasonInputs, setReasonInputs] = useState<Record<string, string>>({});
  const [results, setResults] = useState<Record<string, RefundBookingResponse>>({});
  const [details, setDetails] = useState<Record<string, BookingDetail>>({});
  const idempotencyKeys = useRef<Record<string, string>>({});

  const handleFailure = useCallback(
    (caught: unknown) => {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      setError(describeApiError(caught));
    },
    [auth],
  );

  const loadOrders = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const page = await listMerchantOrders({ page: 1, page_size: 50 });
      setOrders(Array.isArray(page.items) ? page.items : []);
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setLoading(false);
    }
  }, [handleFailure]);

  useEffect(() => {
    void loadOrders();
  }, [loadOrders]);

  async function handleRefund(order: Booking) {
    if (busyAction) {
      return;
    }
    const amountRaw = (amountInputs[order.id] ?? '').trim();
    let amountFen: number | undefined;
    if (amountRaw) {
      const amountYuan = Number(amountRaw);
      if (!Number.isFinite(amountYuan) || amountYuan <= 0) {
        setError({ code: 'VALIDATION_FAILED', message: '退款金额必须为大于 0 的数字', fieldErrors: [] });
        return;
      }
      amountFen = Math.round(amountYuan * 100);
    }
    const reason = (reasonInputs[order.id] ?? '').trim();
    const key =
      idempotencyKeys.current[order.id] ??
      `miniapp-refund-${order.id}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    idempotencyKeys.current[order.id] = key;
    setBusyAction(`refund-${order.id}`);
    setError(null);
    setSuccessMessage('');
    try {
      const response = await requestBookingRefund(
        order.id,
        {
          ...(typeof amountFen === 'number' ? { amount_fen: amountFen } : {}),
          ...(reason ? { reason } : {}),
          idempotency_key: key,
        },
        key,
      );
      setOrders((prev) =>
        prev.map((item) => (item.id === response.booking.id ? { ...item, ...response.booking } : item)),
      );
      setResults((prev) => ({ ...prev, [order.id]: response }));
      setAmountInputs((prev) => ({ ...prev, [order.id]: '' }));
      setReasonInputs((prev) => ({ ...prev, [order.id]: '' }));
      delete idempotencyKeys.current[order.id];
      setSuccessMessage(
        `退款申请已提交：订单 ${response.booking.booking_no}，退款单 ${response.refund.id}，金额 ${formatYuan(
          response.refund.amount_fen,
        )}，状态 ${statusLabel(REFUND_STATUS_LABELS, response.refund.status)}`,
      );
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setBusyAction(null);
    }
  }

  async function handleLoadHistory(order: Booking) {
    if (busyAction) {
      return;
    }
    setBusyAction(`history-${order.id}`);
    setError(null);
    try {
      const detail = await getBookingDetail(order.id);
      setDetails((prev) => ({ ...prev, [order.id]: detail }));
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setBusyAction(null);
    }
  }

  const visibleOrders = orders.filter((order) => matchesFilter(order, filter));

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-refunds-page"
      description="退款申请与处理：未核销已支付订单可由商户老板发起全额/部分退款（幂等保护）；已核销订单仅平台管理员可退款。"
    >
      <View className="merchant-card" data-testid="refund-policy-card">
        <Text className="merchant-card__title">退款规则提示</Text>
        <Text className="merchant-card__hint">
          商户取消订单或变更地点时系统会对有效订单批量发起全额退款；已核销订单仅平台管理员可退款；提交退款时使用幂等键避免重复退款。
        </Text>
      </View>

      {error ? (
        <Notice
          variant="error"
          title="退款操作未完成"
          message={error.message}
          code={error.code}
          testId="refund-error"
        />
      ) : null}
      {successMessage ? (
        <Notice
          variant="success"
          title="退款申请已提交"
          message={successMessage}
          testId="refund-success"
        />
      ) : null}

      <View className="merchant-card" data-testid="refunds-list-card">
        <Text className="merchant-card__title">订单与退款处理</Text>
        <View className="merchant-actions" data-testid="refund-filters">
          {REFUND_FILTERS.map((item) => (
            <AppButton
              key={item.value}
              label={item.label}
              variant={filter === item.value ? 'primary' : 'secondary'}
              testId={`refund-filter-${item.value}`}
              onClick={() => setFilter(item.value)}
            />
          ))}
        </View>
        {loading ? (
          <Text className="merchant-status" data-testid="refunds-loading">
            加载订单中…
          </Text>
        ) : visibleOrders.length === 0 ? (
          <Text className="merchant-status" data-testid="refunds-empty">
            暂无符合条件的订单
          </Text>
        ) : (
          <View data-testid="refunds-list">
            {visibleOrders.map((order) => {
              const result = results[order.id];
              const detail = details[order.id];
              return (
                <View key={order.id} className="merchant-row" data-testid={`refund-order-${order.id}`}>
                  <Text className="merchant-row__title">
                    {order.booking_no} · {statusLabel(BOOKING_STATUS_LABELS, order.status)}
                  </Text>
                  <Text className="merchant-row__desc">
                    应付 {formatYuan(order.payable_amount_fen)} · 定金 {formatYuan(order.deposit_amount_fen)} ·
                    已退 {formatYuan(order.refunded_amount_fen ?? 0)} · 人数 {order.party_size}
                  </Text>
                  <Text className="merchant-row__desc">
                    场次 {order.session_id} · 联系人 {order.contact_name || '—'} {order.contact_phone || ''}
                  </Text>
                  {order.status === 'redeemed' ? (
                    <Text className="merchant-badge merchant-badge--warn" data-testid="refund-redeemed-hint">
                      已核销订单仅平台管理员可退款
                    </Text>
                  ) : null}
                  <FieldInput
                    label={`退款金额(元) ${order.booking_no}`}
                    value={amountInputs[order.id] ?? ''}
                    onChange={(value) => setAmountInputs((prev) => ({ ...prev, [order.id]: value }))}
                    placeholder="留空表示全额退款"
                    testId={`refund-amount-${order.id}`}
                  />
                  <FieldInput
                    label={`退款原因 ${order.booking_no}`}
                    value={reasonInputs[order.id] ?? ''}
                    onChange={(value) => setReasonInputs((prev) => ({ ...prev, [order.id]: value }))}
                    placeholder="选填，如：顾客申请 / 商户原因"
                    testId={`refund-reason-${order.id}`}
                  />
                  <View className="merchant-actions">
                    <AppButton
                      label="提交退款"
                      variant="danger"
                      testId={`refund-submit-${order.id}`}
                      disabled={Boolean(busyAction)}
                      onClick={() => void handleRefund(order)}
                    />
                    <AppButton
                      label="查看退款记录"
                      variant="secondary"
                      testId={`refund-history-${order.id}`}
                      disabled={Boolean(busyAction)}
                      onClick={() => void handleLoadHistory(order)}
                    />
                  </View>
                  {result ? (
                    <Notice
                      variant="info"
                      title="退款申请已受理"
                      message={`退款单 ${result.refund.id} · ${formatYuan(result.refund.amount_fen)} · 状态 ${statusLabel(
                        REFUND_STATUS_LABELS,
                        result.refund.status,
                      )} · 订单状态 ${statusLabel(BOOKING_STATUS_LABELS, result.booking.status)}`}
                      testId={`refund-result-${order.id}`}
                    />
                  ) : null}
                  {detail ? (
                    <View data-testid={`refund-history-panel-${order.id}`}>
                      <Text className="merchant-row__desc">退款记录：</Text>
                      {detail.refunds && detail.refunds.length > 0 ? (
                        detail.refunds.map((refund) => (
                          <Text
                            key={refund.id}
                            className="merchant-row__desc"
                            data-testid={`refund-record-${refund.id}`}
                          >
                            {refund.id} · {formatYuan(refund.amount_fen)} ·{' '}
                            {statusLabel(REFUND_STATUS_LABELS, refund.status)}
                            {refund.reason ? ` · ${refund.reason}` : ''}
                            {refund.refunded_at ? ` · 完成时间 ${formatDateTime(refund.refunded_at)}` : ''}
                          </Text>
                        ))
                      ) : (
                        <Text className="merchant-row__desc" data-testid={`refund-history-empty-${order.id}`}>
                          暂无退款记录
                        </Text>
                      )}
                    </View>
                  ) : null}
                </View>
              );
            })}
          </View>
        )}
      </View>
    </MerchantPageShell>
  );
}

/**
 * 退款处理（T13 / AC-15）：商户老板可按订单发起全额/部分退款（幂等键 + Idempotency-Key 头），
 * 查看退款记录；已核销订单由服务端返回 403 并提示仅平台管理员可退款。
 */
export default function MerchantRefundsPage() {
  return (
    <RouteGuard route={route}>
      <RefundsContent />
    </RouteGuard>
  );
}
