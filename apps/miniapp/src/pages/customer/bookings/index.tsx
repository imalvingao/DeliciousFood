import { useCallback, useEffect, useRef, useState } from 'react';
import { View, Text, Input } from '@tarojs/components';
import Taro, { useRouter } from '@tarojs/taro';
import AppButton from '../../../components/AppButton';
import CustomerErrorNotice from '../../../components/CustomerErrorNotice';
import Notice from '../../../components/Notice';
import RuleSnapshotCard from '../../../components/RuleSnapshotCard';
import RedeemCodeCard from '../../../components/RedeemCodeCard';
import QrCode from '../../../components/QrCode';
import {
  bookingStatusLabel,
  canCustomerCancel,
  canGenerateRedeemCode,
  canReviewBooking,
  describeCustomerError,
  formatDateTime,
  formatTime,
  formatYuan,
  generateIdempotencyKey,
  hasPendingChangeNotice,
  paymentProviderLabel,
  paymentStatusLabel,
  refundStatusLabel,
  type CustomerErrorDisplay,
} from '../../../config/customer-flow';
import { HOME_ROUTE_PATH } from '../../../config/routes';
import {
  acknowledgeBookingChange,
  cancelBooking,
  fetchBookingDetail,
  fetchBookings,
  fetchPublicSession,
  fetchRedeemToken,
  requestBookingRefund,
  type Booking,
  type BookingDetail,
  type BusinessSession,
  type RedeemTokenResponse,
} from '../../../services/customer';
import { safeNavigate } from '../../../services/navigation';
import './index.css';

