import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/customer/review/index');

/**
 * 评价（顾客端占位页，T03 路由骨架）。
 * 职责：订单评价。业务功能由后续任务交付。
 */
export default function CustomerReviewPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
