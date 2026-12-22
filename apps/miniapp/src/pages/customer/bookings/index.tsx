import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/customer/bookings/index');

/**
 * 我的预约（顾客端占位页，T03 路由骨架）。
 * 职责：我的预约列表 / 详情 / 核销码 / 退款状态。业务功能由后续任务交付。
 */
export default function CustomerBookingsPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
