import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/orders/index');

/**
 * 订单管理（商户工作台占位页，T03 路由骨架）。
 * 职责：订单列表 / 时段 / 备菜汇总 / 确认 / 取消 / 改地点。业务功能由后续任务交付。
 */
export default function MerchantOrdersPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
