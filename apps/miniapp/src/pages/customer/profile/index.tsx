import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/customer/profile/index');

/**
 * 我的（顾客端占位页，T03 路由骨架）。
 * 职责：个人中心。业务功能由后续任务交付。
 */
export default function CustomerProfilePage() {
  return <RoutePlaceholder route={route} />;
}
