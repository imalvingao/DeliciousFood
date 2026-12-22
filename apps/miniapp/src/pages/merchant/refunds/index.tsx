import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/refunds/index');

/**
 * 退款处理（商户工作台占位页，T03 路由骨架）。
 * 职责：退款申请列表与处理。业务功能由后续任务交付。
 */
export default function MerchantRefundsPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
