import { useCallback, useEffect, useRef, useState } from 'react';
import { View, Text, Navigator } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import {
  REDEEM_CODE_MAX_LENGTH,
  REFUND_STATUS_LABELS,
  SLOT_STATUS_LABELS,
  buildRedeemRequest,
  formatDateTime,
  formatYuan,
  merchantBookingStatusLabel,
  statusLabel,
  sumSlotPartyCount,
} from '../../../config/merchant';
import { buildRedeemConfirmPath, getRoute } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isApiErrorCode,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  cancelBooking,
  confirmMerchantOrder,
  getBookingDetail,
  getPrepSummary,
  listMerchantOrders,
  listSessions,
  listTimeSlots,
  redeemMerchant,
  updateTimeSlots,
  type Booking,
  type BookingDetail,
  type BusinessSession,
  type PrepSummary,
  type RedeemBookingResponse,
  type TimeSlot,
} from '../../../services/merchant-trade';
import './index.css';

const route = getRoute('pages/merchant/orders/index');

const STATUS_FILTERS: Array<{ value: string; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'pending_payment', label: '待支付' },
  { value: 'paid', label: '已支付' },
  { value: 'confirmed', label: '已确认' },
  { value: 'redeemed', label: '已核销' },
  { value: 'refund_pending', label: '退款中' },
  { value: 'refunded', label: '已退款' },
  { value: 'cancelled', label: '已取消' },
];

