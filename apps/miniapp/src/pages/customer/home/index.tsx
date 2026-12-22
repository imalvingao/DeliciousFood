import { View, Text } from '@tarojs/components';
import { resolveProductName, SAAS_DAY_FEE_FEN } from '../../../config/product';
import './index.css';

/**
 * 顾客端首页占位（T01 运行骨架）。
 * 实际业务功能由后续任务按架构 §11 交付。
 */
export default function CustomerHome() {
  const productName = resolveProductName(process.env.TARO_APP_PRODUCT_NAME);
  return (
    <View className="home">
      <Text className="home__title">{productName}</Text>
      <Text className="home__subtitle">小程序运行骨架已就绪（T01）</Text>
      <Text className="home__hint">首期商家端日费：{SAAS_DAY_FEE_FEN / 100} 元 / 有效营业日</Text>
    </View>
  );
}
