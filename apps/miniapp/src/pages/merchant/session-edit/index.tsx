import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/session-edit/index');

/**
 * 场次编辑（商户工作台占位页，T03 路由骨架）。
 * 职责：复制昨日 / 菜单 / 时段 / 发布。业务功能由后续任务交付。
 */
export default function MerchantSessionEditPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