function trimParam(value?: string): string | undefined {
  const trimmed = (value ?? '').trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

function syntheticError(code: string, message: string, retryable = false): CustomerErrorDisplay {
  return { code, message, fieldErrors: [], retryable };
}

/**
 * 我的预约列表与订单详情（T12）：
 * - 列表：订单状态、订单号、金额；
 * - 详情：状态、核销码、地点变更通知（确认知悉 / 申请退款）、取消订单、退款与评价入口；
 * - 规则快照复用 RuleSnapshotCard，保证与规则确认页展示一致。
 */
export default function CustomerBookings() {
  const router = useRouter<{ booking_id?: string }>();
  const initialBookingId = trimParam(router.params?.booking_id);

  const [selectedBookingId, setSelectedBookingId] = useState<string | undefined>(initialBookingId);
  const [list, setList] = useState<Booking[]>([]);
  const [listLoading, setListLoading] = useState(true);
  const [listError, setListError] = useState<CustomerErrorDisplay | null>(null);

  const [detail, setDetail] = useState<BookingDetail | null>(null);
  const [sessionInfo, setSessionInfo] = useState<BusinessSession | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<CustomerErrorDisplay | null>(null);

  const [actionBusy, setActionBusy] = useState(false);
  const [actionError, setActionError] = useState<CustomerErrorDisplay | null>(null);
  const [actionSuccess, setActionSuccess] = useState<string | null>(null);
  const [actionInfo, setActionInfo] = useState<string | null>(null);

  const [redeemToken, setRedeemToken] = useState<RedeemTokenResponse | null>(null);
  const [showFullscreen, setShowFullscreen] = useState(false);
  const [copyNotice, setCopyNotice] = useState<string | null>(null);
  const [showCancelPanel, setShowCancelPanel] = useState(false);
  const [cancelReason, setCancelReason] = useState('');
  const refundKeyRef = useRef<string | null>(null);

  useEffect(() => {
    setSelectedBookingId(initialBookingId);
  }, [initialBookingId]);

  const loadList = useCallback(async () => {
    setListLoading(true);
    setListError(null);
    try {
      const page = await fetchBookings({ page: 1, page_size: 50 });
      setList(page.items ?? []);
    } catch (caught) {
      setList([]);
      setListError(describeCustomerError(caught));
    } finally {
      setListLoading(false);
    }
  }, []);

  const loadDetail = useCallback(async (bookingId: string) => {
    setDetailLoading(true);
    setDetailError(null);
    try {
      const data = await fetchBookingDetail(bookingId);
      setDetail(data);
      setSessionInfo(null);
      try {
        const session = await fetchPublicSession(data.booking.merchant_id, data.booking.session_id);
        setSessionInfo(session);
      } catch {
        // 场次详情不可用时仍展示订单自身快照信息
      }
    } catch (caught) {
      setDetail(null);
      setDetailError(describeCustomerError(caught));
    } finally {
      setDetailLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadList();
  }, [loadList]);

  useEffect(() => {
    if (!selectedBookingId) {
      setDetail(null);
      setSessionInfo(null);
      setRedeemToken(null);
      setDetailError(null);
      return;
    }
    setRedeemToken(null);
    setActionError(null);
    setActionSuccess(null);
    setActionInfo(null);
    setShowCancelPanel(false);
    setShowFullscreen(false);
    setCopyNotice(null);
    refundKeyRef.current = null;
    void loadDetail(selectedBookingId);
  }, [selectedBookingId, loadDetail]);

  const reloadCurrent = async () => {
    if (!selectedBookingId) return;
    await loadDetail(selectedBookingId);
    await loadList();
  };

  const handleAcknowledge = async () => {
    if (!selectedBookingId || actionBusy) return;
    setActionBusy(true);
    setActionError(null);
    setActionSuccess(null);
    setActionInfo(null);
    try {
      await acknowledgeBookingChange(selectedBookingId);
      setActionSuccess('已确认知悉变更');
      await reloadCurrent();
    } catch (caught) {
      setActionError(describeCustomerError(caught));
    } finally {
      setActionBusy(false);
    }
  };

  const handleRequestRefund = async () => {
    if (!selectedBookingId || actionBusy) return;
    setActionBusy(true);
    setActionError(null);
    setActionSuccess(null);
    setActionInfo(null);
    if (!refundKeyRef.current) {
      refundKeyRef.current = generateIdempotencyKey('refund');
    }
    try {
      const response = await requestBookingRefund(
        selectedBookingId,
        { reason: '顾客因地点/时间变更申请退款' },
        refundKeyRef.current,
      );
      refundKeyRef.current = null;
      setActionSuccess(`退款申请已提交，退款金额 ${formatYuan(response.refund.amount_fen)}`);
      await reloadCurrent();
    } catch (caught) {
      const display = describeCustomerError(caught);
      if (display.code === 'INVALID_STATE_TRANSITION' || display.status === 409) {
        // 商户改地点时后端可能已自动发起全额退款，刷新详情按退款处理中展示
        refundKeyRef.current = null;
        await reloadCurrent();
        try {
          const latest = await fetchBookingDetail(selectedBookingId);
          const hasRefund = (latest.refunds ?? []).length > 0 || latest.booking.status === 'refund_pending' || latest.booking.status === 'refunded';
          if (hasRefund) {
            setActionInfo('订单已进入退款处理中，无需重复申请。');
            return;
          }
        } catch {
          // 忽略二次刷新失败，继续展示原始错误
        }
      }
      setActionError(display);
    } finally {
      setActionBusy(false);
    }
  };

  const handleCancel = async () => {
    if (!selectedBookingId || actionBusy) return;
    setActionBusy(true);
    setActionError(null);
    setActionSuccess(null);
    setActionInfo(null);
    try {
      const response = await cancelBooking(selectedBookingId, cancelReason);
      setShowCancelPanel(false);
      setCancelReason('');
      if (response.refund) {
        setActionSuccess(`订单已取消，退款申请已提交（${formatYuan(response.refund.amount_fen)}）`);
      } else {
        setActionSuccess('订单已取消');
      }
      await reloadCurrent();
    } catch (caught) {
      setActionError(describeCustomerError(caught));
    } finally {
      setActionBusy(false);
    }
  };

  const handleRedeemToken = async () => {
    if (!selectedBookingId || actionBusy) return;
    setActionBusy(true);
    setActionError(null);
    setActionSuccess(null);
    setActionInfo(null);
    try {
      const token = await fetchRedeemToken(selectedBookingId);
      setRedeemToken(token);
    } catch (caught) {
      const display = describeCustomerError(caught);
      if (display.code === 'GONE' || display.status === 410) {
        setActionError(syntheticError('ALREADY_REDEEMED', '该订单已核销，请勿重复核销'));
        await reloadCurrent();
      } else if (display.code === 'INVALID_STATE_TRANSITION' || display.status === 409) {
        setActionError(display);
        await reloadCurrent();
      } else {
        setActionError(display);
      }
    } finally {
      setActionBusy(false);
    }
  };

  const booking = detail?.booking ?? null;
  const showChangeNotice = hasPendingChangeNotice(detail);
  const refunds = detail?.refunds ?? [];
  const redemption = detail?.redemption ?? null;
  const review = detail?.review ?? null;
  const hasRefundInProgress = refunds.some((refund) => refund.status === 'pending' || refund.status === 'processing');

  const openReview = () => {
    if (!booking) return;
    safeNavigate(`/pages/customer/review/index?booking_id=${encodeURIComponent(booking.id)}`);
  };

  const handleCopyOrderNo = () => {
    if (!booking) return;
    void Taro.setClipboardData({ data: booking.booking_no })
      .then(() => setCopyNotice('订单号已复制'))
      .catch(() => setCopyNotice('复制失败，请长按订单号手动复制'));
  };

  const refreshRedeemToken = async () => {
    await handleRedeemToken();
  };

  const itemStatusClass = (status: string) => {
    if (status === 'paid' || status === 'confirmed' || status === 'redeemed') return 'bookings__status-tag--green';
    if (status === 'pending_payment') return 'bookings__status-tag--warning';
    if (status === 'refund_pending') return 'bookings__status-tag--purple';
    if (status === 'cancelled' || status === 'refunded') return 'bookings__status-tag--muted';
    return '';
  };

  const backToHome = () => {
    if (booking) {
      safeNavigate(`/${HOME_ROUTE_PATH}?merchant_id=${encodeURIComponent(booking.merchant_id)}&session_id=${encodeURIComponent(booking.session_id)}`);
    } else {
      safeNavigate(`/${HOME_ROUTE_PATH}`);
    }
  };

  return (
    <View className="bookings" data-testid="customer-bookings">
      <View className="bookings__header">
        <Text className="bookings__title">我的预约</Text>
        <View className="bookings__header-actions">
          {selectedBookingId ? (
            <AppButton
              label="返回列表"
              variant="secondary"
              testId="back-to-bookings"
              onClick={() => setSelectedBookingId(undefined)}
            />
          ) : (
            <AppButton
              label="刷新"
              variant="secondary"
              testId="refresh-bookings"
              onClick={() => {
                void loadList();
                if (selectedBookingId) void loadDetail(selectedBookingId);
              }}
            />
          )}
        </View>
      </View>

      {!selectedBookingId ? (
        <>
          {listLoading ? (
            <View className="bookings__card" data-testid="bookings-loading">
              <Text className="bookings__status">正在加载订单列表…</Text>
            </View>
          ) : null}
          {listError ? (
            <CustomerErrorNotice display={listError} title="订单列表加载失败" onRetry={() => void loadList()} />
          ) : null}
          {!listLoading && !listError && list.length === 0 ? (
            <View className="bookings__card" data-testid="bookings-empty">
              <Text className="bookings__status">暂无预约订单，去商户主页选择场次下单吧。</Text>
              <AppButton label="返回首页" variant="secondary" testId="bookings-back-home" onClick={backToHome} />
            </View>
          ) : null}
          {list.map((item) => {
            const canShowQrHint =
              (item.status === 'paid' || item.status === 'confirmed') && !item.redeemed_at;
            return (
              <View
                key={item.id}
                className="bookings__card bookings__item"
                role="button"
                aria-label={`查看订单 ${item.booking_no}`}
                data-testid="booking-item"
                onClick={() => setSelectedBookingId(item.id)}
              >
                <View className="bookings__item-head">
                  <View className="bookings__merchant-tile">夜</View>
                  <View className="bookings__item-head-main">
                    <Text className="bookings__booking-no">{item.booking_no}</Text>
                    <Text className="bookings__meta">下单时间：{formatDateTime(item.created_at)}</Text>
                  </View>
                  <Text
                    className={`bookings__status-tag ${itemStatusClass(item.status)}`}
                    data-testid="booking-item-status"
                  >
                    {bookingStatusLabel(item.status)}
                  </Text>
                </View>
                <View className="bookings__item-amount-row">
                  <Text className="bookings__meta">
                    {item.party_size} 人 · 菜品总额 {formatYuan(item.items_amount_fen ?? 0)}
                  </Text>
                  <Text className="bookings__amount">已付订金 {formatYuan(item.deposit_amount_fen ?? 0)}</Text>
                </View>
                {canShowQrHint ? (
                  <View className="bookings__qr-hint" data-testid="booking-item-redeem-hint">
                    <Text className="bookings__qr-hint-icon">▦</Text>
                    <Text className="bookings__qr-hint-text">
                      到店出示核销码，给商家扫码即可 · 动态码每 10 分钟刷新
                    </Text>
                  </View>
                ) : null}
                {item.status === 'pending_payment' ? (
                  <View className="bookings__pay-hint">
                    <Text className="bookings__pay-hint-text">请在支付截止前完成支付，超时订单将自动取消并释放席位。</Text>
                  </View>
                ) : null}
                <View className="bookings__item-actions">
                  <Text className="bookings__item-action-link">查看详情</Text>
                </View>
              </View>
            );
          })}
        </>
      ) : null}

      {selectedBookingId ? (
        <>
          {detailLoading && !detail ? (
            <View className="bookings__card" data-testid="booking-detail-loading">
              <Text className="bookings__status">正在加载订单详情…</Text>
            </View>
          ) : null}
          {detailError ? (
            <CustomerErrorNotice
              display={detailError}
              title="订单详情加载失败"
              onRetry={() => void loadDetail(selectedBookingId)}
            />
          ) : null}

          {detail && booking ? (
            <>
              {actionError ? <CustomerErrorNotice display={actionError} title="操作失败" /> : null}
              {actionSuccess ? <Notice variant="success" message={actionSuccess} testId="booking-action-success" /> : null}
              {actionInfo ? <Notice variant="info" message={actionInfo} testId="booking-action-info" /> : null}

              <View className="bookings__card" data-testid="booking-detail">
                <View className="bookings__row">
                  <Text className="bookings__title">订单详情</Text>
                  <Text className="bookings__status-tag" data-testid="booking-status">
                    {bookingStatusLabel(booking.status)}
                  </Text>
                </View>
                <Text className="bookings__meta" data-testid="booking-no">
                  订单号：{booking.booking_no}
                </Text>
                <Text className="bookings__meta">下单时间：{formatDateTime(booking.created_at)}</Text>
                <Text className="bookings__meta">用餐人数：{booking.party_size} 人</Text>
                {booking.contact_name ? (
                  <Text className="bookings__meta">
                    联系人：{booking.contact_name}
                    {booking.contact_phone ? `（${booking.contact_phone}）` : ''}
                  </Text>
                ) : null}
                {booking.remark ? <Text className="bookings__meta">备注：{booking.remark}</Text> : null}

                <View className="bookings__section" data-testid="booking-session-detail">
                  <Text className="bookings__section-title">场次信息</Text>
                  {sessionInfo?.title ? <Text className="bookings__meta">场次：{sessionInfo.title}</Text> : null}
                  {sessionInfo ? (
                    <>
                      <Text className="bookings__meta" data-testid="booking-session-time">
                        时间：{formatDateTime(sessionInfo.start_at)} - {formatTime(sessionInfo.end_at)}
                      </Text>
                      {sessionInfo.address ? (
                        <Text className="bookings__meta" data-testid="booking-session-address">
                          地点：{sessionInfo.address}
                        </Text>
                      ) : null}
                    </>
                  ) : (
                    <Text className="bookings__meta">场次 {booking.session_id}</Text>
                  )}
                </View>

                <View className="bookings__section" data-testid="booking-items">
                  <Text className="bookings__section-title">菜品明细</Text>
                  {(booking.items ?? []).map((item) => (
                    <View key={item.id} className="bookings__row" data-testid="booking-detail-item">
                      <Text className="bookings__meta">
                        {item.name} × {item.qty}
                      </Text>
                      <Text className="bookings__meta">{formatYuan(item.subtotal_fen)}</Text>
                    </View>
                  ))}
                  {(booking.items ?? []).length === 0 ? (
                    <Text className="bookings__meta">暂无菜品明细</Text>
                  ) : null}
                  <View className="bookings__totals">
                    <Text className="bookings__meta" data-testid="booking-items-amount">
                      菜品总额：{formatYuan(booking.items_amount_fen ?? 0)}
                    </Text>
                    <Text className="bookings__amount" data-testid="booking-deposit-amount">
                      订金：{formatYuan(booking.deposit_amount_fen ?? 0)}
                    </Text>
                    <Text className="bookings__meta" data-testid="booking-balance-amount">
                      到店尾款：{formatYuan(booking.payable_amount_fen ?? 0)}
                    </Text>
                    {booking.refunded_amount_fen ? (
                      <Text className="bookings__meta" data-testid="booking-refunded-amount">
                        已退款：{formatYuan(booking.refunded_amount_fen)}
                      </Text>
                    ) : null}
                  </View>
                </View>

                {detail.payment ? (
                  <View className="bookings__section" data-testid="booking-payment-info">
                    <Text className="bookings__section-title">支付信息</Text>
                    <Text className="bookings__meta">
                      渠道：{paymentProviderLabel(detail.payment.provider)}
                    </Text>
                    <Text className="bookings__meta">
                      支付金额：{formatYuan(detail.payment.amount_fen)}；状态：
                      {paymentStatusLabel(detail.payment.status)}
                    </Text>
                    {detail.payment.paid_at ? (
                      <Text className="bookings__meta">支付时间：{formatDateTime(detail.payment.paid_at)}</Text>
                    ) : null}
                  </View>
                ) : null}

                {refunds.length > 0 ? (
                  <View className="bookings__section" data-testid="booking-refunds">
                    <Text className="bookings__section-title">退款记录</Text>
                    {refunds.map((refund) => (
                      <View key={refund.id} className="bookings__refund" data-testid="refund-item">
                        <Text className="bookings__meta">
                          退款金额：{formatYuan(refund.amount_fen)}；状态：{refundStatusLabel(refund.status)}
                        </Text>
                        {refund.reason ? <Text className="bookings__meta">原因：{refund.reason}</Text> : null}
                      </View>
                    ))}
                  </View>
                ) : null}

                {booking.status === 'paid' ? (
                  <Notice
                    variant="info"
                    message="已支付订金，订单待商户接单；已可出示核销码，到店由店员核对订单并确认核销（不会自动核销）。"
                    testId="paid-wait-confirm-hint"
                  />
                ) : null}
                {booking.status === 'confirmed' ? (
                  <Text className="bookings__redeem-tip" data-testid="redeem-detail-hint">
                    请于开席前到店，向店员出示下方核销码，由店员核对并确认核销。
                  </Text>
                ) : null}
                {booking.status === 'pending_payment' && booking.expires_at ? (
                  <Notice
                    variant="warning"
                    message={`订单待支付，支付截止时间：${formatDateTime(booking.expires_at)}`}
                    testId="pending-payment-hint"
                  />
                ) : null}
                {booking.status === 'refund_pending' ? (
                  <Notice
                    variant="info"
                    message="退款处理中，商户或平台处理后将更新退款结果。"
                    testId="refund-pending-hint"
                  />
                ) : null}

                <View className="bookings__actions">
                  <AppButton
                    label="刷新订单"
                    variant="secondary"
                    testId="refresh-booking-detail"
                    disabled={detailLoading || actionBusy}
                    onClick={() => void reloadCurrent()}
                  />
                  {canGenerateRedeemCode(booking.status, Boolean(redemption)) ? (
                    <AppButton
                      label={actionBusy ? '获取中…' : '出示核销码'}
                      testId="redeem-code-button"
                      disabled={actionBusy}
                      onClick={() => void handleRedeemToken()}
                    />
                  ) : null}
                  {canReviewBooking(booking.status) && !review ? (
                    <AppButton label="去评价" testId="go-review" onClick={openReview} />
                  ) : null}
                  {canCustomerCancel(booking.status) && !showCancelPanel ? (
                    <AppButton
                      label="取消订单"
                      variant="danger"
                      testId="open-cancel-panel"
                      disabled={actionBusy}
                      onClick={() => setShowCancelPanel(true)}
                    />
                  ) : null}
                </View>

                {redeemToken ? (
                  <>
                    <RedeemCodeCard
                      token={redeemToken}
                      loading={actionBusy}
                      onRefresh={() => void refreshRedeemToken()}
                      statusLabel={booking.status === 'paid' ? '已支付 · 待接单' : '已确认 · 待到店'}
                    />
                    <AppButton
                      label="全屏出示核销码"
                      testId="open-fullscreen-redeem"
                      onClick={() => setShowFullscreen(true)}
                    />
                  </>
                ) : null}

                {showCancelPanel && canCustomerCancel(booking.status) ? (
                  <View className="bookings__cancel" data-testid="cancel-panel">
                    <Text className="bookings__section-title">取消订单</Text>
                    <Text className="bookings__hint">
                      取消将按订单规则快照处理退款；开席前通知商户取消可全额退还订金（爽约除外）。
                    </Text>
                    <Input
                      className="bookings__input"
                      name="cancel_reason"
                      value={cancelReason}
                      placeholder="取消原因（选填）"
                      maxlength={200}
                      nativeProps={{ 'aria-label': '取消原因', 'data-testid': 'cancel-reason-input' }}
                      onInput={(event) => setCancelReason(event.detail.value)}
                    />
                    <View className="bookings__actions">
                      <AppButton
                        label={actionBusy ? '取消中…' : '确认取消订单'}
                        variant="danger"
                        testId="cancel-booking-confirm"
                        disabled={actionBusy}
                        onClick={() => void handleCancel()}
                      />
                      <AppButton
                        label="暂不取消"
                        variant="secondary"
                        testId="cancel-booking-dismiss"
                        disabled={actionBusy}
                        onClick={() => {
                          setShowCancelPanel(false);
                          setCancelReason('');
                        }}
                      />
                    </View>
                  </View>
                ) : null}

                <RuleSnapshotCard snapshot={booking.rule_snapshot} testId="order-rule-snapshot" showDeductionNote />
              </View>

              {showChangeNotice ? (
                <View className="bookings__card bookings__change" data-testid="change-notice">
                  <Text className="bookings__section-title">地点/时间变更通知</Text>
                  <Text className="bookings__change-text">
                    商户已变更本场次的地点或时间，请确认知悉；如无法接受可申请全额退款。
                  </Text>
                  {sessionInfo?.address ? (
                    <Text className="bookings__meta" data-testid="change-notice-address">
                      变更后地点：{sessionInfo.address}
                    </Text>
                  ) : null}
                  {sessionInfo ? (
                    <Text className="bookings__meta" data-testid="change-notice-time">
                      变更后时间：{formatDateTime(sessionInfo.start_at)} - {formatTime(sessionInfo.end_at)}
                    </Text>
                  ) : null}
                  {hasRefundInProgress || booking.status === 'refund_pending' || booking.status === 'refunded' ? (
                    <Notice
                      variant="info"
                      message="订单已进入退款处理中，您仍可点击“确认知悉”关闭该通知。"
                      testId="change-refund-processing-hint"
                    />
                  ) : null}
                  <View className="bookings__actions">
                    <AppButton
                      label="确认知悉"
                      testId="acknowledge-change"
                      disabled={actionBusy}
                      onClick={() => void handleAcknowledge()}
                    />
                    <AppButton
                      label="申请退款"
                      variant="secondary"
                      testId="request-refund"
                      disabled={actionBusy}
                      onClick={() => void handleRequestRefund()}
                    />
                  </View>
                </View>
              ) : null}

              {redemption ? (
                <View className="bookings__card" data-testid="redemption-info">
                  <Text className="bookings__section-title">核销信息</Text>
                  <Text className="bookings__meta">核销时间：{formatDateTime(redemption.redeemed_at)}</Text>
                  {redemption.code ? <Text className="bookings__meta">核销码：{redemption.code}</Text> : null}
                </View>
              ) : null}

              {review ? (
                <View className="bookings__card" data-testid="review-summary">
                  <Text className="bookings__section-title">我的评价</Text>
                  <Text className="bookings__meta">评分：{review.rating} 星</Text>
                  {review.content ? <Text className="bookings__meta">内容：{review.content}</Text> : null}
                  {review.reply ? <Text className="bookings__meta">商户回复：{review.reply}</Text> : null}
                </View>
              ) : null}
            </>
          ) : null}
        </>
      ) : null}

      {showFullscreen && redeemToken && booking ? (
        <View className="redeem-fullscreen" data-testid="redeem-fullscreen">
          <View className="redeem-fullscreen__top">
            <View
              className="redeem-fullscreen__close"
              role="button"
              aria-label="关闭全屏核销码"
              data-testid="close-fullscreen-redeem"
              onClick={() => setShowFullscreen(false)}
            >
              <Text>×</Text>
            </View>
            <Text className="redeem-fullscreen__title">出示核销码</Text>
            <View className="redeem-fullscreen__close" />
          </View>
          <Text className="redeem-fullscreen__merchant">{sessionInfo?.title || `订单 ${booking.booking_no}`}</Text>
          <Text className="redeem-fullscreen__meta">
            {booking.party_size} 人 · 订金已付 {formatYuan(booking.deposit_amount_fen ?? 0)}
          </Text>
          <View className="redeem-fullscreen__card">
            <QrCode value={redeemToken.qr_payload} size={260} testId="fullscreen-redeem-qr" />
          </View>
          <Text className="redeem-fullscreen__tip">请调高屏幕亮度，将二维码对准店员的扫码设备</Text>
          <View className="redeem-fullscreen__order">
            <Text className="redeem-fullscreen__order-label">无法扫码？向店员提供订单号</Text>
            <Text className="redeem-fullscreen__order-no" data-testid="fullscreen-order-no">
              {booking.booking_no}
            </Text>
            <AppButton label="复制订单号" variant="secondary" testId="copy-order-no" onClick={handleCopyOrderNo} />
            {copyNotice ? <Text className="redeem-fullscreen__copy">{copyNotice}</Text> : null}
          </View>
          <Text className="redeem-fullscreen__safety">
            核销码 10 分钟内有效，请勿截图或转发给他人；过期后点击下方按钮刷新。
          </Text>
          <View className="redeem-fullscreen__bottom">
            <AppButton
              label={actionBusy ? '刷新中…' : '刷新核销码'}
              testId="fullscreen-redeem-refresh"
              disabled={actionBusy}
              onClick={() => void refreshRedeemToken()}
            />
          </View>
        </View>
      ) : null}
    </View>
  );
}
