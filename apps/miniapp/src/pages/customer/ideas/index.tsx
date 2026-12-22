import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/customer/ideas/index');

/**
 * 共创提议（顾客端占位页，T03 路由骨架）。
 * 职责：提议 / 投票 / 进度。业务功能由后续任务交付。
 */
export default function CustomerIdeasPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
