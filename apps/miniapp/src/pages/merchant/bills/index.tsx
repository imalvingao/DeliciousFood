import { useCallback, useEffect, useState } from 'react';
import { View, Text, Navigator } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import { formatFenAsYuan, formatSaasDayFee, SAAS_DAY_FEE_FEN } from '../../../config/product';
import {
  MERCHANT_BILLS_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  getRoute,
} from '../../../config/routes';
import { fetchMerchantBills, type ServiceDayBill } from '../../../services/billing';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isFeatureUnavailableError,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import './index.css';

const route = getRoute(MERCHANT_BILLS_ROUTE_PATH);

const FEE_TYPE_LABELS: Record<string, string> = {
  saas_day_fee: 'SaaS 日费',
};

const BILL_STATUS_LABELS: Record<string, string> = {
  pending: '待确认',
  confirmed: '已确认',
  paid: '已支付',
  waived: '已豁免',
  disputed: '有争议',
};

type BillsPhase = 'loading' | 'ready' | 'unavailable' | 'error';

function BillsContent() {
  const { clearSession } = useAuth();
  const [phase, setPhase] = useState<BillsPhase>('loading');
  const [items, setItems] = useState<ServiceDayBill[]>([]);
  const [total, setTotal] = useState(0);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);

  const load = useCallback(async () => {
    setPhase('loading');
    setError(null);
    try {
      const page = await fetchMerchantBills({ page: 1, page_size: 20 });
      setItems(Array.isArray(page.items) ? page.items : []);
      setTotal(typeof page.total === 'number' ? page.total : 0);
      setPhase('ready');
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      const display = describeApiError(caught);
      setError(display);
      setPhase(isFeatureUnavailableError(caught) ? 'unavailable' : 'error');
    }
  }, [clearSession]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <View className="bills" data-testid="merchant-bills-page">
      <Text className="bills__eyebrow">商户工作台</Text>
      <Text className="bills__title">{route.title}</Text>

      <View className="bills__card" data-testid="saas-day-fee">
        <Text className="bills__card-title">SaaS 日费计费标准</Text>
        <Text className="bills__fee">{formatSaasDayFee(SAAS_DAY_FEE_FEN)}</Text>
        <Text className="bills__fee-desc">
          费用类型：saas_day_fee · 每个有效营业日 {formatFenAsYuan(SAAS_DAY_FEE_FEN)} 元（
          {SAAS_DAY_FEE_FEN} 分），按生效费率版本（tariff_version）计费；同一商户同一营业日仅计一次。
        </Text>
      </View>

      <View className="bills__card">
        <Text className="bills__card-title">营业日明细</Text>
        {phase === 'loading' ? (
          <Text className="bills__status" data-testid="bills-loading">
            加载中…
          </Text>
        ) : null}
        {phase === 'unavailable' && error ? (
          <Notice
            variant="info"
            title="账单明细暂未开放"
            message={`${error.message} 当前仅展示计费标准，明细接口开放后将自动展示。`}
            code={error.code}
            testId="bills-unavailable-notice"
          />
        ) : null}
        {phase === 'error' && error ? (
          <View className="bills__error" data-testid="bills-error">
            <Notice variant="error" title="账单加载失败" message={error.message} code={error.code} />
            <AppButton
              label="重试"
              variant="secondary"
              testId="bills-retry"
              onClick={() => {
                void load();
              }}
            />
          </View>
        ) : null}
        {phase === 'ready' ? (
          items.length === 0 ? (
            <Text className="bills__status" data-testid="bills-empty">
              暂无营业日账单
            </Text>
          ) : (
            <View data-testid="bills-list">
              <Text className="bills__status">共 {total} 条</Text>
              {items.map((bill) => {
                const payable = bill.payable_fen ?? bill.amount_fen;
                return (
                  <View key={bill.id} className="bills__row" data-testid={`bill-${bill.business_day}`}>
                    <Text className="bills__row-title">
                      {bill.business_day} · {BILL_STATUS_LABELS[bill.status] ?? bill.status}
                    </Text>
                    <Text className="bills__row-desc">
                      类型：{FEE_TYPE_LABELS[bill.fee_type] ?? bill.fee_type}（{bill.fee_type}） · 应付{' '}
                      {formatFenAsYuan(payable)} 元（{payable} 分）
                      {bill.tariff_version !== undefined ? ` · 费率版本 v${bill.tariff_version}` : ''}
                    </Text>
                  </View>
                );
              })}
            </View>
          )
        ) : null}
      </View>

      <Navigator
        className="bills__back"
        url={`/${MERCHANT_DASHBOARD_ROUTE_PATH}`}
        data-testid="bills-back-workbench"
      >
        返回商户工作台
      </Navigator>
    </View>
  );
}

/**
 * 营业日账单（T08）：展示 SaaS 日费口径（6.60 元 / 有效营业日 = 660 分，fee_type=saas_day_fee）；
 * GET /v1/merchant/bills 当前后端为 501 NOT_IMPLEMENTED，页面按降级态提示，不阻断计费标准展示。
 */
export default function MerchantBillsPage() {
  return (
    <RouteGuard route={route}>
      <BillsContent />
    </RouteGuard>
  );
}
