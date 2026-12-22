import { useRef, useState } from 'react';
import { useRouter } from '@tarojs/taro';
import { View, Text } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import {
  BOOKING_STATUS_LABELS,
  REDEEM_CODE_MAX_LENGTH,
  buildRedeemRequest,
  formatDateTime,
  statusLabel,
} from '../../../config/merchant';
import { getRoute } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isApiErrorCode,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  lookupRedemption,
  redeemMerchant,
  type RedemptionLookupResponse,
  type RedeemBookingResponse,
} from '../../../services/merchant-trade';
import './index.css';

const route = getRoute('pages/merchant/redeem/index');

function RedeemContent() {
  const auth = useAuth();
  const router = useRouter();
  const initialCode = typeof router.params?.code === 'string' ? router.params.code : '';
  const [code, setCode] = useState(initialCode);
  const [lookup, setLookup] = useState<RedemptionLookupResponse | null>(null);
  const [result, setResult] = useState<RedeemBookingResponse | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [duplicate, setDuplicate] = useState<ApiErrorDisplay | null>(null);
  const [concurrencyNotice, setConcurrencyNotice] = useState('');
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);

  async function handleLookup() {
    const value = code.trim();
    if (!value) {
      setError({ code: 'VALIDATION_FAILED', message: '请输入订单号或核销凭证', fieldErrors: [] });
      return;
    }
    if (busyRef.current) {
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError(null);
    setDuplicate(null);
    setConcurrencyNotice('');
    try {
      const data = await lookupRedemption(value);
      setLookup(data);
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      setError(describeApiError(caught));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  async function handleRedeem() {
    const value = code.trim();
    if (!value) {
      setError({ code: 'VALIDATION_FAILED', message: '请输入订单号或核销凭证', fieldErrors: [] });
      return;
    }
    if (busyRef.current) {
      setConcurrencyNotice('正在核销，请勿重复提交');
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError(null);
    setDuplicate(null);
    setConcurrencyNotice('');
    setResult(null);
    try {
      const data = await redeemMerchant(buildRedeemRequest(value));
      setResult(data);
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      const display = describeApiError(caught);
      if (
        isApiErrorCode(caught, 'ALREADY_REDEEMED') ||
        (caught as { status?: number })?.status === 409 ||
        display.message.includes('已核销')
      ) {
        setDuplicate({ ...display, code: display.code || 'ALREADY_REDEEMED' });
        return;
      }
      setError(display);
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-redeem-page"
      description="支持输入订单号（staff_confirm）或核销凭证（redeem_token）查询并核销；重复核销会提示已核销。"
    >
      <View className="merchant-card" data-testid="redeem-form-card">
        <Text className="merchant-card__title">订单核销</Text>
        <Text className="merchant-card__hint">
          输入订单号或核销凭证（含单个点号的凭证按 redeem_token 提交，其余按 booking_no 提交）。
        </Text>
        <FieldInput
          label="订单号或核销凭证"
          value={code}
          onChange={setCode}
          placeholder="请输入 booking_no 或 redeem_token"
          testId="redeem-code-input"
          maxLength={REDEEM_CODE_MAX_LENGTH}
        />
        <View className="merchant-actions">
          <AppButton
            label="查询订单"
            variant="secondary"
            testId="redeem-lookup"
            disabled={busy}
            onClick={() => void handleLookup()}
          />
          <AppButton
            label="核销"
            testId="redeem-submit"
            onClick={() => void handleRedeem()}
          />
        </View>
        {concurrencyNotice ? (
          <Notice
            variant="warning"
            title="请勿重复提交"
            message={concurrencyNotice}
            testId="redeem-concurrency-notice"
          />
        ) : null}
      </View>

      {error ? (
        <Notice
          variant="error"
          title="核销失败"
          message={error.message}
          code={error.code}
          testId="redeem-error"
        />
      ) : null}

      {duplicate ? (
        <Notice
          variant="warning"
          title="该订单已核销，不可重复核销"
          message={duplicate.message}
          code={duplicate.code || 'ALREADY_REDEEMED'}
          testId="redeem-duplicate-notice"
        />
      ) : null}

      {result ? (
        <View className="merchant-card" data-testid="redeem-success-card">
          <Notice
            variant="success"
            title="核销成功"
            message={`订单 ${result.booking.booking_no} 已完成核销${
              result.booking.redeemed_at ? `（${formatDateTime(result.booking.redeemed_at)}）` : ''
            }`}
            testId="redeem-success-notice"
          />
          <Text className="merchant-row__desc">
            订单状态：{statusLabel(BOOKING_STATUS_LABELS, result.booking.status)} · 人数{' '}
            {result.booking.party_size}
          </Text>
          <Text className="merchant-row__desc">
            核销记录：{result.redemption.id} · {formatDateTime(result.redemption.redeemed_at)}
          </Text>
        </View>
      ) : null}

      {lookup ? (
        <View className="merchant-card" data-testid="redeem-lookup-card">
          <Text className="merchant-card__title">订单查询结果</Text>
          <Text className="merchant-row__title">
            {lookup.booking.booking_no} · {statusLabel(BOOKING_STATUS_LABELS, lookup.booking.status)}
          </Text>
          <Text className="merchant-row__desc">
            人数 {lookup.booking.party_size} · 联系人 {lookup.booking.contact_name || '—'}
          </Text>
          <Text
            className={`merchant-badge ${lookup.can_redeem ? 'merchant-badge--success' : 'merchant-badge--warn'}`}
            data-testid="redeem-lookup-can-redeem"
          >
            {lookup.can_redeem ? '可核销' : `不可核销：${lookup.reason || '订单状态不支持核销'}`}
          </Text>
        </View>
      ) : null}
    </MerchantPageShell>
  );
}

/**
 * 核销（T13 / AC-13）：支持 staff_confirm 订单号与 merchant_scan 核销凭证；
 * 重复核销展示 409 ALREADY_REDEEMED 提示；前端并发提交保护避免重复请求。
 */
export default function MerchantRedeemPage() {
  return (
    <RouteGuard route={route}>
      <RedeemContent />
    </RouteGuard>
  );
}
