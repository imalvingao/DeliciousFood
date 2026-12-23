import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import Taro, { useRouter } from '@tarojs/taro';
import { View, Text } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import {
  buildRedeemRequest,
  extractRedeemCodeFromScan,
  formatDateTime,
  formatYuan,
  isPaidAwaitingConfirm,
  merchantBookingStatusLabel,
} from '../../../config/merchant';
import {
  MERCHANT_DASHBOARD_ROUTE_PATH,
  MERCHANT_REDEEM_CONFIRM_ROUTE_PATH,
  buildRedeemConfirmPath,
  getRoute,
} from '../../../config/routes';
import { roleLabel } from '../../../config/roles';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isApiErrorCode,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  confirmMerchantOrder,
  getBookingDetail,
  lookupRedemption,
  redeemMerchant,
  type Booking,
  type RedeemBookingResponse,
  type RedemptionLookupResponse,
} from '../../../services/merchant-trade';
import { safeNavigate, safeNavigateBack, safeRedirect } from '../../../services/navigation';
import './index.css';

const route = getRoute(MERCHANT_REDEEM_CONFIRM_ROUTE_PATH);

const MANUAL_REDEEM_PATH = '/pages/merchant/redeem/index';
const STEP_LABELS = ['扫码打开', '核对订单', '确认核销'];
const VERIFICATION_CLOCK_TOLERANCE_MS = 5000;

interface PendingRedeemAttempt {
  method: 'confirm_redeem' | 'redeem';
  attemptedAt: number;
  display: ApiErrorDisplay;
}

function maskCustomerName(name?: string | null): string {
  const value = (name ?? '').trim();
  if (!value) {
    return '—';
  }
  return value.length <= 1 ? `${value}*` : `${value.slice(0, 1)}**`;
}

function maskCustomerPhone(phone?: string | null): string {
  const value = (phone ?? '').trim();
  if (!value) {
    return '—';
  }
  if (value.includes('*')) {
    return value;
  }
  if (value.length >= 7) {
    return `${value.slice(0, 3)}****${value.slice(-4)}`;
  }
  return '****';
}

function isUncertainError(error: unknown, display: ApiErrorDisplay): boolean {
  if (isApiErrorCode(error, 'NETWORK_ERROR')) {
    return true;
  }
  if (display.code === 'NETWORK_ERROR' || display.code === 'INTERNAL_ERROR' || display.code === 'DEPENDENCY_UNAVAILABLE') {
    return true;
  }
  return typeof display.status === 'number' && display.status >= 500;
}

