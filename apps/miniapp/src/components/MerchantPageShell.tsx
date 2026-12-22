import type { ReactNode } from 'react';
import { View, Text, Navigator } from '@tarojs/components';
import { MERCHANT_DASHBOARD_ROUTE_PATH } from '../config/routes';
import './MerchantPageShell.css';

interface MerchantPageShellProps {
  title: string;
  testId: string;
  description?: string;
  children: ReactNode;
}

/** 商户工作台内页通用外壳：标题、说明与返回工作台入口。 */
export default function MerchantPageShell({
  title,
  testId,
  description,
  children,
}: MerchantPageShellProps) {
  return (
    <View className="merchant-page" data-testid={testId}>
      <Text className="merchant-page__eyebrow">商户工作台</Text>
      <Text className="merchant-page__title">{title}</Text>
      {description ? <Text className="merchant-page__desc">{description}</Text> : null}
      {children}
      <Navigator
        className="merchant-page__back"
        url={`/${MERCHANT_DASHBOARD_ROUTE_PATH}`}
        data-testid="merchant-back-workbench"
      >
        返回商户工作台
      </Navigator>
    </View>
  );
}
