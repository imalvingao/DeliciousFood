import { useQuery, type UseQueryResult } from '@tanstack/react-query';
import { Alert, Button, Card, Col, Row, Space, Statistic, Tag, Typography } from 'antd';
import { ApiError } from 'api-client';
import AgentDashboardPanel from '@/components/AgentDashboardPanel';
import { API_BASE_URL, fetchHealth, fetchReadyz } from '@/lib/api';
import { formatFenAsYuan, resolveProductName, SAAS_DAY_FEE_FEN } from '@/lib/product';
import { ADMIN_ROUTES } from '@/router/routes';

const { Title, Paragraph, Text } = Typography;

function describeError(error: unknown): string {
  if (error instanceof ApiError) return error.userMessage;
  if (error instanceof Error && error.message.length > 0) return error.message;
  return '请求失败，请稍后重试';
}

function ProbeStatus<T>({
  query,
  successLabel,
  renderSuccess,
}: {
  query: UseQueryResult<T>;
  successLabel: string;
  renderSuccess: (data: T) => string;
}) {
  if (query.isLoading) {
    return <Tag>检查中…</Tag>;
  }
  if (query.isSuccess) {
    return (
      <Space direction="vertical" size="small">
        <Tag color="green">{successLabel}</Tag>
        <Text type="secondary">{renderSuccess(query.data)}</Text>
      </Space>
    );
  }
  if (query.isError) {
    return (
      <Space direction="vertical" size="small">
        <Tag color="red">不可用</Tag>
        <Text type="secondary">{describeError(query.error)}</Text>
        <Button size="small" onClick={() => void query.refetch()}>
          重试
        </Button>
      </Space>
    );
  }
  return <Tag>未检查</Tag>;
}

/**
 * 运营总览（T03 运行骨架）：经 packages/api-client 调用 /healthz 与 /readyz 验证前后端连通性。
 * 其余经营指标由后续任务交付。
 */
export default function DashboardPage() {
  const productName = resolveProductName(import.meta.env.VITE_PRODUCT_NAME);
  const health = useQuery({
    queryKey: ['system', 'healthz'],
    queryFn: fetchHealth,
    retry: false,
  });
  const readiness = useQuery({
    queryKey: ['system', 'readyz'],
    queryFn: fetchReadyz,
    retry: false,
  });

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <div>
        <Title level={3} style={{ marginTop: 0 }}>
          {productName} · 运营总览
        </Title>
        <Paragraph type="secondary">
          运营管理后台。所有接口请求统一经 packages/api-client 发出，错误按 ApiError.code 统一映射为中文提示。
        </Paragraph>
      </div>

      <Alert
        type="info"
        showIcon
        message="运营后台已接入登录与权限路由"
        description="已交付城市、商户、代理、角色授权、用户、功能开关与审计日志，以及线索看板、运营模板、培训任务、巡检记录、服务工单、营业日账单、费率版本、代理收益账本页面；代理/运营看板按功能开关与授权范围展示。"
      />

      <Row gutter={[16, 16]}>
        <Col xs={24} md={8}>
          <Card>
            <Statistic
              title="首期 SaaS 日费"
              value={formatFenAsYuan(SAAS_DAY_FEE_FEN)}
              precision={2}
              suffix="元 / 有效营业日"
            />
            <Text type="secondary">fee_type=saas_day_fee；仅有效营业日计费（660 分 = 6.60 元）</Text>
          </Card>
        </Col>
        <Col xs={24} md={8}>
          <Card>
            <Statistic title="已预置业务路由" value={ADMIN_ROUTES.length} suffix="个" />
            <Text type="secondary">含总览及组织、内容、财务、配置、审计等模块</Text>
          </Card>
        </Col>
        <Col xs={24} md={8}>
          <Card>
            <Statistic title="API 基础地址" value={API_BASE_URL} />
            <Text type="secondary">VITE_API_BASE_URL 配置，默认 /api 经 Vite 代理</Text>
          </Card>
        </Col>
      </Row>

      <AgentDashboardPanel />

      <Row gutter={[16, 16]}>
        <Col xs={24} md={12}>
          <Card title="存活探针 GET /healthz" data-testid="healthz-card">
            <ProbeStatus
              query={health}
              successLabel="服务正常"
              renderSuccess={(data) => `status=${data.status}`}
            />
          </Card>
        </Col>
        <Col xs={24} md={12}>
          <Card title="就绪探针 GET /readyz" data-testid="readyz-card">
            <ProbeStatus
              query={readiness}
              successLabel="依赖就绪"
              renderSuccess={(data) => `status=${data.status}`}
            />
          </Card>
        </Col>
      </Row>
    </Space>
  );
}
