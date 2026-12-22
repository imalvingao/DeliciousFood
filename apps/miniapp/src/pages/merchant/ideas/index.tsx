import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/ideas/index');

/**
 * 提议管理（商户工作台占位页，T03 路由骨架）。
 * 职责：回复 / 采纳 / 试做 / 上架。业务功能由后续任务交付。
 */
export default function MerchantIdeasPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
