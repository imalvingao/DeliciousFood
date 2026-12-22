import { View, Text, Navigator } from '@tarojs/components';
import type { MiniappRoute } from '../config/routes';
import { HOME_ROUTE_PATH, MERCHANT_DASHBOARD_ROUTE_PATH } from '../config/routes';
import './RoutePlaceholder.css';

interface RoutePlaceholderProps {
  route: MiniappRoute;
  /** 页面补充说明（如占位范围、后续任务） */
  note?: string;
}

/**
 * 路由骨架占位组件（T03）：展示页面标题、职责与路径，便于验收路由结构。
 * 业务功能由后续任务按架构 §8.2 在各页面内实现。
 */
export default function RoutePlaceholder({ route, note }: RoutePlaceholderProps) {
  return (
    <View className="route-placeholder">
      <Text className="route-placeholder__eyebrow">
        {route.section === 'merchant' ? '商户工作台' : '顾客端'}
      </Text>
      <Text className="route-placeholder__title">{route.title}</Text>
      <Text className="route-placeholder__desc">{route.description}</Text>
      <Text className="route-placeholder__path">{route.path}</Text>
      {note ? <Text className="route-placeholder__note">{note}</Text> : null}
      <Text className="route-placeholder__hint">页面骨架已就绪（T03），业务功能由后续任务交付。</Text>
      <Navigator
        className="route-placeholder__link"
        url={`/${route.section === 'merchant' ? MERCHANT_DASHBOARD_ROUTE_PATH : HOME_ROUTE_PATH}`}
      >
        {route.section === 'merchant' ? '返回商户工作台' : '返回首页'}
      </Navigator>
    </View>
  );
}
