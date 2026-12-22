// 代理/运营看板数据展示（T16）：经 /v1/agent/dashboard 读取授权范围内聚合指标。
// 平台管理员按全局开关 city_agent.enabled 控制是否展示；城市运营/代理直接按授权范围加载。

import { useQuery } from '@tanstack/react-query';
import { Alert, Card, Col, Row, Space, Statistic, Tag, Typography } from 'antd';
import { ApiError } from 'api-client';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import { useAuth } from '@/lib/auth-context';
import { fetchAgentDashboard, listFeatureFlags } from '@/lib/api';
import {
  AGENT_STATUS_COLORS,
  AGENT_STATUS_LABELS,
  formatFenYuan,
  LEAD_STAGE_LABELS,
  TRAINING_STATUS_LABELS,
} from '@/lib/format';
import { OPS_ROLES } from '@/lib/permissions';

const { Text } = Typography;

export default function AgentDashboardPanel() {
  const { roles } = useAuth();
  const isPlatformAdmin = roles.includes('platform_admin');
  const isOpsRole = roles.some((role) => OPS_ROLES.includes(role));

  const flagsQuery = useQuery({
    queryKey: ['feature-flags', 'global'],
    queryFn: () => listFeatureFlags({ scopeType: 'global' }),
    enabled: isPlatformAdmin,
    staleTime: 30000,
    retry: false,
  });

  const globalFlagMap: Record<string, boolean> = {};
  for (const flag of flagsQuery.data ?? []) {
    if (flag.scope_type === 'global') {
      globalFlagMap[flag.feature_key] = flag.enabled;
    }
  }
  const agentEnabled = isPlatformAdmin ? globalFlagMap['city_agent.enabled'] === true : true;
  const shouldQuery = isOpsRole && agentEnabled;

  const dashboardQuery = useQuery({
    queryKey: ['agent', 'dashboard'],
    queryFn: fetchAgentDashboard,
    enabled: shouldQuery,
    retry: false,
  });

  if (!isOpsRole) return null;
  if (isPlatformAdmin && flagsQuery.isLoading) return null;

  if (isPlatformAdmin && !agentEnabled) {
    return (
      <Card data-testid="agent-dashboard-disabled">
        <Alert
          type="info"
          showIcon
          message="城市代理功能未开启"
          description="全局开关 city_agent.enabled=false，相关代理/运营菜单已按权限隐藏；可在「功能开关」中开启后使用代理看板与城市运营页面。"
        />
      </Card>
    );
  }

  if (dashboardQuery.isError) {
    if (dashboardQuery.error instanceof ApiError && dashboardQuery.error.code === 'FEATURE_DISABLED') {
      return (
        <Card data-testid="agent-dashboard-disabled">
          <Alert
            type="info"
            showIcon
            message="城市代理功能未开启"
            description="当前账号所在范围未开启城市代理功能（city_agent.enabled=false），暂时无法查看代理看板。"
          />
        </Card>
      );
    }
    return (
      <Card title="代理看板" data-testid="agent-dashboard-panel">
        <ApiErrorAlert error={dashboardQuery.error} onRetry={() => void dashboardQuery.refetch()} />
      </Card>
    );
  }

  if (dashboardQuery.isLoading) {
    return <Card title="代理看板" loading data-testid="agent-dashboard-panel" />;
  }

  const data = dashboardQuery.data;
  if (!data) return null;

  const revenue = data.revenue_summary ?? { pending_fen: 0, confirmed_fen: 0, settled_fen: 0 };
  const leadsByStage = Object.entries(data.leads_by_stage ?? {});
  const trainingByStatus = Object.entries(data.training_by_status ?? {});

  return (
    <Card
      title={`代理看板 · ${data.agent?.name ?? '未命名主体'}`}
      data-testid="agent-dashboard-panel"
      extra={
        <Tag color={AGENT_STATUS_COLORS[data.agent?.status ?? ''] ?? 'default'}>
          {AGENT_STATUS_LABELS[data.agent?.status ?? ''] ?? data.agent?.status ?? '-'}
        </Tag>
      }
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Space size={[6, 6]} wrap>
          <Text type="secondary">授权城市：</Text>
          {(data.cities ?? []).length === 0 ? (
            <Text type="secondary">暂无授权城市</Text>
          ) : (
            (data.cities ?? []).map((city) => (
              <Tag key={city.id}>
                {city.name}（{city.code}）
              </Tag>
            ))
          )}
        </Space>

        <Row gutter={[16, 16]}>
          <Col xs={12} md={4}>
            <Statistic title="商户总数" value={data.merchant_count} data-testid="agent-merchant-count" />
          </Col>
          <Col xs={12} md={4}>
            <Statistic title="活跃商户" value={data.active_merchant_count ?? 0} data-testid="agent-active-merchant-count" />
          </Col>
          <Col xs={12} md={4}>
            <Statistic title="待跟进线索" value={data.pending_leads ?? 0} data-testid="agent-pending-leads" />
          </Col>
          <Col xs={12} md={4}>
            <Statistic title="未关闭工单" value={data.open_tickets ?? 0} data-testid="agent-open-tickets" />
          </Col>
          <Col xs={24} md={8}>
            <Space size={[12, 8]} wrap>
              <Statistic title="待确认收益" value={formatFenYuan(revenue.pending_fen ?? 0)} />
              <Statistic title="已确认收益" value={formatFenYuan(revenue.confirmed_fen ?? 0)} />
              <Statistic title="已结算收益" value={formatFenYuan(revenue.settled_fen ?? 0)} />
            </Space>
          </Col>
        </Row>

        <Row gutter={[16, 16]}>
          <Col xs={24} md={12}>
            <Card size="small" title="线索阶段分布">
              {leadsByStage.length === 0 ? (
                <Text type="secondary">暂无线索数据</Text>
              ) : (
                <Space size={[6, 6]} wrap>
                  {leadsByStage.map(([stage, count]) => (
                    <Tag key={stage} data-testid={`leads-stage-${stage}`}>
                      {LEAD_STAGE_LABELS[stage] ?? stage}：{count}
                    </Tag>
                  ))}
                </Space>
              )}
            </Card>
          </Col>
          <Col xs={24} md={12}>
            <Card size="small" title="培训任务状态分布">
              {trainingByStatus.length === 0 ? (
                <Text type="secondary">暂无培训任务数据</Text>
              ) : (
                <Space size={[6, 6]} wrap>
                  {trainingByStatus.map(([status, count]) => (
                    <Tag key={status} data-testid={`training-status-${status}`}>
                      {TRAINING_STATUS_LABELS[status] ?? status}：{count}
                    </Tag>
                  ))}
                </Space>
              )}
            </Card>
          </Col>
        </Row>
      </Space>
    </Card>
  );
}
