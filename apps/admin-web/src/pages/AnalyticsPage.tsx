// 数据统计（平台数据分析总览）：GET /v1/admin/analytics/overview。
// 指标口径与接口一致；分母为 0 的指标显示“—”并附说明，不出现 NaN。

import { Button, Card, Col, Row, Space, Typography } from 'antd';
import { useQuery } from '@tanstack/react-query';
import CapabilityNotice from '@/components/CapabilityNotice';
import JsonBlock from '@/components/JsonBlock';
import MetricCards from '@/components/MetricCards';
import { fetchAdminAnalyticsOverview } from '@/lib/api';
import { formatDateTime } from '@/lib/format';

export default function AnalyticsPage() {
  const query = useQuery({
    queryKey: ['admin', 'analytics', 'overview'],
    queryFn: fetchAdminAnalyticsOverview,
    retry: false,
  });

  const dimensions = query.data?.dimensions ?? {};
  const dimensionEntries = Object.entries(dimensions);

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }} data-testid="analytics-page">
      <Card
        title="数据统计总览"
        extra={<Button onClick={() => void query.refetch()}>刷新</Button>}
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            数据来源 GET /v1/admin/analytics/overview；指标值与接口返回保持一致，金额单位为分并在界面换算为元；
            比率类指标分母为 0 时显示“—”并说明原因，不显示 NaN。
          </Typography.Paragraph>

          <CapabilityNotice
            error={query.error}
            onRetry={() => void query.refetch()}
            notImplementedTitle="数据分析接口尚未接入"
            notImplementedDescription="后端 GET /v1/admin/analytics/overview 聚合接口尚未实现；当前页面不展示伪造数据，接口就绪后即可展示统计总览。"
          />

          {query.isSuccess ? (
            <Space direction="vertical" size="middle" style={{ width: '100%' }}>
              <MetricCards metrics={query.data.metrics} testIdPrefix="metric" emptyText="暂无统计指标" />
              {dimensionEntries.length > 0 ? (
                <Row gutter={[16, 16]}>
                  {dimensionEntries.map(([key, value]) => (
                    <Col key={key} xs={24} lg={12}>
                      <Card title={`维度拆解 · ${key}`} size="small" data-testid={`analytics-dimension-${key}`}>
                        <JsonBlock value={value} maxHeight={280} />
                      </Card>
                    </Col>
                  ))}
                </Row>
              ) : (
                <Typography.Text type="secondary" data-testid="analytics-dimensions-empty">
                  暂无维度拆解数据
                </Typography.Text>
              )}
              <Typography.Text type="secondary">
                数据生成时间：{formatDateTime(query.data.generated_at)}
              </Typography.Text>
            </Space>
          ) : null}
        </Space>
      </Card>
    </Space>
  );
}
