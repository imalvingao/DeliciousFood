import { useCallback, useEffect, useRef, useState } from 'react';
import { View, Text, Input } from '@tarojs/components';
import Taro, { useRouter } from '@tarojs/taro';
import AppButton from '../../../components/AppButton';
import CustomerErrorNotice from '../../../components/CustomerErrorNotice';
import Notice from '../../../components/Notice';
import RuleSnapshotCard from '../../../components/RuleSnapshotCard';
import RedeemCodeCard from '../../../components/RedeemCodeCard';
import {
  buildCreateBookingBody,
  calculateBookingTotals,
  describeCustomerError,
  formatCancelCutoffHours,
  formatDateTime,
  formatDepositRatio,
  formatTime,
  formatYuan,
  generateIdempotencyKey,
  hasFieldErrors,
  paymentProviderLabel,
  validateBookingSelection,
  type CustomerErrorDisplay,
  type FieldErrors,
  type RuleSnapshotLike,
} from '../../../config/customer-flow';
import { HOME_ROUTE_PATH } from '../../../config/routes';
import {
  createBooking,
  fetchMerchantSessions,
  fetchMerchantToday,
  fetchPublicSession,
  fetchRedeemToken,
  mockConfirmPayment,
  reportShareEvent,
  waitForPaymentStatus,
  type BusinessSession,
  type CreateBookingResponse,
  type MerchantPublic,
  type MerchantTodayResponse,
  type Payment,
  type RedeemTokenResponse,
  type TimeSlot,
} from '../../../services/customer';
import { safeNavigate } from '../../../services/navigation';
import './index.css';

type Step = 'select' | 'rules' | 'pay' | 'success';

