import RouteGuard from '../../../components/RouteGuard';
import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/session-media/index');

/**
 * 场次素材（商户工作台占位页，T03 路由骨架）。
 * 职责：采购 / 备菜上传与分享卡。业务功能由后续任务交付。
 */
export default function MerchantSessionMediaPage() {
  return (
    <RouteGuard route={route}>
      <RoutePlaceholder route={route} />
    </RouteGuard>
  );
}
