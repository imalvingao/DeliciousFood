import AiAssistantWorkspace from '../../../components/AiAssistantWorkspace';
import RouteGuard from '../../../components/RouteGuard';
import { MERCHANT_AI_BUSINESS_ROUTE_PATH, getRoute } from '../../../config/routes';

const route = getRoute(MERCHANT_AI_BUSINESS_ROUTE_PATH);

/**
 * 经营助手（T21）：备菜预测 / 发布时机 / 试做建议。
 * 展示证据窗口、样本量、不确定性说明与降级提示，生成结果可编辑复制且不自动发布。
 */
export default function MerchantAiBusinessPage() {
  return (
    <RouteGuard route={route}>
      <AiAssistantWorkspace
        assistant="business"
        title={route.title}
        testId="merchant-ai-business-page"
        description="基于真实菜单、预约、核销与评价等聚合数据生成备菜预测、发布时机与试做建议。"
      />
    </RouteGuard>
  );
}
