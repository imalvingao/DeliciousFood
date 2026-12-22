// 运营总览（T17）：按角色展示平台/城市/商户看板，并保留链路探针与产品口径信息。
// - platform_admin：平台/城市看板 GET /v1/admin/dashboard（from/to/city_id 筛选）
// - city_operator / city_agent：城市运营/代理看板 GET /v1/agent/dashboard
// - merchant_owner / merchant_staff：商户经营看板 GET /v1/merchant/dashboard
// 指标“分母为 0”时接口返回 null + note，页面统一显示“—”并说明，不出现 NaN。

import { useState } from 'react';
import { useQuery, type UseQueryResult } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Card,
  Col,
  Descriptions,
  Form,
  Input,
  Row,
  Select,
  Space,
  Spin,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import { ApiError } from 'api-client';
import CapabilityNotice from '@/components/CapabilityNotice';
import MetricCards from '@/components/MetricCards';
import {
  API_BASE_URL,
  fetchAdminDashboard,
  fetchAgentDashboard,
  fetchHealth,
  fetchMerchantDashboard,
  fetchReadyz,
  listCities,
  type AdminDashboardQuery,
} from '@/lib/api';
import { useAuth } from '@/lib/auth-context';
import { ROLE_CITY_AGENT, ROLE_CITY_OPERATOR, ROLE_MERCHANT_OWNER, ROLE_MERCHANT_STAFF, ROLE_PLATFORM_ADMIN } from '@/lib/permissions';
import { formatDateTime } from '@/lib/format';
import { formatFenAsYuan, resolveProductName, SAAS_DAY_FEE_FEN } from '@/lib/product';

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

function SeriesTable({
  series,
  title = '趋势与序列数据',
}: {
  series?: Record<string, unknown>[];
  title?: string;
}) {
  if (!Array.isArray(series) || series.length === 0) return null;
  const keys = Array.from(new Set(series.flatMap((row) => Object.keys(row ?? {}))));
  if (keys.length === 0) return null;
  const columns = keys.map((key) => ({
    title: key,
    dataIndex: key,
    key,
    render: (value: unknown) => {
      if (value === null || value === undefined) return '—';
      if (typeof value === 'object') return JSON.stringify(value);
      return String(value);
    },
  }));
  return (
    <Card title={title} size="small">
      <Table
        size="small"
        rowKey={(_, index) => String(index ?? 0)}
        columns={columns}
        dataSource={series}
        pagination={false}
        scroll={{ x: 'max-content' }}
      />
    </Card>
  );
}

function toIsoStart(value?: string): string | undefined {
  if (!value) return undefined;
  const date = new Date(`${value}T00:00:00`);
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString();
}

function toIsoEnd(value?: string): string | undefined {
  if (!value) return undefined;
  const date = new Date(`${value}T23:59:59`);
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString();
}

interface DateFilterValues {
  from?: string;
  to?: string;
}

interface AdminFilterValues extends DateFilterValues {
  city_id?: string;
}

