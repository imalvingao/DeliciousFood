import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/reviews/index');

/**
 * 评价回复（商户工作台占位页，T03 路由骨架）。
 * 职责：回复顾客评价。业务功能由后续任务交付。
 */
export default function MerchantReviewsPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