function RedeemConfirmContent({ initialCode }: { initialCode: string }) {
  const auth = useAuth();
  const [code, setCode] = useState(initialCode);
  const [lookup, setLookup] = useState<RedemptionLookupResponse | null>(null);
  const [result, setResult] = useState<RedeemBookingResponse | null>(null);
  const [successMethod, setSuccessMethod] = useState<'confirm_redeem' | 'redeem'>('redeem');
  const [lookupError, setLookupError] = useState<ApiErrorDisplay | null>(null);
  const [actionError, setActionError] = useState<ApiErrorDisplay | null>(null);
  const [duplicate, setDuplicate] = useState<ApiErrorDisplay | null>(null);
  const [operatorUnconfirmed, setOperatorUnconfirmed] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const [noticeText, setNoticeText] = useState('');
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [busyAction, setBusyAction] = useState<'redeem' | 'accept' | 'verify' | null>(null);
  const [acceptedNotice, setAcceptedNotice] = useState('');
  const [verifiedByLookup, setVerifiedByLookup] = useState(false);
  const [step, setStep] = useState(1);
  const busyRef = useRef(false);
  const lookupSeq = useRef(0);
  const pendingAttemptRef = useRef<PendingRedeemAttempt | null>(null);

  const merchantName = auth.merchantAccess.merchantName || auth.merchantAccess.merchantId || '当前商户';
  const accountName = auth.user?.nickname?.trim() || auth.user?.phone_masked || '已登录账号';
  const roleText = auth.merchantAccess.role ? roleLabel(auth.merchantAccess.role) : '商户成员';

  const booking: Booking | null = lookup?.booking ?? null;
  const paidAwaitingConfirm = lookup ? isPaidAwaitingConfirm(lookup) : false;
  const canRedeem = Boolean(lookup?.can_redeem) && booking?.status === 'confirmed';
  const isRedeemedLookup = booking?.status === 'redeemed';
  const canAct = Boolean(booking) && (canRedeem || paidAwaitingConfirm) && !isRedeemedLookup;

  const resetActionState = useCallback(() => {
    pendingAttemptRef.current = null;
    setActionError(null);
    setDuplicate(null);
    setOperatorUnconfirmed(false);
    setUncertain(false);
    setNoticeText('');
    setAcceptedNotice('');
    setResult(null);
    setVerifiedByLookup(false);
  }, []);

  const applyVerifiedOutcome = useCallback(
    async (verified: RedemptionLookupResponse, attempt: PendingRedeemAttempt) => {
      const verifiedBooking = verified.booking;
      setLookup(verified);
      setLookupError(null);
      setNoticeText('');
      if (!verifiedBooking || verifiedBooking.status !== 'redeemed') {
        setUncertain(false);
        setResult(null);
        setDuplicate(null);
        setOperatorUnconfirmed(false);
        setVerifiedByLookup(false);
        setActionError({
          ...attempt.display,
          message: '网络异常，重新查询后订单仍未核销；请确认网络后重试。',
        });
        pendingAttemptRef.current = null;
        return;
      }

      // 查询核销详情以核对实际操作人与时间，避免把同商户其他成员已完成的核销误判为本次新成功。
      let redemption: { redeemed_by?: string; redeemed_at?: string } | null = null;
      let detailFailed = false;
      try {
        const detail = await getBookingDetail(verifiedBooking.id);
        redemption = detail.redemption ?? null;
      } catch (caught) {
        if (isSessionExpiredError(caught)) {
          auth.clearSession();
          return;
        }
        // 详情读取失败时只保留查询结果中的核销时间，无法确认实际操作人。
        detailFailed = true;
      }

      const redeemedAt = redemption?.redeemed_at || verifiedBooking.redeemed_at || '';
      const redeemedBy = redemption?.redeemed_by || '';
      const currentUserId = auth.user?.id ?? '';
      const redeemedMs = redeemedAt ? Date.parse(redeemedAt) : Number.NaN;
      const byOtherOperator = Boolean(redeemedBy && currentUserId && redeemedBy !== currentUserId);
      const redeemedBeforeAttempt =
        Number.isFinite(redeemedMs) && redeemedMs < attempt.attemptedAt - VERIFICATION_CLOCK_TOLERANCE_MS;
      // 仅当详情读取成功、有明确操作人且时间可判定时，才允许视为本次操作人的核销结果。
      const operatorConfirmed = Boolean(!detailFailed && redemption && redeemedBy && currentUserId);
      const timeConfirmed = Number.isFinite(redeemedMs);

      setUncertain(false);
      setActionError(null);
      setLookupError(null);
      if (byOtherOperator || redeemedBeforeAttempt) {
        setOperatorUnconfirmed(false);
        setResult(null);
        setVerifiedByLookup(false);
        setSuccessMethod(attempt.method);
        setDuplicate({
          ...attempt.display,
          code: 'ALREADY_REDEEMED',
          message: byOtherOperator
            ? `订单 ${verifiedBooking.booking_no}${
                redeemedAt ? ` 已由同商户其他成员于 ${formatDateTime(redeemedAt)}` : ' 已由同商户其他成员'
              }完成核销，本次不会重复核销。`
            : `订单 ${verifiedBooking.booking_no} 已在本次操作前完成核销，本次不会重复核销。`,
        });
        setStep(3);
        pendingAttemptRef.current = null;
        return;
      }

      if (!operatorConfirmed || !timeConfirmed) {
        // 证据不足（例如详情读取失败且核销时间落在本次尝试附近）：
        // 不判为本次成功、不将当前账号补记为操作人，也不重复提交，仅展示中性待确认结果。
        setResult(null);
        setDuplicate(null);
        setVerifiedByLookup(false);
        setSuccessMethod(attempt.method);
        setOperatorUnconfirmed(true);
        setStep(3);
        // 保留 pendingAttemptRef，允许通过“重新查询订单状态”继续查明。
        return;
      }

      setOperatorUnconfirmed(false);
      setDuplicate(null);
      setSuccessMethod(attempt.method);
      setVerifiedByLookup(true);
      setResult({
        booking: verifiedBooking,
        redemption: {
          id: `lookup-${verifiedBooking.id}`,
          booking_id: verifiedBooking.id,
          redeemed_by: redeemedBy,
          redeemed_at: redeemedAt,
        },
      });
      setStep(3);
      pendingAttemptRef.current = null;
    },
    [auth],
  );

  const runLookup = useCallback(
    async (targetCode: string, options?: { silent?: boolean }) => {
      const value = targetCode.trim();
      if (!value) {
        setLookupError({ code: 'VALIDATION_FAILED', message: '缺少核销凭证，请重新扫码或手工输入', fieldErrors: [] });
        return;
      }
      const seq = ++lookupSeq.current;
      if (!options?.silent) {
        setLoading(true);
        setLookup(null);
        resetActionState();
      }
      setLookupError(null);
      try {
        const data = await lookupRedemption(value);
        if (seq !== lookupSeq.current) {
          return;
        }
        if (data.booking?.status === 'redeemed') {
          setStep(3);
        } else {
          setStep(2);
        }
        setLookup(data);
        setUncertain(false);
      } catch (caught) {
        if (seq !== lookupSeq.current) {
          return;
        }
        if (isSessionExpiredError(caught)) {
          auth.clearSession();
          return;
        }
        setLookupError(describeApiError(caught));
      } finally {
        if (seq === lookupSeq.current) {
          setLoading(false);
        }
      }
    },
    [auth, resetActionState],
  );

  useEffect(() => {
    if (initialCode.trim()) {
      void runLookup(initialCode);
    }
    // 仅在进入页面时按落地 code 查询一次；后续扫码/重试由用户动作触发。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handleScan = useCallback(async () => {
    setNoticeText('');
    try {
      const res = await Taro.scanCode({ onlyFromCamera: false, scanType: ['qrCode'] });
      const parsed = extractRedeemCodeFromScan(res?.result ?? '');
      if (!parsed) {
        setNoticeText('未识别到有效的核销码，请让顾客刷新二维码后重试，或改用订单号手工输入。');
        return;
      }
      setCode(parsed);
      setStep(1);
      await runLookup(parsed);
    } catch (caught) {
      const message = String((caught as { errMsg?: string })?.errMsg ?? '');
      if (/cancel/i.test(message)) {
        setNoticeText('已取消扫码；可随时重新扫码或手工输入订单号。');
        return;
      }
      setNoticeText('扫码失败，请检查相机权限后重试，或改用手工输入。');
    }
  }, [runLookup]);

  const handleRedeem = useCallback(async () => {
    const value = code.trim();
    if (!value || !lookup || !canAct) {
      return;
    }
    if (busyRef.current) {
      setNoticeText('正在处理，请勿重复提交。');
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setBusyAction('redeem');
    setActionError(null);
    setDuplicate(null);
    setOperatorUnconfirmed(false);
    setUncertain(false);
    setNoticeText('');
    setResult(null);
    const confirmOrder = paidAwaitingConfirm;
    const attemptedAt = Date.now();
    try {
      const data = await redeemMerchant(buildRedeemRequest(value, confirmOrder ? { confirmOrder: true } : undefined));
      pendingAttemptRef.current = null;
      setVerifiedByLookup(false);
      setSuccessMethod(confirmOrder ? 'confirm_redeem' : 'redeem');
      setResult(data);
      setLookup({ booking: data.booking, can_redeem: false, requires_order_confirm: false });
      setStep(3);
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      const display = describeApiError(caught);
      if (
        isApiErrorCode(caught, 'ALREADY_REDEEMED') ||
        display.code === 'ALREADY_REDEEMED' ||
        (display.status === 409 && display.message.includes('已核销'))
      ) {
        pendingAttemptRef.current = null;
        setVerifiedByLookup(false);
        setDuplicate({ ...display, code: display.code || 'ALREADY_REDEEMED' });
        setLookup((prev) => {
          if (!prev) return prev;
          return {
            ...prev,
            can_redeem: false,
            requires_order_confirm: false,
            booking: { ...prev.booking, status: 'redeemed' },
            reason: '订单已核销，不可重复核销',
          };
        });
        setStep(3);
        return;
      }
      if (isUncertainError(caught, display)) {
        // 网络/服务端异常时结果不确定：先重新查询真实订单状态，绝不直接展示成功。
        const attempt: PendingRedeemAttempt = {
          method: confirmOrder ? 'confirm_redeem' : 'redeem',
          attemptedAt,
          display,
        };
        pendingAttemptRef.current = attempt;
        setUncertain(true);
        setActionError({
          ...display,
          message: '网络异常，核销结果核实中；正在重新查询订单状态，请勿重复提交。',
        });
        try {
          const verified = await lookupRedemption(value);
          await applyVerifiedOutcome(verified, attempt);
        } catch (verifyCaught) {
          if (isSessionExpiredError(verifyCaught)) {
            auth.clearSession();
            return;
          }
          setActionError({
            ...display,
            message: '网络异常，核销结果核实中；请稍后点击“重新查询订单状态”，切勿重复提交。',
          });
        }
        return;
      }
      pendingAttemptRef.current = null;
      setActionError(display);
    } finally {
      busyRef.current = false;
      setBusy(false);
      setBusyAction(null);
    }
  }, [applyVerifiedOutcome, auth, canAct, code, lookup, paidAwaitingConfirm]);

  const handleAcceptOnly = useCallback(async () => {
    if (!booking || busyRef.current) {
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setBusyAction('accept');
    setActionError(null);
    setNoticeText('');
    try {
      const updated = await confirmMerchantOrder(booking.id);
      setLookup({
        booking: updated,
        can_redeem: updated.status === 'confirmed',
        requires_order_confirm: false,
        reason: updated.status === 'confirmed' ? undefined : '订单状态已变化，请重新核对',
      });
      setAcceptedNotice('已确认接单，尚未核销；顾客到店后请再次点击“确认核销”。');
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      setActionError(describeApiError(caught));
    } finally {
      busyRef.current = false;
      setBusy(false);
      setBusyAction(null);
    }
  }, [auth, booking]);

  const handleRetryVerify = useCallback(async () => {
    const value = code.trim();
    if (!value || busyRef.current) {
      return;
    }
    const attempt = pendingAttemptRef.current;
    busyRef.current = true;
    setBusy(true);
    setBusyAction('verify');
    try {
      const verified = await lookupRedemption(value);
      if (attempt) {
        await applyVerifiedOutcome(verified, attempt);
      } else {
        setLookup(verified);
        setLookupError(null);
        setUncertain(false);
        setActionError(null);
        setOperatorUnconfirmed(false);
        setResult(null);
        setVerifiedByLookup(false);
        setStep(verified.booking?.status === 'redeemed' ? 3 : 2);
      }
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      const display = describeApiError(caught);
      setUncertain(true);
      setActionError({
        ...display,
        message: '网络异常，核销结果仍待核实；重新查询失败，请稍后再试，切勿重复提交。',
      });
    } finally {
      busyRef.current = false;
      setBusy(false);
      setBusyAction(null);
    }
  }, [applyVerifiedOutcome, auth, code]);

  const handleSwitchAccount = useCallback(() => {
    void auth.signOut();
  }, [auth]);

  const handleDismiss = useCallback(() => {
    safeNavigateBack(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`);
  }, []);

  const itemsSummary = useMemo(() => {
    const items = booking?.items ?? [];
    if (items.length === 0) {
      return '菜品明细以订单为准';
    }
    return items
      .map((item) => `${item.name ?? '菜品'}×${item.qty ?? 1}`)
      .join('、');
  }, [booking]);

  const statusText = booking ? merchantBookingStatusLabel(booking.status) : '—';

  return (
    <MerchantPageShell
      title={route.title}
      testId="redeem-confirm-page"
      description="微信扫码或手工输入后，先核对订单信息，再由商户点击确认核销；扫码本身不会自动核销。"
    >
      <View className="redeem-confirm__context" data-testid="redeem-confirm-context">
        <View className="redeem-confirm__context-main">
          <Text className="redeem-confirm__context-merchant" data-testid="redeem-confirm-merchant">
            {merchantName}
          </Text>
          <Text className="redeem-confirm__context-account" data-testid="redeem-confirm-account">
            操作人：{accountName} · {roleText}
          </Text>
        </View>
        <AppButton
          label="切换账号"
          variant="text"
          testId="redeem-confirm-switch-account"
          disabled={busy}
          onClick={handleSwitchAccount}
        />
      </View>

      <View className="redeem-confirm__steps" data-testid="redeem-confirm-steps">
        {STEP_LABELS.map((label, index) => {
          const indexValue = index + 1;
          const stateClass =
            indexValue === step ? 'is-active' : indexValue < step ? 'is-done' : 'is-todo';
          return (
            <View key={label} className={`redeem-confirm__step ${stateClass}`}>
              <Text className="redeem-confirm__step-index">{indexValue}</Text>
              <Text className="redeem-confirm__step-label">{label}</Text>
            </View>
          );
        })}
      </View>

      <Notice
        variant="info"
        title="扫码不会自动核销"
        message="顾客出示二维码后，请先核对订单号、就餐时间与人数，再点击确认核销；重复扫码不会重复扣减。"
        testId="redeem-confirm-safety-note"
      />

      {noticeText ? (
        <Notice variant="warning" title="提示" message={noticeText} testId="redeem-confirm-scan-notice" />
      ) : null}

      {!code ? (
        <View className="redeem-confirm__card" data-testid="redeem-confirm-entry">
          <Text className="redeem-confirm__card-title">请扫描顾客的核销二维码</Text>
          <Text className="redeem-confirm__card-desc">
            若顾客无法打开二维码，可让顾客提供订单号，或由商户手工输入订单号/核销凭证。
          </Text>
          <View className="redeem-confirm__actions">
            <AppButton label="扫一扫" testId="redeem-confirm-scan" disabled={busy} onClick={() => void handleScan()} />
            <AppButton
              label="手工输入"
              variant="secondary"
              testId="redeem-confirm-manual"
              disabled={busy}
              onClick={() => safeNavigate(MANUAL_REDEEM_PATH)}
            />
          </View>
        </View>
      ) : (
        <View className="redeem-confirm__card" data-testid="redeem-confirm-code-card">
          <Text className="redeem-confirm__card-title">当前核销凭证</Text>
          <Text className="redeem-confirm__code" data-testid="redeem-confirm-code">
            {code.length > 36 ? `${code.slice(0, 18)}…${code.slice(-10)}` : code}
          </Text>
          <View className="redeem-confirm__actions">
            <AppButton
              label="重新扫码"
              variant="secondary"
              testId="redeem-confirm-rescan"
              disabled={busy}
              onClick={() => void handleScan()}
            />
            <AppButton
              label="手工输入"
              variant="text"
              testId="redeem-confirm-manual"
              disabled={busy}
              onClick={() => safeNavigate(MANUAL_REDEEM_PATH)}
            />
          </View>
        </View>
      )}

      {loading ? (
        <Notice variant="info" title="正在核对订单…" message="请稍候，正在查询订单是否可核销。" testId="redeem-confirm-loading" />
      ) : null}

      {lookupError ? (
        <View className="redeem-confirm__error" data-testid="redeem-confirm-error-wrap">
          <Notice
            variant="error"
            title="无法核对订单"
            message={
              lookupError.code === 'NETWORK_ERROR'
                ? '网络异常，无法查询订单，请检查网络后重试。'
                : lookupError.message
            }
            code={lookupError.code}
            testId="redeem-confirm-error"
          />
          <View className="redeem-confirm__actions">
            <AppButton
              label="重试查询"
              variant="secondary"
              testId="redeem-confirm-retry"
              disabled={busy || !code.trim()}
              onClick={() => void runLookup(code)}
            />
            <AppButton
              label="重新扫码"
              testId="redeem-confirm-rescan"
              disabled={busy}
              onClick={() => void handleScan()}
            />
          </View>
        </View>
      ) : null}

      {result ? (
        <View className="redeem-confirm__card redeem-confirm__card--success" data-testid="redeem-confirm-success">
          <View className="redeem-confirm__success-icon">
            <Text className="redeem-confirm__success-icon-text">✓</Text>
          </View>
          <Text className="redeem-confirm__success-title">核销成功</Text>
          <Text className="redeem-confirm__success-desc" data-testid="redeem-confirm-success-notice">
            {verifiedByLookup
              ? `订单 ${result.booking.booking_no} 已完成核销；本次提交响应丢失，已通过重新查询确认最终结果，不会重复提交或重复扣减。如非本次操作完成，可能为同商户其他成员同时核销。`
              : `订单 ${result.booking.booking_no} 已完成核销，顾客端订单状态已同步更新为“已核销”。`}
          </Text>
          <View className="redeem-confirm__summary">
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">核销时间</Text>
              <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-success-time">
                {formatDateTime(result.redemption.redeemed_at || result.booking.redeemed_at)}
              </Text>
            </View>
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">核销方式</Text>
              <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-success-method">
                {successMethod === 'confirm_redeem' ? '确认接单并核销' : '扫码确认核销'}
                {verifiedByLookup ? '（响应丢失，经重新查询确认）' : ''}
              </Text>
            </View>
            {verifiedByLookup ? (
              <View className="redeem-confirm__row">
                <Text className="redeem-confirm__row-label">结果确认</Text>
                <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-verified-note">
                  重新查询订单状态确认已核销，未重复提交
                </Text>
              </View>
            ) : null}
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">操作人</Text>
              <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-success-operator">
                {accountName}（{roleText}）
              </Text>
            </View>
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">订单金额</Text>
              <Text className="redeem-confirm__row-value">
                订金 {formatYuan(result.booking.deposit_amount_fen ?? result.booking.payable_amount_fen)} · 尾款{' '}
                {formatYuan(
                  Math.max(
                    0,
                    (result.booking.items_amount_fen ?? 0) -
                      (result.booking.deposit_amount_fen ?? result.booking.payable_amount_fen ?? 0),
                  ),
                )}
              </Text>
            </View>
          </View>
          <View className="redeem-confirm__actions">
            <AppButton
              label="继续扫码"
              testId="redeem-confirm-continue-scan"
              disabled={busy}
              onClick={() => void handleScan()}
            />
            <AppButton
              label="返回工作台"
              variant="secondary"
              testId="redeem-confirm-back-dashboard"
              onClick={() => safeRedirect(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`)}
            />
          </View>
        </View>
      ) : null}

      {duplicate ? (
        <View className="redeem-confirm__card redeem-confirm__card--warning" data-testid="redeem-confirm-redeemed">
          <Notice
            variant="warning"
            title="该订单已核销，不可重复核销"
            message={duplicate.message}
            code={duplicate.code || 'ALREADY_REDEEMED'}
            testId="redeem-confirm-redeemed-notice"
          />
          <View className="redeem-confirm__actions">
            <AppButton
              label="继续扫码"
              testId="redeem-confirm-continue-scan"
              onClick={() => void handleScan()}
            />
            <AppButton
              label="返回工作台"
              variant="secondary"
              testId="redeem-confirm-back-dashboard"
              onClick={() => safeRedirect(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`)}
            />
          </View>
        </View>
      ) : null}

      {operatorUnconfirmed ? (
        <View
          className="redeem-confirm__card redeem-confirm__card--warning"
          data-testid="redeem-confirm-operator-unconfirmed"
        >
          <Notice
            variant="warning"
            title="订单已核销、操作人待确认"
            message={`订单 ${booking?.booking_no ?? ''} 已核销，但订单详情读取失败或缺少操作人信息，暂时无法确认实际操作人；系统不会将当前账号补记为操作人，也不会重复提交核销。可点击“重新查询订单状态”继续查明。`}
            testId="redeem-confirm-operator-unconfirmed-notice"
          />
          {actionError ? (
            <Notice
              variant="error"
              title="重新查询失败"
              message={actionError.message}
              code={actionError.code}
              testId="redeem-confirm-operator-unconfirmed-error"
            />
          ) : null}
          <View className="redeem-confirm__actions">
            <AppButton
              label={busyAction === 'verify' ? '正在查询…' : '重新查询订单状态'}
              testId="redeem-confirm-verify-retry"
              disabled={busy}
              onClick={() => void handleRetryVerify()}
            />
            <AppButton
              label="查看订单列表"
              variant="secondary"
              testId="redeem-confirm-operator-unconfirmed-orders"
              disabled={busy}
              onClick={() => safeNavigate('/pages/merchant/orders/index')}
            />
            <AppButton
              label="返回工作台"
              variant="text"
              testId="redeem-confirm-back-dashboard"
              onClick={() => safeRedirect(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`)}
            />
          </View>
        </View>
      ) : null}

      {lookup && isRedeemedLookup && !result && !duplicate && !operatorUnconfirmed && !uncertain ? (
        <View className="redeem-confirm__card redeem-confirm__card--warning" data-testid="redeem-confirm-redeemed">
          <Notice
            variant="warning"
            title="该订单已核销"
            message={`订单 ${booking?.booking_no ?? ''}${
              booking?.redeemed_at ? ` 已于 ${formatDateTime(booking.redeemed_at)} 完成核销` : '已完成核销'
            }，不可重复核销。`}
            testId="redeem-confirm-redeemed-notice"
          />
          <View className="redeem-confirm__actions">
            <AppButton label="继续扫码" testId="redeem-confirm-continue-scan" onClick={() => void handleScan()} />
            <AppButton
              label="返回工作台"
              variant="secondary"
              testId="redeem-confirm-back-dashboard"
              onClick={() => safeRedirect(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`)}
            />
          </View>
        </View>
      ) : null}

      {lookup && booking && !result && !duplicate && !operatorUnconfirmed ? (
        <View className="redeem-confirm__card" data-testid="redeem-confirm-result">
          <View className="redeem-confirm__result-head">
            <View className="redeem-confirm__result-title-wrap">
              <Text className="redeem-confirm__card-title" data-testid="redeem-confirm-booking-no">
                {booking.booking_no}
              </Text>
              <Text className="redeem-confirm__card-sub">订单核对</Text>
            </View>
            <Text
              className={`redeem-confirm__status ${
                canRedeem ? 'is-ok' : paidAwaitingConfirm ? 'is-warn' : isRedeemedLookup ? 'is-muted' : 'is-danger'
              }`}
              data-testid="redeem-confirm-status"
            >
              {statusText}
            </Text>
          </View>

          <View className="redeem-confirm__summary">
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">顾客</Text>
              <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-customer">
                {maskCustomerName(booking.contact_name)} · {maskCustomerPhone(booking.contact_phone)}
              </Text>
            </View>
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">人数</Text>
              <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-party">
                {booking.party_size} 人
              </Text>
            </View>
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">菜品</Text>
              <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-items">
                {itemsSummary}
              </Text>
            </View>
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">已付订金</Text>
              <Text className="redeem-confirm__row-value redeem-confirm__money" data-testid="redeem-confirm-deposit">
                {formatYuan(booking.deposit_amount_fen ?? booking.payable_amount_fen)}
              </Text>
            </View>
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">到店尾款</Text>
              <Text className="redeem-confirm__row-value redeem-confirm__money" data-testid="redeem-confirm-balance">
                {formatYuan(
                  Math.max(
                    0,
                    (booking.items_amount_fen ?? 0) -
                      (booking.deposit_amount_fen ?? booking.payable_amount_fen ?? 0),
                  ),
                )}
              </Text>
            </View>
            <View className="redeem-confirm__row">
              <Text className="redeem-confirm__row-label">菜品总额</Text>
              <Text className="redeem-confirm__row-value" data-testid="redeem-confirm-total">
                {formatYuan(booking.items_amount_fen ?? booking.payable_amount_fen)}
              </Text>
            </View>
          </View>

          {isRedeemedLookup ? null : (
            <View className="redeem-confirm__checks" data-testid="redeem-confirm-check-list">
              <Text className="redeem-confirm__checks-title">核销前核对</Text>
              <Text className="redeem-confirm__check-item" data-testid="redeem-confirm-check-deposit">
                ✓ 订金已支付（仅订金，非全款）
              </Text>
              <Text className="redeem-confirm__check-item" data-testid="redeem-confirm-check-status">
                {canRedeem
                  ? '✓ 订单已接单，可确认核销'
                  : paidAwaitingConfirm
                    ? '! 订单已支付但尚未接单：需先确认接单，再完成核销'
                    : `! 当前状态不可核销：${lookup.reason || statusText}`}
              </Text>
              <Text className="redeem-confirm__check-item" data-testid="redeem-confirm-check-unused">
                ✓ 尚未核销（重复提交仅会成功一次）
              </Text>
            </View>
          )}

          {paidAwaitingConfirm ? (
            <Notice
              variant="warning"
              title="订单待接单，需显式确认接单"
              message="该订单已支付订金但尚未接单。点击“确认接单并核销”后，服务端会在同一事务内先接单再完成核销；本页面不会自动接单或自动核销。若顾客尚未到店，可先点击“仅确认接单”。"
              testId="redeem-confirm-requires-order"
            />
          ) : null}

          {!canRedeem && !paidAwaitingConfirm && !isRedeemedLookup ? (
            <Notice
              variant="error"
              title="当前订单不可核销"
              message={lookup.reason || '订单状态不支持核销，请核对订单状态后重试。'}
              testId="redeem-confirm-blocked"
            />
          ) : null}

          {acceptedNotice ? (
            <Notice variant="success" title="已接单" message={acceptedNotice} testId="redeem-confirm-accepted" />
          ) : null}

          {uncertain ? (
            <Notice
              variant="warning"
              title="核销结果核实中"
              message="请勿重复提交；可点击“重新查询订单状态”核对最终结果。"
              testId="redeem-confirm-uncertain"
            />
          ) : null}

          {actionError ? (
            <Notice
              variant="error"
              title="核销失败"
              message={actionError.message}
              code={actionError.code}
              testId="redeem-confirm-action-error"
            />
          ) : null}

          {uncertain ? (
            <View className="redeem-confirm__actions">
              <AppButton
                label={busyAction === 'verify' ? '正在查询…' : '重新查询订单状态'}
                testId="redeem-confirm-verify-retry"
                disabled={busy}
                onClick={() => void handleRetryVerify()}
              />
              <AppButton
                label="返回工作台"
                variant="secondary"
                testId="redeem-confirm-back-dashboard"
                onClick={() => safeRedirect(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`)}
              />
            </View>
          ) : canAct ? (
            <View className="redeem-confirm__actions redeem-confirm__actions--primary">
              <AppButton
                label={
                  busyAction === 'redeem'
                    ? '正在核销…'
                    : paidAwaitingConfirm
                      ? '确认接单并核销'
                      : '确认核销'
                }
                testId="redeem-confirm-submit"
                disabled={busy}
                onClick={() => void handleRedeem()}
              />
              {paidAwaitingConfirm ? (
                <AppButton
                  label={busyAction === 'accept' ? '正在接单…' : '仅确认接单'}
                  variant="secondary"
                  testId="redeem-confirm-accept-only"
                  disabled={busy}
                  onClick={() => void handleAcceptOnly()}
                />
              ) : null}
              <AppButton
                label="暂不核销"
                variant="text"
                testId="redeem-confirm-dismiss"
                disabled={busy}
                onClick={handleDismiss}
              />
            </View>
          ) : (
            <View className="redeem-confirm__actions">
              <AppButton label="重新扫码" testId="redeem-confirm-rescan" onClick={() => void handleScan()} />
              <AppButton
                label="手工输入"
                variant="secondary"
                testId="redeem-confirm-manual"
                onClick={() => safeNavigate(MANUAL_REDEEM_PATH)}
              />
              <AppButton
                label="返回工作台"
                variant="text"
                testId="redeem-confirm-back-dashboard"
                onClick={() => safeRedirect(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`)}
              />
            </View>
          )}
        </View>
      ) : null}
    </MerchantPageShell>
  );
}

/**
 * 扫码落地页（I74-185）：
 * - 支持微信扫码打开 `pages/merchant/redeem-confirm/index?code=...`；
 * - 未登录由 RouteGuard 跳转商户登录并保留 code，登录后回跳本页；
 * - 展示订单后需商户显式点击确认核销；paid 待接单需显式确认接单并核销，绝不自动接单。
 */
export default function MerchantRedeemConfirmPage() {
  const router = useRouter<{ code?: string }>();
  const rawCode = typeof router.params?.code === 'string' ? router.params.code : '';
  const initialCode = rawCode.trim();
  const entryPath = initialCode ? buildRedeemConfirmPath(initialCode) : route.path;

  return (
    <RouteGuard route={route} entryPath={entryPath}>
      <RedeemConfirmContent initialCode={initialCode} />
    </RouteGuard>
  );
}