function PlatformDashboardPanel() {
  const [form] = Form.useForm<AdminFilterValues>();
  const [filters, setFilters] = useState<AdminDashboardQuery>({});

  const citiesQuery = useQuery({
    queryKey: ['admin', 'cities', 'options'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
    retry: false,
  });

  const dashboardQuery = useQuery({
    queryKey: ['admin', 'dashboard', filters],
    queryFn: () => fetchAdminDashboard(filters),
    retry: false,
  });

  const cityOptions = (citiesQuery.data?.items ?? []).map((city) => ({
    value: city.id,
    label: `${city.name}（${city.code}）`,
  }));
  const selectedCityName = cityOptions.find((item) => item.value === filters.cityId)?.label;

  return (
    <Card
      title={filters.cityId ? `城市看板${selectedCityName ? ` · ${selectedCityName}` : ''}` : '平台看板'}
      data-testid="platform-dashboard"
      extra={
        <Button onClick={() => void dashboardQuery.refetch()}>刷新</Button>
      }
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Form<AdminFilterValues>
          name="adminDashboardFilter"
          form={form}
          layout="inline"
          onFinish={(values) => {
            setFilters({
              from: toIsoStart(values.from),
              to: toIsoEnd(values.to),
              cityId: values.city_id || undefined,
            });
          }}
        >
          <Form.Item name="from" label="开始日期">
            <Input type="date" style={{ width: 170 }} />
          </Form.Item>
          <Form.Item name="to" label="结束日期">
            <Input type="date" style={{ width: 170 }} />
          </Form.Item>
          <Form.Item name="city_id" label="城市">
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              placeholder="全部城市"
              style={{ width: 220 }}
              options={cityOptions}
            />
          </Form.Item>
          <Form.Item>
            <Space>
              <Button type="primary" htmlType="submit">
                查询
              </Button>
              <Button
                onClick={() => {
                  form.resetFields();
                  setFilters({});
                }}
              >
                重置
              </Button>
            </Space>
          </Form.Item>
        </Form>

        <CapabilityNotice
          error={dashboardQuery.error}
          onRetry={() => void dashboardQuery.refetch()}
          notImplementedTitle="看板聚合接口尚未接入"
          notImplementedDescription="后端 GET /v1/admin/dashboard 聚合接口尚未实现；当前页面不展示伪造指标，接口就绪后即可展示平台/城市看板。"
        />
        {dashboardQuery.isLoading ? <Spin /> : null}
        {dashboardQuery.isSuccess ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <MetricCards metrics={dashboardQuery.data.metrics} testIdPrefix="metric" />
            <SeriesTable series={dashboardQuery.data.series} />
            <Typography.Text type="secondary">
              数据生成时间：{formatDateTime(dashboardQuery.data.generated_at)}
              {dashboardQuery.data.from || dashboardQuery.data.to
                ? ` · 统计范围：${formatDateTime(dashboardQuery.data.from)} ~ ${formatDateTime(dashboardQuery.data.to)}`
                : ''}
            </Typography.Text>
            <Typography.Text type="secondary">
              口径说明：金额单位为分并在界面换算为元；比率类指标分母为 0 时显示“—”并说明原因，不显示 NaN。
            </Typography.Text>
          </Space>
        ) : null}
      </Space>
    </Card>
  );
}

function AgentDashboardPanel() {
  const query = useQuery({
    queryKey: ['agent', 'dashboard'],
    queryFn: fetchAgentDashboard,
    retry: false,
  });
  return (
    <Card title="城市运营 / 代理看板" data-testid="agent-dashboard">
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <CapabilityNotice
          error={query.error}
          onRetry={() => void query.refetch()}
          notImplementedTitle="城市/代理看板接口尚未接入"
          notImplementedDescription="后端 GET /v1/agent/dashboard 尚未就绪或当前角色无可用数据。"
        />
        {query.isLoading ? <Spin /> : null}
        {query.isSuccess ? (
          <>
            <Descriptions
              column={2}
              size="small"
              items={[
                { key: 'agent', label: '主体', children: query.data.agent?.name ?? query.data.agent?.id ?? '—' },
                {
                  key: 'cities',
                  label: '授权城市',
                  children:
                    (query.data.cities ?? []).map((city) => city.name).join('、') || '—',
                },
                { key: 'merchant_count', label: '商户数', children: query.data.merchant_count ?? 0 },
                {
                  key: 'active_merchant_count',
                  label: '活跃商户数',
                  children: query.data.active_merchant_count ?? 0,
                },
                { key: 'pending_leads', label: '待跟进线索', children: query.data.pending_leads ?? 0 },
                { key: 'open_tickets', label: '未关闭工单', children: query.data.open_tickets ?? 0 },
              ]}
            />
            <Row gutter={[16, 16]}>
              <Col xs={24} sm={8}>
                <Statistic
                  title="待确认收益"
                  value={formatFenAsYuan(query.data.revenue_summary?.pending_fen ?? 0)}
                  suffix="元"
                />
              </Col>
              <Col xs={24} sm={8}>
                <Statistic
                  title="已确认收益"
                  value={formatFenAsYuan(query.data.revenue_summary?.confirmed_fen ?? 0)}
                  suffix="元"
                />
              </Col>
              <Col xs={24} sm={8}>
                <Statistic
                  title="已结算收益"
                  value={formatFenAsYuan(query.data.revenue_summary?.settled_fen ?? 0)}
                  suffix="元"
                />
              </Col>
            </Row>
          </>
        ) : null}
      </Space>
    </Card>
  );
}