function trimParam(value?: string): string | undefined {
  const trimmed = (value ?? '').trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

function buildQuery(params: Record<string, string | undefined>): string {
  const pairs = Object.entries(params)
    .filter((entry): entry is [string, string] => typeof entry[1] === 'string' && entry[1].length > 0)
    .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`);
  return pairs.length > 0 ? `?${pairs.join('&')}` : '';
}

function syntheticError(code: string, message: string): CustomerErrorDisplay {
  return { code, message, fieldErrors: [], retryable: false };
}

/**
 * 预约页（T12）：
 * 选场次/时段/人数/菜品 → 订金规则确认（展示 rule_snapshot 抵扣/退款/爽约）→ 支付（mock/微信）→ 预订成功。
 */
export default function CustomerBooking() {
  const router = useRouter<{
    merchant_id?: string;
    session_id?: string;
    share_token?: string;
  }>();
  const merchantIdParam = trimParam(router.params?.merchant_id);
  const sessionIdParam = trimParam(router.params?.session_id);
  const shareToken = trimParam(router.params?.share_token);

  const [step, setStep] = useState<Step>('select');
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<CustomerErrorDisplay | null>(null);
  const [merchant, setMerchant] = useState<MerchantPublic | null>(null);
  const [today, setToday] = useState<MerchantTodayResponse | null>(null);
  const [sessions, setSessions] = useState<BusinessSession[]>([]);
  const [selectedSessionId, setSelectedSessionId] = useState<string | undefined>(sessionIdParam);
  const [session, setSession] = useState<BusinessSession | null>(null);
  const [sessionLoading, setSessionLoading] = useState(false);
  const [sessionError, setSessionError] = useState<CustomerErrorDisplay | null>(null);

  const [slotId, setSlotId] = useState('');
  const [partySize, setPartySize] = useState('2');
  const [contactName, setContactName] = useState('');
  const [contactPhone, setContactPhone] = useState('');
  const [remark, setRemark] = useState('');
  const [quantities, setQuantities] = useState<Record<string, number>>({});
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});

  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<CustomerErrorDisplay | null>(null);
  const submitKeyRef = useRef<string | null>(null);
  const submittingRef = useRef(false);

  const [created, setCreated] = useState<CreateBookingResponse['booking'] | null>(null);
  const [paymentInfo, setPaymentInfo] = useState<CreateBookingResponse['payment'] | null>(null);
  const [paymentStatus, setPaymentStatus] = useState<string | null>(null);
  const [paying, setPaying] = useState(false);
  const [payError, setPayError] = useState<CustomerErrorDisplay | null>(null);
  const [payHint, setPayHint] = useState<string | null>(null);
  const [createdSnapshot, setCreatedSnapshot] = useState<RuleSnapshotLike | null>(null);
  const [redeemToken, setRedeemToken] = useState<RedeemTokenResponse | null>(null);
  const [redeemLoading, setRedeemLoading] = useState(false);
  const [redeemError, setRedeemError] = useState<CustomerErrorDisplay | null>(null);
  const redeemSeqRef = useRef(0);

  const resetSubmitKey = useCallback(() => {
    submitKeyRef.current = null;
  }, []);

  const loadRedeemToken = useCallback(async (bookingId: string) => {
    const seq = ++redeemSeqRef.current;
    setRedeemLoading(true);
    setRedeemError(null);
    try {
      const token = await fetchRedeemToken(bookingId);
      if (redeemSeqRef.current !== seq) return;
      setRedeemToken(token);
    } catch (caught) {
      if (redeemSeqRef.current !== seq) return;
      const display = describeCustomerError(caught);
      if (display.code === 'GONE' || display.status === 410) {
        setRedeemError(syntheticError('ALREADY_REDEEMED', '该订单已核销，请勿重复核销'));
      } else {
        setRedeemError(display);
      }
    } finally {
      if (redeemSeqRef.current === seq) setRedeemLoading(false);
    }
  }, []);

  const loadSessionDetail = useCallback(
    async (merchantId: string, sessionId: string, isCancelled?: () => boolean) => {
      setSessionLoading(true);
      setSessionError(null);
      try {
        const detail = await fetchPublicSession(merchantId, sessionId);
        if (isCancelled?.()) return;
        setSession(detail);
      } catch (caught) {
        if (isCancelled?.()) return;
        setSession(null);
        setSessionError(describeCustomerError(caught));
      } finally {
        if (!isCancelled?.()) {
          setSessionLoading(false);
        }
      }
    },
    [],
  );

  const loadData = useCallback(async () => {
    if (!merchantIdParam) {
      setLoadError(syntheticError('MERCHANT_REQUIRED', '缺少商户信息，请从商户主页或分享卡进入预约'));
      setLoading(false);
      return;
    }
    setLoading(true);
    setLoadError(null);
    try {
      const todayData = await fetchMerchantToday(merchantIdParam);
      setToday(todayData);
      setMerchant(todayData.merchant);
      let list: BusinessSession[] = [];
      try {
        const sessionsPage = await fetchMerchantSessions(merchantIdParam);
        list = sessionsPage.items ?? [];
      } catch {
        // 场次列表不可用时仍继续使用今日接口返回的场次
      }
      const knownIds = new Set(list.map((item) => item.id));
      for (const candidate of [todayData.session, todayData.next_session]) {
        if (candidate && !knownIds.has(candidate.id)) {
          list = [...list, candidate];
          knownIds.add(candidate.id);
        }
      }
      setSessions(list);
      const preferred =
        sessionIdParam ??
        (todayData.session?.id && knownIds.has(todayData.session.id) ? todayData.session.id : undefined) ??
        (todayData.next_session?.id && knownIds.has(todayData.next_session.id) ? todayData.next_session.id : undefined) ??
        list[0]?.id;
      if (!preferred) {
        setSession(null);
        setSessionError(syntheticError('NO_SESSION', '当前暂无可预约场次，请稍后再来'));
        setLoading(false);
        return;
      }
      setSelectedSessionId(preferred);
    } catch (caught) {
      setMerchant(null);
      setToday(null);
      setSessions([]);
      setSession(null);
      setLoadError(describeCustomerError(caught));
    } finally {
      setLoading(false);
    }
  }, [merchantIdParam, sessionIdParam]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  useEffect(() => {
    if (!merchantIdParam || !selectedSessionId) {
      return;
    }
    let cancelled = false;
    void loadSessionDetail(merchantIdParam, selectedSessionId, () => cancelled);
    return () => {
      cancelled = true;
    };
  }, [merchantIdParam, selectedSessionId, loadSessionDetail]);

  const snapshot: RuleSnapshotLike | null = session?.rule_snapshot ?? today?.rule_snapshot ?? null;
  const menuItems = session?.items ?? [];
  const slots = session?.slots ?? [];
  const activeSlots = slots.filter((slot) => slot.status === 'active');
  const selectedSlot = slots.find((slot) => slot.id === slotId) ?? null;

  const selectedItems = menuItems
    .map((item) => ({ item, qty: quantities[item.id] ?? 0 }))
    .filter((entry) => entry.qty > 0);
  const totals = calculateBookingTotals(
    selectedItems.map((entry) => ({ price_fen: entry.item.price_fen, qty: entry.qty })),
    snapshot?.deposit_ratio_bp ?? 0,
  );

  const handleSelectSession = (nextSessionId: string) => {
    if (nextSessionId === selectedSessionId) return;
    setSelectedSessionId(nextSessionId);
    setSlotId('');
    setQuantities({});
    setRemark('');
    setFieldErrors({});
    setSubmitError(null);
    resetSubmitKey();
  };

  const handleSelectSlot = (slot: TimeSlot) => {
    if (slot.status !== 'active') return;
    setSlotId(slot.id);
    setFieldErrors((prev) => {
      const next = { ...prev };
      delete next.slot_id;
      return next;
    });
    resetSubmitKey();
  };

  const changeQuantity = (itemId: string, delta: number) => {
    const item = menuItems.find((entry) => entry.id === itemId);
    if (!item || item.is_sold_out || (item.status && item.status !== 'active')) return;
    const limit = typeof item.remaining_qty === 'number' ? item.remaining_qty : Math.max(item.total_qty - item.sold_qty, 0);
    setQuantities((prev) => {
      const current = prev[itemId] ?? 0;
      const nextQty = Math.max(0, Math.min(limit, current + delta));
      const next = { ...prev };
      if (nextQty <= 0) {
        delete next[itemId];
      } else {
        next[itemId] = nextQty;
      }
      return next;
    });
    setFieldErrors((prev) => {
      if (!prev.items) return prev;
      const next = { ...prev };
      delete next.items;
      return next;
    });
    resetSubmitKey();
  };

  const handleNext = () => {
    const errors = validateBookingSelection({
      slotId,
      partySize,
      contactName,
      contactPhone,
      remark,
      quantities,
      menuItems: menuItems.map((item) => ({
        id: item.id,
        name: item.name,
        remaining_qty: item.remaining_qty,
        is_sold_out: item.is_sold_out,
        status: item.status,
      })),
    });
    setFieldErrors(errors);
    if (hasFieldErrors(errors)) {
      return;
    }
    resetSubmitKey();
    setSubmitError(null);
    setStep('rules');
  };

  const handleSubmit = async () => {
    if (!session || !snapshot || submittingRef.current) return;
    const errors = validateBookingSelection({
      slotId,
      partySize,
      contactName,
      contactPhone,
      remark,
      quantities,
      menuItems: menuItems.map((item) => ({
        id: item.id,
        name: item.name,
        remaining_qty: item.remaining_qty,
        is_sold_out: item.is_sold_out,
        status: item.status,
      })),
    });
    if (hasFieldErrors(errors)) {
      setFieldErrors(errors);
      setStep('select');
      return;
    }
    submittingRef.current = true;
    setSubmitting(true);
    setSubmitError(null);
    if (!submitKeyRef.current) {
      submitKeyRef.current = generateIdempotencyKey('booking');
    }
    const key = submitKeyRef.current;
    try {
      const response = await createBooking(
        buildCreateBookingBody({
          sessionId: session.id,
          slotId,
          partySize: Number.parseInt(partySize, 10),
          contactName,
          contactPhone,
          remark,
          quantities,
          idempotencyKey: key,
        }),
        key,
      );
      setCreated(response.booking);
      setCreatedSnapshot(response.booking.rule_snapshot ?? snapshot);
      setPaymentInfo(response.payment);
      setPaymentStatus(response.payment?.payment_id ? 'pending' : null);
      setPayError(null);
      setPayHint(null);
      if (shareToken && merchantIdParam) {
        void reportShareEvent({
          share_card_token: shareToken,
          channel: 'wechat',
          event_type: 'booking',
          merchant_id: merchantIdParam,
          session_id: session.id,
          metadata: { booking_id: response.booking.id },
        }).catch(() => undefined);
      }
      if (!response.payment?.payment_id || response.booking.status === 'confirmed') {
        setStep('success');
        return;
      }
      setStep('pay');
    } catch (caught) {
      const display = describeCustomerError(caught);
      setSubmitError(display);
      if (display.code === 'STOCK_INSUFFICIENT' || display.code === 'SLOT_FULL' || display.code === 'BOOKING_EXPIRED') {
        resetSubmitKey();
        if (merchantIdParam && session.id) {
          void loadSessionDetail(merchantIdParam, session.id);
        }
      }
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
    }
  };

  const successStatus = created ? (paymentStatus === 'paid' ? 'paid' : created.status) : null;

  useEffect(() => {
    if (step !== 'success' || !created) return;
    if (successStatus !== 'paid' && successStatus !== 'confirmed') return;
    // 服务端确认支付成功后立即提供核销码（paid 待接单亦可出示）
    void loadRedeemToken(created.id);
  }, [step, created, successStatus, loadRedeemToken]);

  const applyPaymentResult = useCallback((latest: Payment) => {
    setPaymentStatus(latest.status);
    if (latest.status === 'paid') {
      setPayError(null);
      setStep('success');
      return;
    }
    if (latest.status === 'expired') {
      setPayError(syntheticError('BOOKING_EXPIRED', '订单已超时关闭，请重新下单'));
      return;
    }
    if (latest.status === 'failed') {
      setPayError(syntheticError('PAYMENT_FAILED', '支付失败，请返回重新下单或联系商户'));
      return;
    }
    setPayHint('支付结果确认中，请稍后刷新支付状态。');
  }, []);

  const handleMockConfirm = async () => {
    if (!paymentInfo?.payment_id || paying) return;
    setPaying(true);
    setPayError(null);
    setPayHint(null);
    try {
      const confirmed = await mockConfirmPayment(paymentInfo.payment_id);
      if (confirmed.status === 'paid') {
        setPaymentStatus('paid');
        setStep('success');
        return;
      }
      const latest = await waitForPaymentStatus(paymentInfo.payment_id, {
        attempts: 3,
        intervalMs: 100,
      });
      applyPaymentResult(latest);
    } catch (caught) {
      setPayError(describeCustomerError(caught));
    } finally {
      setPaying(false);
    }
  };

  const handleRefreshPayment = async () => {
    if (!paymentInfo?.payment_id || paying) return;
    setPaying(true);
    setPayError(null);
    setPayHint(null);
    try {
      const latest = await waitForPaymentStatus(paymentInfo.payment_id, {
        attempts: 2,
        intervalMs: 100,
      });
      applyPaymentResult(latest);
    } catch (caught) {
      setPayError(describeCustomerError(caught));
    } finally {
      setPaying(false);
    }
  };

  const handleWechatPay = async () => {
    if (!paymentInfo?.payment_id || paying) return;
    const requestPayment = (
      Taro as unknown as { requestPayment?: (options: Record<string, unknown>) => Promise<unknown> }
    ).requestPayment;
    if (typeof requestPayment !== 'function') {
      setPayHint('当前环境不支持唤起微信支付；请在微信小程序内完成支付后点击“刷新支付状态”。');
      return;
    }
    setPaying(true);
    setPayError(null);
    try {
      await requestPayment({ ...(paymentInfo.params ?? {}) });
      const latest = await waitForPaymentStatus(paymentInfo.payment_id, { attempts: 3, intervalMs: 200 });
      applyPaymentResult(latest);
    } catch (caught) {
      setPayError(describeCustomerError(caught));
    } finally {
      setPaying(false);
    }
  };

  const goOrderDetail = () => {
    if (!created) return;
    safeNavigate(`/pages/customer/bookings/index?booking_id=${encodeURIComponent(created.id)}`);
  };

  const backToMerchantHome = () => {
    const query = buildQuery({ merchant_id: merchantIdParam, share_token: shareToken, session_id: selectedSessionId });
    safeNavigate(`/${HOME_ROUTE_PATH}${query}`);
  };

  const retryLoadSession = () => {
    if (merchantIdParam && selectedSessionId) {
      void loadSessionDetail(merchantIdParam, selectedSessionId);
    }
  };

  if (loading) {
    return (
      <View className="booking" data-testid="booking-page">
        <View className="booking__card" data-testid="booking-loading">
          <Text className="booking__status">正在加载场次与菜品…</Text>
        </View>
      </View>
    );
  }

  if (loadError) {
    return (
      <View className="booking" data-testid="booking-page">
        <CustomerErrorNotice display={loadError} title="预约信息加载失败" onRetry={() => void loadData()} />
      </View>
    );
  }

  if (step === 'success' && created) {
    const finalStatus = successStatus ?? created.status;
    const showQr = finalStatus === 'paid' || finalStatus === 'confirmed';
    return (
      <View className="booking booking--success" data-testid="booking-page">
        <View className="booking__success-hero" data-testid="booking-success">
          <View className="booking__success-badge">✓</View>
          <Text className="booking__success-title">预订成功</Text>
          <Text className="booking__success-subtitle">支付成功，已为你留座！</Text>
          <Text className="booking__success-desc">订金已支付，到店向商家出示下方核销码即可</Text>
          <Text className="booking__meta booking__success-no" data-testid="booking-success-no">
            订单号：{created.booking_no}
          </Text>
          <Text className="booking__meta">
            订单状态：{finalStatus === 'paid' ? '已支付（待商户接单）' : finalStatus === 'confirmed' ? '已确认 · 待到店' : finalStatus}
          </Text>
        </View>

        {showQr ? (
          <RedeemCodeCard
            token={redeemToken}
            loading={redeemLoading}
            error={redeemError}
            onRefresh={() => void loadRedeemToken(created.id)}
            testId="booking-redeem-code"
            qrTestId="booking-redeem-qr"
            countdownTestId="booking-redeem-countdown"
            refreshTestId="booking-redeem-refresh"
            loadingTestId="booking-redeem-loading"
            statusLabel={finalStatus === 'paid' ? '已支付 · 待接单' : '已确认 · 待到店'}
          />
        ) : null}

        {finalStatus === 'paid' ? (
          <Notice
            variant="info"
            message="订金已支付。订单待商户接单，核销码已可出示；到店后由店员核对订单并确认核销，不会自动核销。"
            testId="booking-paid-hint"
          />
        ) : null}
        {finalStatus === 'confirmed' ? (
          <Notice
            variant="success"
            message="商户已确认，核销码已可出示；到店后向店员出示核销码，由店员核对并确认核销。"
            testId="booking-confirmed-hint"
          />
        ) : null}

        <View className="booking__success-info">
          <View className="booking__row">
            <Text className="booking__meta">已付预订订金</Text>
            <Text className="booking__amount">{formatYuan(created.deposit_amount_fen ?? 0)}</Text>
          </View>
          <View className="booking__row">
            <Text className="booking__meta">菜品合计</Text>
            <Text className="booking__meta">{formatYuan(created.items_amount_fen ?? 0)}</Text>
          </View>
          <View className="booking__row">
            <Text className="booking__meta">到店另付余款</Text>
            <Text className="booking__meta">{formatYuan(created.payable_amount_fen ?? 0)}</Text>
          </View>
          <Notice
            variant="warning"
            message={`已付金额为预订订金，不是全餐费。菜品合计 ${formatYuan(created.items_amount_fen ?? 0)}，到店另付余款 ${formatYuan(created.payable_amount_fen ?? 0)}。`}
          />
        </View>

        <View className="booking__actions booking__actions--success">
          <AppButton label="查看订单详情" testId="view-order-detail" onClick={goOrderDetail} />
          <AppButton label="返回首页" variant="secondary" testId="booking-back-home" onClick={backToMerchantHome} />
        </View>
        <RuleSnapshotCard snapshot={createdSnapshot} testId="booking-order-rule-snapshot" />
      </View>
    );
  }

  if (step === 'pay' && created && paymentInfo) {
    return (
      <View className="booking" data-testid="booking-page">
        <View className="booking__card" data-testid="payment-step">
          <Text className="booking__title">支付订金</Text>
          <Text className="booking__meta">订单号：{created.booking_no}</Text>
          <Text className="booking__meta" data-testid="payment-provider">
            支付渠道：{paymentProviderLabel(paymentInfo.provider)}
          </Text>
          <Text className="booking__amount" data-testid="payment-amount">
            本次支付：{formatYuan(paymentInfo.amount_fen)}
          </Text>
          {paymentInfo.payment_id ? (
            <Text className="booking__meta">支付单号：{paymentInfo.payment_id}</Text>
          ) : null}
          {paymentStatus ? <Text className="booking__meta">支付状态：{paymentStatus}</Text> : null}
          <Notice
            variant="info"
            message={
              paymentInfo.provider === 'mock'
                ? '当前为联调 Mock 支付，点击下方按钮模拟支付成功回调。'
                : '请在微信小程序内完成支付；支付完成后刷新支付状态。'
            }
          />
          {payError ? <CustomerErrorNotice display={payError} title="支付结果异常" /> : null}
          {payHint ? <Notice variant="info" message={payHint} testId="payment-hint" /> : null}
          <View className="booking__actions">
            {paymentInfo.provider === 'mock' ? (
              <AppButton
                label={paying ? '支付确认中…' : '确认模拟支付'}
                testId="mock-pay-confirm"
                disabled={paying}
                onClick={() => void handleMockConfirm()}
              />
            ) : (
              <AppButton
                label={paying ? '支付中…' : '微信支付'}
                testId="wechat-pay-button"
                disabled={paying}
                onClick={() => void handleWechatPay()}
              />
            )}
            <AppButton
              label="刷新支付状态"
              variant="secondary"
              testId="refresh-payment"
              disabled={paying}
              onClick={() => void handleRefreshPayment()}
            />
          </View>
          <Text className="booking__hint">若订单超时未支付将自动关闭；支付成功后订单立即生成核销码，待商户接单期间也可到店出示。</Text>
        </View>
        <RuleSnapshotCard snapshot={createdSnapshot} testId="booking-order-rule-snapshot" />
      </View>
    );
  }

  return (
    <View className="booking" data-testid="booking-page">
      <View className="booking__card" data-testid="booking-merchant">
        <Text className="booking__title">{merchant?.name ?? '商户预约'}</Text>
        {merchant?.address ? <Text className="booking__meta">商户地址：{merchant.address}</Text> : null}
        {shareToken ? <Text className="booking__meta">来源：分享卡</Text> : null}
      </View>

      {sessionError ? (
        <CustomerErrorNotice display={sessionError} title="场次加载失败" onRetry={retryLoadSession} />
      ) : null}

      {sessions.length > 0 ? (
        <View className="booking__card" data-testid="booking-session-selector">
          <Text className="booking__section-title">选择场次</Text>
          <View className="booking__options">
            {sessions.map((option) => {
              const selected = option.id === selectedSessionId;
              return (
                <View
                  key={option.id}
                  className={`booking__option ${selected ? 'booking__option--selected' : ''}`}
                  role="button"
                  aria-label={`场次 ${option.title || option.day}`}
                  aria-pressed={selected}
                  data-testid="session-option"
                  data-selected={selected ? 'true' : 'false'}
                  onClick={() => handleSelectSession(option.id)}
                >
                  <Text className="booking__option-title">{option.title || option.day}</Text>
                  <Text className="booking__option-desc">
                    {formatDateTime(option.start_at)} - {formatTime(option.end_at)}
                  </Text>
                </View>
              );
            })}
          </View>
        </View>
      ) : null}

      {sessionLoading && !session ? (
        <View className="booking__card" data-testid="session-loading">
          <Text className="booking__status">正在加载场次详情…</Text>
        </View>
      ) : null}

      {session ? (
        <View className="booking__card" data-testid="booking-session-info">
          <Text className="booking__section-title">{session.title || '场次信息'}</Text>
          <Text className="booking__meta">
            时间：{formatDateTime(session.start_at)} - {formatTime(session.end_at)}
          </Text>
          {session.address ? <Text className="booking__meta">地点：{session.address}</Text> : null}
          {session.note ? <Text className="booking__meta">备注：{session.note}</Text> : null}
        </View>
      ) : null}

      {step === 'select' && session ? (
        <>
          <View className="booking__card" data-testid="booking-slots">
            <Text className="booking__section-title">选择时段</Text>
            {activeSlots.length === 0 ? (
              <Notice variant="warning" message="该场次暂无可选时段，请选择其他场次。" testId="slot-unavailable-notice" />
            ) : null}
            <View className="booking__options">
              {slots.map((slot) => {
                const disabled = slot.status !== 'active';
                const selected = slot.id === slotId;
                const remaining = Math.max((slot.capacity ?? 0) - (slot.booked_count ?? 0), 0);
                return (
                  <View
                    key={slot.id}
                    className={`booking__option ${selected ? 'booking__option--selected' : ''} ${
                      disabled ? 'booking__option--disabled' : ''
                    }`}
                    role="button"
                    aria-label={`${formatTime(slot.start_at)}-${formatTime(slot.end_at)} 时段`}
                    aria-pressed={selected}
                    data-testid="slot-option"
                    data-slot-id={slot.id}
                    data-disabled={disabled ? 'true' : 'false'}
                    data-slot-status={slot.status}
                    onClick={() => handleSelectSlot(slot)}
                  >
                    <Text className="booking__option-title">
                      {formatTime(slot.start_at)} - {formatTime(slot.end_at)}
                    </Text>
                    <Text className="booking__option-desc">
                      {slot.status === 'full'
                        ? '已满'
                        : slot.status === 'closed'
                          ? '已关闭'
                          : `剩余容量 ${remaining}`}
                    </Text>
                  </View>
                );
              })}
            </View>
            {fieldErrors.slot_id ? (
              <Text className="booking__field-error" data-testid="field-error-slot_id">
                {fieldErrors.slot_id}
              </Text>
            ) : null}
            {slots.some((slot) => slot.status === 'full') ? (
              <Text className="booking__hint" data-testid="slot-full-hint">
                已满时段不可选，请选择其他时段。
              </Text>
            ) : null}
          </View>

          <View className="booking__card" data-testid="booking-dishes">
            <Text className="booking__section-title">选择菜品</Text>
            {menuItems.length === 0 ? <Text className="booking__status">该场次暂未配置菜品。</Text> : null}
            {menuItems.map((item) => {
              const qty = quantities[item.id] ?? 0;
              const soldOut = Boolean(item.is_sold_out) || (item.status !== undefined && item.status !== 'active');
              const limit =
                typeof item.remaining_qty === 'number' ? item.remaining_qty : Math.max(item.total_qty - item.sold_qty, 0);
              return (
                <View key={item.id} className="booking__dish" data-testid="dish-item" data-dish-id={item.id}>
                  <View className="booking__dish-info">
                    <Text className="booking__dish-name">{item.name}</Text>
                    <Text className="booking__meta">{formatYuan(item.price_fen)}</Text>
                    <Text className="booking__meta">
                      {soldOut ? '已售罄/已下架' : `剩余 ${limit} 份`}
                    </Text>
                  </View>
                  {soldOut ? (
                    <Text className="booking__sold-out" data-testid="dish-sold-out">
                      已售罄
                    </Text>
                  ) : (
                    <View className="booking__qty">
                      <View
                        className={`booking__qty-btn ${qty <= 0 ? 'booking__qty-btn--disabled' : ''}`}
                        role="button"
                        aria-label={`减少 ${item.name}`}
                        data-testid="dish-qty-minus"
                        data-disabled={qty <= 0 ? 'true' : 'false'}
                        onClick={() => changeQuantity(item.id, -1)}
                      >
                        <Text>-</Text>
                      </View>
                      <Text className="booking__qty-value" data-testid="dish-qty-value">
                        {qty}
                      </Text>
                      <View
                        className={`booking__qty-btn ${qty >= limit ? 'booking__qty-btn--disabled' : ''}`}
                        role="button"
                        aria-label={`添加 ${item.name}`}
                        data-testid="dish-add"
                        data-disabled={qty >= limit ? 'true' : 'false'}
                        onClick={() => changeQuantity(item.id, 1)}
                      >
                        <Text>+</Text>
                      </View>
                    </View>
                  )}
                </View>
              );
            })}
            {fieldErrors.items ? (
              <Text className="booking__field-error" data-testid="field-error-items">
                {fieldErrors.items}
              </Text>
            ) : null}
          </View>

          <View className="booking__card" data-testid="booking-contact">
            <Text className="booking__section-title">用餐信息</Text>
            <View className="booking__field">
              <Text className="booking__label">用餐人数</Text>
              <Input
                className="booking__input"
                name="party_size"
                type="number"
                value={partySize}
                placeholder="请输入用餐人数"
                maxlength={2}
                nativeProps={{ 'aria-label': '用餐人数', 'data-testid': 'party-size-input' }}
                onInput={(event) => {
                  setPartySize(event.detail.value.replace(/[^0-9]/g, ''));
                  setFieldErrors((prev) => {
                    const next = { ...prev };
                    delete next.party_size;
                    return next;
                  });
                  resetSubmitKey();
                }}
              />
              {fieldErrors.party_size ? (
                <Text className="booking__field-error" data-testid="field-error-party_size">
                  {fieldErrors.party_size}
                </Text>
              ) : null}
            </View>
            <View className="booking__field">
              <Text className="booking__label">联系人</Text>
              <Input
                className="booking__input"
                name="contact_name"
                value={contactName}
                placeholder="请输入联系人姓名"
                maxlength={64}
                nativeProps={{ 'aria-label': '联系人', 'data-testid': 'contact-name-input' }}
                onInput={(event) => {
                  setContactName(event.detail.value);
                  setFieldErrors((prev) => {
                    const next = { ...prev };
                    delete next.contact_name;
                    return next;
                  });
                  resetSubmitKey();
                }}
              />
              {fieldErrors.contact_name ? (
                <Text className="booking__field-error" data-testid="field-error-contact_name">
                  {fieldErrors.contact_name}
                </Text>
              ) : null}
            </View>
            <View className="booking__field">
              <Text className="booking__label">联系电话</Text>
              <Input
                className="booking__input"
                name="contact_phone"
                value={contactPhone}
                placeholder="请输入联系电话"
                maxlength={32}
                nativeProps={{ 'aria-label': '联系电话', 'data-testid': 'contact-phone-input' }}
                onInput={(event) => {
                  setContactPhone(event.detail.value);
                  setFieldErrors((prev) => {
                    const next = { ...prev };
                    delete next.contact_phone;
                    return next;
                  });
                  resetSubmitKey();
                }}
              />
              {fieldErrors.contact_phone ? (
                <Text className="booking__field-error" data-testid="field-error-contact_phone">
                  {fieldErrors.contact_phone}
                </Text>
              ) : null}
            </View>
            <View className="booking__field">
              <Text className="booking__label">备注（选填）</Text>
              <Input
                className="booking__input"
                name="remark"
                value={remark}
                placeholder="口味、忌口等备注"
                maxlength={255}
                nativeProps={{ 'aria-label': '备注', 'data-testid': 'remark-input' }}
                onInput={(event) => {
                  setRemark(event.detail.value);
                  resetSubmitKey();
                }}
              />
              {fieldErrors.remark ? (
                <Text className="booking__field-error" data-testid="field-error-remark">
                  {fieldErrors.remark}
                </Text>
              ) : null}
            </View>
          </View>

          <View className="booking__card" data-testid="booking-summary">
            <Text className="booking__meta">已选菜品：{selectedItems.length} 种</Text>
            <Text className="booking__amount" data-testid="selection-total">
              菜品合计：{formatYuan(totals.items_amount_fen)}
            </Text>
            {snapshot ? (
              <Text className="booking__hint">
                订金比例 {formatDepositRatio(snapshot.deposit_ratio_bp)}；{formatCancelCutoffHours(snapshot.cancel_cutoff_hours)}。
              </Text>
            ) : null}
            {selectedSlot ? (
              <Text className="booking__meta">
                已选时段：{formatTime(selectedSlot.start_at)} - {formatTime(selectedSlot.end_at)}
              </Text>
            ) : null}
            <View className="booking__actions">
              <AppButton label="下一步：确认订金规则" testId="booking-next" onClick={handleNext} />
            </View>
          </View>
        </>
      ) : null}

      {step === 'rules' && session ? (
        <>
          <View className="booking__card" data-testid="booking-rules-step">
            <Text className="booking__section-title">确认订金与退款规则</Text>
            {session.address ? <Text className="booking__meta">场次地点：{session.address}</Text> : null}
            {selectedSlot ? (
              <Text className="booking__meta">
                场次时段：{formatTime(selectedSlot.start_at)} - {formatTime(selectedSlot.end_at)}
              </Text>
            ) : null}
            <Text className="booking__meta">用餐人数：{partySize}</Text>
            <Text className="booking__meta">
              联系人：{contactName}（{contactPhone}）
            </Text>
            <View className="booking__order-items" data-testid="rules-selected-items">
              {selectedItems.map(({ item, qty }) => (
                <View key={item.id} className="booking__dish" data-testid="rules-selected-item">
                  <Text className="booking__dish-name">
                    {item.name} × {qty}
                  </Text>
                  <Text className="booking__meta">{formatYuan(item.price_fen * qty)}</Text>
                </View>
              ))}
            </View>
            <View className="booking__totals">
              <Text className="booking__meta" data-testid="booking-items-amount">
                菜品总额：{formatYuan(totals.items_amount_fen)}
              </Text>
              <Text className="booking__amount" data-testid="booking-deposit-amount">
                本次支付订金：{formatYuan(totals.deposit_amount_fen)}
              </Text>
              <Text className="booking__meta" data-testid="booking-balance-amount">
                到店支付尾款：{formatYuan(totals.payable_amount_fen)}
              </Text>
            </View>
            {snapshot ? (
              <RuleSnapshotCard snapshot={snapshot} showDeductionNote testId="rule-snapshot" />
            ) : (
              <RuleSnapshotCard snapshot={null} testId="rule-snapshot" />
            )}
            {submitError ? (
              <CustomerErrorNotice
                display={submitError}
                title="提交订单失败"
                onRetry={
                  submitError.code === 'STOCK_INSUFFICIENT' ||
                  submitError.code === 'SLOT_FULL' ||
                  submitError.code === 'BOOKING_EXPIRED'
                    ? undefined
                    : () => void handleSubmit()
                }
              />
            ) : null}
            {submitError ? (
              <View className="booking__actions">
                <AppButton
                  label="返回修改选择"
                  variant="secondary"
                  testId="booking-back-from-error"
                  onClick={() => {
                    setSubmitError(null);
                    setStep('select');
                  }}
                />
              </View>
            ) : null}
            <View className="booking__actions">
              <AppButton
                label={submitting ? '提交中…' : '确认规则并提交订单'}
                testId="booking-submit"
                disabled={submitting || !snapshot}
                onClick={() => void handleSubmit()}
              />
              <AppButton
                label="返回修改"
                variant="secondary"
                testId="booking-back"
                disabled={submitting}
                onClick={() => {
                  setSubmitError(null);
                  resetSubmitKey();
                  setStep('select');
                }}
              />
            </View>
          </View>
        </>
      ) : null}
    </View>
  );
}
