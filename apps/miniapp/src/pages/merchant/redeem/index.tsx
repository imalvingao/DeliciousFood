import { useRef, useState } from 'react';
import Taro, { useRouter } from '@tarojs/taro';
import { View, Text, Navigator } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import {
  BOOKING_STATUS_LABELS,
  REDEEM_CODE_MAX_LENGTH,
  buildRedeemRequest,
  extractRedeemCodeFromScan,
  formatDateTime,
  isPaidAwaitingConfirm,
  merchantBookingStatusLabel,
  statusLabel,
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
  lookupRedemption,
  redeemMerchant,
  type RedemptionLookupResponse,
  type RedeemBookingResponse,
} from '../../../services/merchant-trade';
import { safeNavigate } from '../../../services/navigation';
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
  const [paidGuidanceCode, setPaidGuidanceCode] = useState<string | null>(null);
  const [scanNotice, setScanNotice] = useState<{ variant: 'error' | 'info'; title: string; message: string } | null>(null);
  const [scanning, setScanning] = useState(false);
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const scanningRef = useRef(false);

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
    setPaidGuidanceCode(null);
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
    setPaidGuidanceCode(null);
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
      if (display.message.includes('待接单') || display.message.includes('确认接单')) {
        setPaidGuidanceCode(value);
        setError({
          ...display,
          message: '该订单已支付但尚未确认接单，系统不会自动确认。请点击下方「进入订单核销确认页」核对后确认核销。',
        });
        return;
      }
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

  async function handleScan() {
    if (scanningRef.current) {
      return;
    }
    scanningRef.current = true;
    setScanning(true);
    setScanNotice(null);
    try {
      const result = await Taro.scanCode({ onlyFromCamera: false, scanType: ['qrCode'] });
      const token = extractRedeemCodeFromScan(result?.result ?? '');
      if (!token) {
        setScanNotice({
          variant: 'error',
          title: '未识别到有效核销码',
          message: '请重新扫描顾客出示的核销码，或在下方手工输入订单号 / 核销码。',
        });
        return;
      }
      safeNavigate(buildRedeemConfirmPath(token));
    } catch (caught) {
      const errMsg = String((caught as { errMsg?: string })?.errMsg ?? '');
      if (/cancel/i.test(errMsg)) {
        setScanNotice({ variant: 'info', title: '已取消扫码', message: '未发起核销，可重新扫码或手工输入。' });
      } else {
        setScanNotice({
          variant: 'error',
          title: '当前环境无法调用扫码',
          message: '请在微信小程序内使用扫码，或在下方手工输入订单号 / 核销码。',
        });
      }
    } finally {
      scanningRef.current = false;
      setScanning(false);
    }
  }

  const paidLookup = lookup ? isPaidAwaitingConfirm(lookup) : false;
  const guidanceTarget = paidGuidanceCode || code.trim();

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-redeem-page"
      description="可扫码打开核对确认页，或手工输入订单号（staff_confirm）/ 核销凭证（redeem_token）查询并核销；重复核销会提示已核销。"
    >
      <View className="merchant-card redeem-scan-card" data-testid="redeem-scan-card">
        <Text className="merchant-card__title">扫码核销</Text>
        <Text className="merchant-card__hint">
          扫描顾客出示的预约核销码后，会先进入订单核销确认页展示订单信息；核对无误再点击确认核销，扫码本身不会自动核销。
        </Text>
        <AppButton
          label={scanning ? '正在调起扫码…' : '扫码识别核销码'}
          testId="redeem-scan"
          disabled={scanning}
          onClick={() => void handleScan()}
        />
        {scanNotice ? (
          <Notice
            variant={scanNotice.variant}
            title={scanNotice.title}
            message={scanNotice.message}
            testId="redeem-scan-notice"
          />
        ) : null}
      </View>

      <View className="merchant-card" data-testid="redeem-form-card">
        <Text className="merchant-card__title">手工输入备用入口</Text>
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
            {lookup.booking.booking_no} · {merchantBookingStatusLabel(lookup.booking.status)}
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
          {paidLookup ? (
            <View className="redeem-paid-guidance" data-testid="redeem-lookup-paid-guidance">
              <Text className="redeem-paid-guidance__text">
                该订单已支付但待接单。请进入订单核销确认页核对订单信息，再点击「确认核销」；确认页会同步完成接单与核销，不会自动确认。
              </Text>
              <Navigator
                className="redeem-paid-guidance__link"
                url={buildRedeemConfirmPath(lookup.booking.booking_no)}
                data-testid="redeem-lookup-confirm-link"
              >
                进入订单核销确认页 ›
              </Navigator>
            </View>
          ) : null}
        </View>
      ) : null}

      {paidGuidanceCode ? (
        <Navigator
          className="redeem-paid-guidance__link redeem-paid-guidance__link--standalone"
          url={buildRedeemConfirmPath(guidanceTarget)}
          data-testid="redeem-error-confirm-link"
        >
          进入订单核销确认页，核对后确认核销 ›
        </Navigator>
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