function MerchantDashboardPanel() {
  const [form] = Form.useForm<DateFilterValues>();
  const [filters, setFilters] = useState<{ from?: string; to?: string }>({});
  const query = useQuery({
    queryKey: ['merchant', 'dashboard', filters],
    queryFn: () => fetchMerchantDashboard(filters),
    retry: false,
  });

  return (
    <Card title="商户经营看板" data-testid="merchant-dashboard">
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Form<DateFilterValues>
          name="merchantDashboardFilter"
          form={form}
          layout="inline"
          onFinish={(values) =>
            setFilters({ from: toIsoStart(values.from), to: toIsoEnd(values.to) })
          }
        >
          <Form.Item name="from" label="开始日期">
            <Input type="date" style={{ width: 170 }} />
          </Form.Item>
          <Form.Item name="to" label="结束日期">
            <Input type="date" style={{ width: 170 }} />
          </Form.Item>
          <Form.Item>
            <Space>
              <Button type="primary" htmlType="submit">
                查询
              </Button>
              <Button
                onClick={() => {
                  form.resetFields();
                  setFilters({});
                }}
              >
                重置
              </Button>
            </Space>
          </Form.Item>
        </Form>
        <CapabilityNotice
          error={query.error}
          onRetry={() => void query.refetch()}
          notImplementedTitle="商户看板聚合接口尚未接入"
          notImplementedDescription="后端 GET /v1/merchant/dashboard 聚合接口尚未实现；当前页面不展示伪造指标，接口就绪后即可展示商户经营看板。"
        />
        {query.isLoading ? <Spin /> : null}
        {query.isSuccess ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <MetricCards metrics={query.data.metrics} testIdPrefix="metric" />
            <SeriesTable series={query.data.session_trend} title="场次趋势" />
            <Typography.Text type="secondary">
              数据生成时间：{formatDateTime(query.data.generated_at)}
            </Typography.Text>
          </Space>
        ) : null}
      </Space>
    </Card>
  );
}

/**
 * 运营总览：按角色渲染平台/城市/商户看板，并保留 /healthz 与 /readyz 链路探针。
 */
export default function DashboardPage() {
  const productName = resolveProductName(import.meta.env.VITE_PRODUCT_NAME);
  const { roles } = useAuth();
  const isPlatformAdmin = roles.includes(ROLE_PLATFORM_ADMIN);
  const isCityRole = roles.includes(ROLE_CITY_OPERATOR) || roles.includes(ROLE_CITY_AGENT);
  const isMerchantRole =
    roles.includes(ROLE_MERCHANT_OWNER) || roles.includes(ROLE_MERCHANT_STAFF);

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
    <Space direction="vertical" size="large" style={{ width: '100%' }} data-testid="dashboard-page">
      <div>
        <Title level={3} style={{ marginTop: 0 }}>
          {productName} · 运营总览
        </Title>
        <Paragraph type="secondary">
          按角色展示平台 / 城市 / 商户经营看板；所有接口请求统一经 packages/api-client 发出，错误按 ApiError.code 统一映射为中文提示。
        </Paragraph>
      </div>

      <Alert
        type="info"
        showIcon
        message="运营总览与治理页面已接入"
        description="已交付城市、商户、代理、角色授权、用户、功能开关与审计日志页面，以及内容审核/举报申诉、异常对账、看板、AI 建议复核与分发任务复核页面。"
      />

      {isPlatformAdmin ? <PlatformDashboardPanel /> : null}
      {!isPlatformAdmin && isCityRole ? <AgentDashboardPanel /> : null}
      {!isPlatformAdmin && !isCityRole && isMerchantRole ? <MerchantDashboardPanel /> : null}
      {!isPlatformAdmin && !isCityRole && !isMerchantRole ? (
        <Alert
          type="warning"
          showIcon
          message="当前角色暂无可用看板"
          description="请使用平台管理员、城市运营/代理或商户账号查看对应看板。"
        />
      ) : null}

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
            <Statistic title="API 基础地址" value={API_BASE_URL} />
            <Text type="secondary">VITE_API_BASE_URL 配置，默认 /api 经 Vite 代理</Text>
          </Card>
        </Col>
        <Col xs={24} md={8}>
          <Card>
            <Statistic title="当前角色" value={roles.join(' / ') || '—'} />
            <Text type="secondary">菜单与路由按 role_grant 表现层裁剪，服务端仍强制校验</Text>
          </Card>
        </Col>
      </Row>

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
