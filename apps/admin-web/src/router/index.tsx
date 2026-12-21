import { Navigate, Route, Routes } from 'react-router-dom';
import ProtectedLayout from '@/layouts/ProtectedLayout';
import DashboardPage from '@/pages/Dashboard';
import LoginPage from '@/pages/Login';
import PlaceholderPage from '@/pages/Placeholder';
import {
  ADMIN_ROUTES,
  DEFAULT_AUTHENTICATED_PATH,
  LOGIN_PATH,
} from '@/router/routes';

/**
 * 路由骨架（架构 §8.2）：
 * - /login：占位登录页；
 * - 其余受保护路由挂在 ProtectedLayout 下，按 ADMIN_ROUTES 清单逐条注册；
 * - 未匹配路径重定向到默认受保护首页（未登录时由保护布局再转 /login）。
 */
export default function AppRoutes() {
  const businessRoutes = ADMIN_ROUTES.filter(
    (route) => route.path !== DEFAULT_AUTHENTICATED_PATH,
  );

  return (
    <Routes>
      <Route path={LOGIN_PATH} element={<LoginPage />} />
      <Route element={<ProtectedLayout />}>
        <Route index element={<Navigate to={DEFAULT_AUTHENTICATED_PATH} replace />} />
        <Route path={DEFAULT_AUTHENTICATED_PATH} element={<DashboardPage />} />
        {businessRoutes.map((route) => (
          <Route
            key={route.path}
            path={route.path}
            element={<PlaceholderPage route={route} />}
          />
        ))}
      </Route>
      <Route path="*" element={<Navigate to={DEFAULT_AUTHENTICATED_PATH} replace />} />
    </Routes>
  );
}
