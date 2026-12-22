import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/redeem/index');

/**
 * 核销（商户工作台占位页，T03 路由骨架）。
 * 职责：扫码 / 输码核销。业务功能由后续任务交付。
 */
export default function MerchantRedeemPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
