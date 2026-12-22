import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/customer/booking/index');

/**
 * 预约（顾客端占位页，T03 路由骨架）。
 * 职责：选时段 / 人数 / 菜品 / 规则确认 / 支付。业务功能由后续任务交付。
 */
export default function CustomerBookingPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
