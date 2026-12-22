// 看板指标卡片：统一渲染指标值、环比与“分母为 0 / 空值 → —”的说明。

import { Card, Col, Row, Space, Statistic, Tag, Typography } from 'antd';
import type { AdminMetricCard } from '@/lib/api';
import { formatMetrics } from '@/lib/metrics';

export interface MetricCardsProps {
  metrics?: readonly AdminMetricCard[] | null;
  testIdPrefix?: string;
  emptyText?: string;
}

export default function MetricCards({
  metrics,
  testIdPrefix = 'metric',
  emptyText = '暂无指标数据',
}: MetricCardsProps) {
  const formatted = formatMetrics(metrics);
  if (formatted.length === 0) {
    return (
      <Typography.Text type="secondary" data-testid={`${testIdPrefix}-empty`}>
        {emptyText}
      </Typography.Text>
    );
  }

  return (
    <Row gutter={[16, 16]}>
      {formatted.map((metric) => (
        <Col key={metric.key} xs={24} sm={12} lg={8}>
          <Card data-testid={`${testIdPrefix}-${metric.key}`}>
            <Statistic title={metric.label} value={metric.valueText} suffix={metric.unitText || undefined} />
            <Space direction="vertical" size={2} style={{ marginTop: 8 }}>
              {metric.deltaText ? (
                <Tag
                  color={
                    metric.deltaDirection === 'up'
                      ? 'green'
                      : metric.deltaDirection === 'down'
                        ? 'red'
                        : 'default'
                  }
                >
                  环比 {metric.deltaText}
                </Tag>
              ) : null}
              {metric.explanation ? (
                <Typography.Text type="secondary" data-testid={`${testIdPrefix}-${metric.key}-note`}>
                  {metric.explanation}
                </Typography.Text>
              ) : null}
              {metric.isMissing ? (
                <Typography.Text type="secondary" data-testid={`${testIdPrefix}-${metric.key}-missing`}>
                  分母为 0 的指标显示“—”，不展示 NaN
                </Typography.Text>
              ) : null}
            </Space>
          </Card>
        </Col>
      ))}
    </Row>
  );
}
