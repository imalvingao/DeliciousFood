import AiAssistantWorkspace from '../../../components/AiAssistantWorkspace';
import RouteGuard from '../../../components/RouteGuard';
import { MERCHANT_AI_MATERIAL_ROUTE_PATH, getRoute } from '../../../config/routes';

const route = getRoute(MERCHANT_AI_MATERIAL_ROUTE_PATH);

/**
 * 素材助手（T21）：群文案 / 海报文案 / 短视频脚本 / 直播提纲。
 * 生成结果可编辑复制、展示证据窗口与不确定性说明，降级时展示固定提示，不自动发布。
 */
export default function MerchantAiMaterialPage() {
  return (
    <RouteGuard route={route}>
      <AiAssistantWorkspace
        assistant="material"
        title={route.title}
        testId="merchant-ai-material-page"
        description="基于真实采购、备菜与菜单信息生成可编辑的群文案、海报文案、短视频脚本与直播提纲。"
      />
    </RouteGuard>
  );
}
