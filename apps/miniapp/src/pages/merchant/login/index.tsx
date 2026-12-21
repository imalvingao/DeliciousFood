import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/login/index');

/**
 * 商户登录（商户工作台占位页，T03 路由骨架）。
 * 职责：商户工作台登录入口。业务功能由后续任务交付。
 */
export default function MerchantLoginPage() {
  return <RoutePlaceholder route={route} />;
}
