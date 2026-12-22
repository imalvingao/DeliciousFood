import type { ReactNode } from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import ForbiddenPage from '@/components/ForbiddenPage';
import ProtectedLayout from '@/layouts/ProtectedLayout';
import { useAuth } from '@/lib/auth-context';
import { canAccessRoute } from '@/lib/permissions';
import AgentLedgerPage from '@/pages/AgentLedgerPage';
import AgentsPage from '@/pages/AgentsPage';
import AiAdvicePage from '@/pages/AiAdvicePage';
import AnalyticsPage from '@/pages/AnalyticsPage';
import AuditLogsPage from '@/pages/AuditLogsPage';
import BillsPage from '@/pages/BillsPage';
import CitiesPage from '@/pages/CitiesPage';
import DashboardPage from '@/pages/Dashboard';
import DistributionTasksPage from '@/pages/DistributionTasksPage';
import FeatureFlagsPage from '@/pages/FeatureFlagsPage';
import InspectionsPage from '@/pages/InspectionsPage';
import KnowledgePage from '@/pages/KnowledgePage';
import LeadsPage from '@/pages/LeadsPage';
import LoginPage from '@/pages/Login';
import MerchantsPage from '@/pages/MerchantsPage';
import ModerationPage from '@/pages/ModerationPage';
import PlaceholderPage from '@/pages/Placeholder';
import ReconcilePage from '@/pages/ReconcilePage';
import RoleGrantsPage from '@/pages/RoleGrantsPage';
import TariffsPage from '@/pages/TariffsPage';
import TemplatesPage from '@/pages/TemplatesPage';
import TicketsPage from '@/pages/TicketsPage';
import TrainingPage from '@/pages/TrainingPage';
import UsersPage from '@/pages/UsersPage';
import {
  ADMIN_ROUTES,
  DEFAULT_AUTHENTICATED_PATH,
  LOGIN_PATH,
  type AdminRoute,
} from '@/router/routes';

/**
 * 路由级权限守卫：角色不允许时直接渲染 403 FORBIDDEN 提示，不发起受保护 API 请求。
 * 仅为表现层裁剪，服务端仍以 role_grant 校验并返回 403。
 */
export function RequireRouteAccess({ route, children }: { route: AdminRoute; children: ReactNode }) {
  const { roles } = useAuth();
  if (!canAccessRoute(route, roles)) {
    return <ForbiddenPage routePath={route.path} />;
  }
  return <>{children}</>;
}

/** 路由路径 → 页面组件（T07/T16/T17/T21 已交付页面，其余保持占位页供后续任务替换）。 */
export function renderRoutePage(route: AdminRoute): ReactNode {
  switch (route.path) {
    case '/dashboard':
      return <DashboardPage />;
    case '/cities':
      return <CitiesPage />;
    case '/merchants':
      return <MerchantsPage />;
    case '/agents':
      return <AgentsPage />;
    case '/role-grants':
      return <RoleGrantsPage />;
    case '/users':
      return <UsersPage />;
    case '/feature-flags':
      return <FeatureFlagsPage />;
    case '/moderation':
      return <ModerationPage />;
    case '/reconcile':
      return <ReconcilePage />;
    case '/ai-advice':
      return <AiAdvicePage />;
    case '/knowledge':
      return <KnowledgePage />;
    case '/distribution-tasks':
      return <DistributionTasksPage />;
    case '/audit-logs':
      return <AuditLogsPage />;
    case '/analytics':
      return <AnalyticsPage />;
    case '/bills':
      return <BillsPage />;
    case '/tariffs':
      return <TariffsPage />;
    case '/agent-ledger':
      return <AgentLedgerPage />;
    case '/templates':
      return <TemplatesPage />;
    case '/leads':
      return <LeadsPage />;
    case '/training':
      return <TrainingPage />;
    case '/inspections':
      return <InspectionsPage />;
    case '/tickets':
      return <TicketsPage />;
    default:
      return <PlaceholderPage route={route} />;
  }
}

/**
 * 路由表（架构 §8.2）：
 * - /login：真实账号密码登录页；
 * - 其余受保护路由挂在 ProtectedLayout 下，逐条经过角色守卫；
 * - 未匹配路径重定向到默认受保护首页（未登录时由保护布局再转 /login）。
 */
export default function AppRoutes() {
  return (
    <Routes>
      <Route path={LOGIN_PATH} element={<LoginPage />} />
      <Route element={<ProtectedLayout />}>
        <Route index element={<Navigate to={DEFAULT_AUTHENTICATED_PATH} replace />} />
        {ADMIN_ROUTES.map((route) => (
          <Route
            key={route.path}
            path={route.path}
            element={<RequireRouteAccess route={route}>{renderRoutePage(route)}</RequireRouteAccess>}
          />
        ))}
      </Route>
      <Route path="*" element={<Navigate to={DEFAULT_AUTHENTICATED_PATH} replace />} />
    </Routes>
  );
}
