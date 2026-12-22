import RoutePlaceholder from '../../../components/RoutePlaceholder';
import { getRoute } from '../../../config/routes';

const route = getRoute('pages/merchant/bills/index');

/**
 * 营业日账单（商户工作台占位页，T03 路由骨架）。
 * 职责：营业日账单与数据。业务功能由后续任务交付。
 */
export default function MerchantBillsPage() {
  return <RoutePlaceholder route={route} />;
}