function OrdersContent() {
  const auth = useAuth();
  const [orders, setOrders] = useState<Booking[]>([]);
  const [totalOrders, setTotalOrders] = useState(0);
  const [statusFilter, setStatusFilter] = useState('all');
  const [sessions, setSessions] = useState<BusinessSession[]>([]);
  const [selectedSessionId, setSelectedSessionId] = useState('');
  const [slots, setSlots] = useState<TimeSlot[]>([]);
  const [slotCapacities, setSlotCapacities] = useState<Record<string, string>>({});
  const [prep, setPrep] = useState<PrepSummary | null>(null);
  const [opsLoading, setOpsLoading] = useState(false);
  const opsRequestRef = useRef(0);
  const [details, setDetails] = useState<Record<string, BookingDetail>>({});
  const [loadingOrders, setLoadingOrders] = useState(true);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [actionSuccess, setActionSuccess] = useState('');

  const [redeemCode, setRedeemCode] = useState('');
  const [redeemResult, setRedeemResult] = useState<RedeemBookingResponse | null>(null);
  const [redeemDuplicate, setRedeemDuplicate] = useState<ApiErrorDisplay | null>(null);
  const [redeemError, setRedeemError] = useState<ApiErrorDisplay | null>(null);
  const [redeemConcurrency, setRedeemConcurrency] = useState('');
  const [redeemPaidGuidance, setRedeemPaidGuidance] = useState<string | null>(null);
  const redeemBusyRef = useRef(false);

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

  const loadOrders = useCallback(
    async (filter: string) => {
      setLoadingOrders(true);
      setError(null);
      try {
        const page = await listMerchantOrders({
          page: 1,
          page_size: 50,
          status: filter === 'all' ? undefined : filter,
        });
        setOrders(Array.isArray(page.items) ? page.items : []);
        setTotalOrders(typeof page.total === 'number' ? page.total : 0);
      } catch (caught) {
        handleFailure(caught);
      } finally {
        setLoadingOrders(false);
      }
    },
    [handleFailure],
  );

  const loadSessionOps = useCallback(
    async (sessionId: string) => {
      opsRequestRef.current += 1;
      const requestId = opsRequestRef.current;
      setOpsLoading(true);
      try {
        const [slotRows, prepData] = await Promise.all([listTimeSlots(sessionId), getPrepSummary(sessionId)]);
        if (requestId !== opsRequestRef.current) {
          return;
        }
        setSlots(Array.isArray(slotRows) ? slotRows : []);
        const capacityMap: Record<string, string> = {};
        for (const slot of Array.isArray(slotRows) ? slotRows : []) {
          capacityMap[slot.id] = String(slot.capacity);
        }
        setSlotCapacities(capacityMap);
        setPrep(prepData);
      } catch (caught) {
        if (requestId !== opsRequestRef.current) {
          return;
        }
        handleFailure(caught);
      } finally {
        if (requestId === opsRequestRef.current) {
          setOpsLoading(false);
        }
      }
    },
    [handleFailure],
  );

  const loadSessions = useCallback(async () => {
    try {
      const page = await listSessions({ page: 1, page_size: 100 });
      const list = Array.isArray(page.items) ? page.items : [];
      setSessions(list);
      if (list.length > 0) {
        const firstId = list[0].id;
        setSelectedSessionId(firstId);
        await loadSessionOps(firstId);
      }
    } catch (caught) {
      handleFailure(caught);
    }
  }, [handleFailure, loadSessionOps]);

  useEffect(() => {
    void loadSessions();
  }, [loadSessions]);

  useEffect(() => {
    void loadOrders(statusFilter);
  }, [loadOrders, statusFilter]);

  async function selectSession(sessionId: string) {
    setSelectedSessionId(sessionId);
    setPrep(null);
    setSlots([]);
    setSlotCapacities({});
    setError(null);
    await loadSessionOps(sessionId);
  }

  async function perform(actionKey: string, fn: () => Promise<void>) {
    if (busyAction) {
      return;
    }
    setBusyAction(actionKey);
    setError(null);
    setActionSuccess('');
    try {
      await fn();
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setBusyAction(null);
    }
  }

  const handleConfirmOrder = (order: Booking) =>
    perform(`confirm-${order.id}`, async () => {
      const updated = await confirmMerchantOrder(order.id);
      setOrders((prev) => prev.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)));
      setActionSuccess(`订单 ${updated.booking_no} 已接单确认`);
    });

  const handleCancelOrder = (order: Booking) =>
    perform(`cancel-${order.id}`, async () => {
      const response = await cancelBooking(order.id, { reason: '商户取消订单' });
      setOrders((prev) =>
        prev.map((item) => (item.id === response.booking.id ? { ...item, ...response.booking } : item)),
      );
      setActionSuccess(
        response.refund
          ? `订单 ${response.booking.booking_no} 已取消，已发起退款（${statusLabel(
              REFUND_STATUS_LABELS,
              response.refund.status,
            )}，${formatYuan(response.refund.amount_fen)}）`
          : `订单 ${response.booking.booking_no} 已取消`,
      );
    });

  const handleLoadDetail = (order: Booking) =>
    perform(`detail-${order.id}`, async () => {
      const detail = await getBookingDetail(order.id);
      setDetails((prev) => ({ ...prev, [order.id]: detail }));
    });

  const handleSaveSlotCapacity = (slot: TimeSlot) =>
    perform(`slot-${slot.id}`, async () => {
      const raw = slotCapacities[slot.id] ?? String(slot.capacity);
      const capacity = Number.parseInt(raw, 10);
      if (!Number.isFinite(capacity) || capacity < 0) {
        setError({ code: 'VALIDATION_FAILED', message: '时段容量需为不小于 0 的整数', fieldErrors: [] });
        return;
      }
      const updated = await updateTimeSlots([{ id: slot.id, capacity }]);
      setSlots((prev) => prev.map((row) => updated.find((item) => item.id === row.id) ?? row));
      setActionSuccess('时段容量已更新');
    });

  const handleToggleSlot = (slot: TimeSlot) =>
    perform(`slot-status-${slot.id}`, async () => {
      const nextStatus = slot.status === 'closed' ? 'active' : 'closed';
      const updated = await updateTimeSlots([{ id: slot.id, status: nextStatus }]);
      setSlots((prev) => prev.map((row) => updated.find((item) => item.id === row.id) ?? row));
      setActionSuccess(nextStatus === 'closed' ? '时段已关闭' : '时段已开放');
    });

  async function handleRedeem() {
    const value = redeemCode.trim();
    if (!value) {
      setRedeemError({ code: 'VALIDATION_FAILED', message: '请输入核销码或订单号', fieldErrors: [] });
      return;
    }
    if (redeemBusyRef.current) {
      setRedeemConcurrency('正在核销，请勿重复提交');
      return;
    }
    redeemBusyRef.current = true;
    setRedeemError(null);
    setRedeemDuplicate(null);
    setRedeemConcurrency('');
    setRedeemPaidGuidance(null);
    setRedeemResult(null);
    setError(null);
    try {
      const data = await redeemMerchant(buildRedeemRequest(value));
      setRedeemResult(data);
      setOrders((prev) =>
        prev.map((item) => (item.id === data.booking.id ? { ...item, ...data.booking } : item)),
      );
      setActionSuccess('');
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      const display = describeApiError(caught);
      if (display.message.includes('待接单') || display.message.includes('确认接单')) {
        setRedeemPaidGuidance(value);
        setRedeemError({
          ...display,
          message: '该订单已支付但尚未确认接单，系统不会自动确认。请前往「订单核销确认」页核对订单后，再点击确认核销。',
        });
        return;
      }
      if (
        isApiErrorCode(caught, 'ALREADY_REDEEMED') ||
        (caught as { status?: number })?.status === 409 ||
        display.message.includes('已核销')
      ) {
        setRedeemDuplicate({ ...display, code: display.code || 'ALREADY_REDEEMED' });
        return;
      }
      setRedeemError(display);
    } finally {
      redeemBusyRef.current = false;
    }
  }

  const slotSession = sessions.find((item) => item.id === selectedSessionId);

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-orders-page"
      description="订单列表与接单确认/取消、订单详情、备菜汇总、时段容量与核销快捷入口。"
    >
      {error ? (
        <Notice
          variant="error"
          title="操作未完成"
          message={error.message}
          code={error.code}
          testId="orders-error"
        />
      ) : null}
      {actionSuccess ? (
        <Notice variant="success" title="操作成功" message={actionSuccess} testId="orders-success" />
      ) : null}

      <View className="merchant-card" data-testid="orders-quick-redeem">
        <Text className="merchant-card__title">快速核销</Text>
        <Text className="merchant-card__hint">输入顾客订单号（staff_confirm）或核销凭证（redeem_token）完成核销；待接单订单需先进入核销确认页核对并确认，不会自动核销。</Text>
        <FieldInput
          label="核销码或订单号"
          value={redeemCode}
          onChange={setRedeemCode}
          placeholder="输入 booking_no 或 redeem_token"
          testId="redeem-code-input"
          maxLength={REDEEM_CODE_MAX_LENGTH}
        />
        <View className="merchant-actions">
          <AppButton
            label="核销"
            testId="redeem-submit"
            onClick={() => void handleRedeem()}
          />
        </View>
        {redeemConcurrency ? (
          <Notice
            variant="warning"
            title="请勿重复提交"
            message={redeemConcurrency}
            testId="orders-redeem-concurrency"
          />
        ) : null}
        {redeemResult ? (
          <Notice
            variant="success"
            title="核销成功"
            message={`订单 ${redeemResult.booking.booking_no} 已核销`}
            testId="orders-redeem-success"
          />
        ) : null}
        {redeemDuplicate ? (
          <Notice
            variant="warning"
            title="该订单已核销"
            message={redeemDuplicate.message}
            code={redeemDuplicate.code || 'ALREADY_REDEEMED'}
            testId="orders-redeem-duplicate"
          />
        ) : null}
        {redeemError ? (
          <Notice
            variant="error"
            title="核销失败"
            message={redeemError.message}
            code={redeemError.code}
            testId="orders-redeem-error"
          />
        ) : null}
        {redeemPaidGuidance ? (
          <Navigator
            className="orders__guidance-link"
            url={buildRedeemConfirmPath(redeemPaidGuidance)}
            data-testid="orders-redeem-confirm-link"
          >
            前往订单核销确认页，核对后确认核销 ›
          </Navigator>
        ) : null}
      </View>

      <View className="merchant-card" data-testid="orders-list-card">
        <Text className="merchant-card__title">订单列表（共 {totalOrders} 笔）</Text>
        <View className="merchant-actions" data-testid="order-filters">
          {STATUS_FILTERS.map((filter) => (
            <AppButton
              key={filter.value}
              label={filter.label}
              variant={statusFilter === filter.value ? 'primary' : 'secondary'}
              testId={`order-filter-${filter.value}`}
              disabled={Boolean(busyAction)}
              onClick={() => setStatusFilter(filter.value)}
            />
          ))}
        </View>
        {loadingOrders ? (
          <Text className="merchant-status" data-testid="orders-loading">
            加载订单中…
          </Text>
        ) : orders.length === 0 ? (
          <Text className="merchant-status" data-testid="orders-empty">
            暂无符合条件的订单
          </Text>
        ) : (
          <View data-testid="orders-list">
            {orders.map((order) => {
              const detail = details[order.id];
              const canConfirm = order.status === 'paid';
              const canCancel =
                order.status === 'pending_payment' ||
                order.status === 'paid' ||
                order.status === 'confirmed';
              return (
                <View key={order.id} className="merchant-row" data-testid={`order-${order.id}`}>
                  <View className="orders__item-head">
                    <Text className="merchant-row__title">
                      {order.booking_no} · {merchantBookingStatusLabel(order.status)}
                    </Text>
                    {order.status === 'paid' ? (
                      <Text className="merchant-badge merchant-badge--warn">待接单</Text>
                    ) : null}
                  </View>
                  <Text className="merchant-row__desc">
                    人数 {order.party_size} · 联系人 {order.contact_name || '—'} {order.contact_phone || ''}
                  </Text>
                  <Text className="merchant-row__desc">
                    应付 {formatYuan(order.payable_amount_fen)} · 定金 {formatYuan(order.deposit_amount_fen)} ·
                    已退 {formatYuan(order.refunded_amount_fen ?? 0)}
                    {order.paid_at ? ` · 支付时间 ${formatDateTime(order.paid_at)}` : ''}
                    {order.redeemed_at ? ` · 核销时间 ${formatDateTime(order.redeemed_at)}` : ''}
                  </Text>
                  {order.items && order.items.length > 0 ? (
                    <Text className="merchant-row__desc">
                      菜品：{order.items.map((item) => `${item.name}×${item.qty}`).join('、')}
                    </Text>
                  ) : null}
                  {order.remark ? <Text className="merchant-row__desc">备注：{order.remark}</Text> : null}
                  <View className="merchant-actions">
                    {canConfirm ? (
                      <AppButton
                        label="接单确认"
                        testId={`confirm-order-${order.id}`}
                        disabled={Boolean(busyAction)}
                        onClick={() => void handleConfirmOrder(order)}
                      />
                    ) : null}
                    {canCancel ? (
                      <AppButton
                        label="取消订单"
                        variant="danger"
                        testId={`cancel-order-${order.id}`}
                        disabled={Boolean(busyAction)}
                        onClick={() => void handleCancelOrder(order)}
                      />
                    ) : null}
                    {order.status === 'paid' || order.status === 'confirmed' ? (
                      <Navigator
                        className="orders__item-link"
                        url={buildRedeemConfirmPath(order.booking_no)}
                        data-testid={`order-redeem-link-${order.id}`}
                      >
                        核对并核销 ›
                      </Navigator>
                    ) : null}
                    <AppButton
                      label="查看详情"
                      variant="secondary"
                      testId={`order-detail-${order.id}`}
                      disabled={Boolean(busyAction)}
                      onClick={() => void handleLoadDetail(order)}
                    />
                  </View>
                  {detail ? (
                    <View data-testid={`order-detail-panel-${order.id}`}>
                      <Text className="merchant-row__desc">
                        支付单：{detail.payment ? `${detail.payment.provider} · ${detail.payment.status}` : '—'}
                      </Text>
                      {detail.redemption ? (
                        <Text className="merchant-row__desc">
                          核销记录：{detail.redemption.id} · {formatDateTime(detail.redemption.redeemed_at)}
                        </Text>
                      ) : null}
                      {detail.change_acknowledgement_required ? (
                        <Text className="merchant-badge merchant-badge--warn" data-testid="order-change-ack">
                          顾客待确认地点变更
                        </Text>
                      ) : null}
                      {detail.refunds && detail.refunds.length > 0 ? (
                        detail.refunds.map((refund) => (
                          <Text key={refund.id} className="merchant-row__desc" data-testid={`refund-${refund.id}`}>
                            退款：{formatYuan(refund.amount_fen)} ·{' '}
                            {statusLabel(REFUND_STATUS_LABELS, refund.status)}
                            {refund.reason ? ` · ${refund.reason}` : ''}
                          </Text>
                        ))
                      ) : (
                        <Text className="merchant-row__desc">暂无退款记录</Text>
                      )}
                    </View>
                  ) : null}
                </View>
              );
            })}
          </View>
        )}
      </View>

      <View className="merchant-card" data-testid="session-ops-card">
        <Text className="merchant-card__title">场次时段与备菜汇总</Text>
        {sessions.length === 0 ? (
          <Text className="merchant-status" data-testid="orders-sessions-empty">
            暂无营业场次
          </Text>
        ) : (
          <>
            <View className="merchant-actions">
              {sessions.map((session) => (
                <AppButton
                  key={session.id}
                  label={`${session.day} · ${session.title || '夜宵场'}`}
                  variant={session.id === selectedSessionId ? 'primary' : 'secondary'}
                  testId={`select-session-${session.id}`}
                  disabled={Boolean(busyAction)}
                  onClick={() => void selectSession(session.id)}
                />
              ))}
            </View>
            {slotSession ? (
              <Text className="merchant-row__desc" data-testid="selected-session-id">
                当前场次：{slotSession.day} · {slotSession.title || '夜宵场'}（{slotSession.id}）
              </Text>
            ) : null}
            {opsLoading ? (
              <Text className="merchant-status" data-testid="session-ops-loading">
                加载时段与备菜汇总…
              </Text>
            ) : null}

            <Text className="merchant-card__title">备菜汇总</Text>
            {prep ? (
              <View data-testid="prep-summary">
                <Text className="merchant-row__desc">
                  场次 ID：{prep.session_id} · 生成时间 {formatDateTime(prep.generated_at)} · 合计就餐人数{' '}
                  {sumSlotPartyCount(prep.slot_summary ?? [])}
                </Text>
                {prep.session_item_summary.length === 0 ? (
                  <Text className="merchant-status">暂无菜品备菜数据</Text>
                ) : (
                  prep.session_item_summary.map((item) => (
                    <Text
                      key={item.name}
                      className="merchant-row__desc"
                      data-testid={`prep-item-${item.name}`}
                    >
                      菜品：{item.name} · 备菜数量 {item.sold_qty} · 供应上限 {item.total_qty}
                    </Text>
                  ))
                )}
                {prep.slot_summary.length === 0 ? (
                  <Text className="merchant-status">暂无时段汇总数据</Text>
                ) : (
                  prep.slot_summary.map((row) => (
                    <Text key={row.slot_id} className="merchant-row__desc" data-testid={`prep-slot-${row.slot_id}`}>
                      时段 {row.slot_id}：就餐人数 {row.party_count} · 订单数 {row.booking_count ?? 0}
                    </Text>
                  ))
                )}
              </View>
            ) : !opsLoading ? (
              <Text className="merchant-status">请选择场次查看备菜汇总</Text>
            ) : null}

            <Text className="merchant-card__title">时段管理</Text>
            {slots.length === 0 ? (
              <Text className="merchant-status" data-testid="orders-slots-empty">
                当前场次暂无时段
              </Text>
            ) : (
              <View data-testid="orders-slots">
                {slots.map((slot) => (
                  <View key={slot.id} className="merchant-row" data-testid={`order-slot-${slot.id}`}>
                    <Text className="merchant-row__title">
                      {formatDateTime(slot.start_at)} - {formatDateTime(slot.end_at)} ·{' '}
                      {statusLabel(SLOT_STATUS_LABELS, slot.status)}
                    </Text>
                    <Text className="merchant-row__desc">
                      容量 {slot.capacity} · 已预订 {slot.booked_count ?? 0}
                    </Text>
                    <FieldInput
                      label={`调整时段容量 ${slot.id}`}
                      value={slotCapacities[slot.id] ?? String(slot.capacity)}
                      onChange={(value) => setSlotCapacities((prev) => ({ ...prev, [slot.id]: value }))}
                      testId={`order-slot-capacity-${slot.id}`}
                    />
                    <View className="merchant-actions">
                      <AppButton
                        label="保存容量"
                        variant="secondary"
                        testId={`order-slot-save-${slot.id}`}
                        disabled={Boolean(busyAction)}
                        onClick={() => void handleSaveSlotCapacity(slot)}
                      />
                      <AppButton
                        label={slot.status === 'closed' ? '开放时段' : '关闭时段'}
                        variant="secondary"
                        testId={`order-slot-toggle-${slot.id}`}
                        disabled={Boolean(busyAction)}
                        onClick={() => void handleToggleSlot(slot)}
                      />
                    </View>
                  </View>
                ))}
              </View>
            )}
          </>
        )}
      </View>
    </MerchantPageShell>
  );
}

/**
 * 订单管理（T13）：订单列表/状态筛选/接单确认/取消（含退款提示）/订单详情（含变更确认与退款记录）/
 * 备菜汇总/时段容量管理/核销快捷入口（重复核销 409 ALREADY_REDEEMED 提示）。
 */
export default function MerchantOrdersPage() {
  return (
    <RouteGuard route={route}>
      <OrdersContent />
    </RouteGuard>
  );
}
