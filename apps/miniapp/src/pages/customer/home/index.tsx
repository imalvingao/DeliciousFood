import { useCallback, useEffect, useState } from 'react';
import { View, Text, Navigator, Button } from '@tarojs/components';
import { ApiError } from 'api-client';
import { resolveProductName, SAAS_DAY_FEE_FEN } from '../../../config/product';
import {
  CUSTOMER_ROUTES,
  HOME_ROUTE_PATH,
  MERCHANT_LOGIN_ROUTE_PATH,
  getRoute,
} from '../../../config/routes';
import { fetchHealth } from '../../../services/api';
import './index.css';

type HealthState =
  | { phase: 'loading' }
  | { phase: 'ok'; status: string }
  | { phase: 'error'; message: string };

const homeRoute = getRoute(HOME_ROUTE_PATH);
const navRoutes = CUSTOMER_ROUTES.filter((item) => item.path !== HOME_ROUTE_PATH);
const merchantLoginRoute = getRoute(MERCHANT_LOGIN_ROUTE_PATH);

/**
 * 顾客端首页（T03 运行骨架）：
 * 展示产品名称与 SaaS 日费口径，并通过 api-client 调用 GET /healthz 验证与服务端连通。
 */
export default function CustomerHome() {
  const productName = resolveProductName(process.env.TARO_APP_PRODUCT_NAME);
  const [health, setHealth] = useState<HealthState>({ phase: 'loading' });

  const loadHealth = useCallback(async () => {
    setHealth({ phase: 'loading' });
    try {
      const data = await fetchHealth();
      setHealth({ phase: 'ok', status: data.status });
    } catch (error) {
      const message = error instanceof ApiError ? error.userMessage : '健康检查失败，请稍后重试';
      setHealth({ phase: 'error', message });
    }
  }, []);

  useEffect(() => {
    void loadHealth();
  }, [loadHealth]);

  return (
    <View className="home">
      <Text className="home__title">{productName}</Text>
      <Text className="home__subtitle">{homeRoute.description}</Text>
      <Text className="home__hint">首期商家端日费：{SAAS_DAY_FEE_FEN / 100} 元 / 有效营业日</Text>

      <View className="home__card">
        <Text className="home__card-title">服务连通性（GET /healthz）</Text>
        {health.phase === 'loading' ? <Text className="home__status">检查中…</Text> : null}
        {health.phase === 'ok' ? (
          <Text className="home__status home__status--ok">服务正常：{health.status}</Text>
        ) : null}
        {health.phase === 'error' ? (
          <View className="home__error">
            <Text className="home__status home__status--error">{health.message}</Text>
            <Button
              className="home__retry"
              size="mini"
              onClick={() => {
                void loadHealth();
              }}
            >
              重试
            </Button>
          </View>
        ) : null}
      </View>

      <View className="home__nav">
        <Text className="home__nav-title">顾客端路由</Text>
        {navRoutes.map((route) => (
          <Navigator key={route.path} className="home__nav-item" url={`/${route.path}`}>
            {route.title}（{route.description}）
          </Navigator>
        ))}
        <Text className="home__nav-title">商户工作台</Text>
        <Navigator className="home__nav-item" url={`/${merchantLoginRoute.path}`}>
          {merchantLoginRoute.title}（{merchantLoginRoute.description}）
        </Navigator>
      </View>
    </View>
  );
}
