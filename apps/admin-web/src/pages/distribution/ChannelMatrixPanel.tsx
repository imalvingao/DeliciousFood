// 渠道能力矩阵（T19）：展示各渠道六类能力状态与备注、启用状态及外部渠道开关提示。
// 数据来自 GET /v1/channels（T18）；未就绪/失败时按 CapabilityNotice 优雅降级。

import type { HTMLAttributes } from 'react';
import { Alert, Button, Card, Space, Table, Tag, Typography, type TableProps } from 'antd';
import { useQuery } from '@tanstack/react-query';
import CapabilityNotice from '@/components/CapabilityNotice';
import { listChannels, type AdminChannelCapability } from '@/lib/api';
import {
  CHANNEL_CAPABILITY_KEYS,
  CHANNEL_CAPABILITY_LABELS,
  CHANNEL_CAPABILITY_STATUS_COLORS,
  CHANNEL_CAPABILITY_STATUS_LABELS,
  externalChannelsDisabled,
} from '@/lib/adminDomain';

const API_CAPABILITY_LABELS: readonly { key: keyof AdminChannelCapability['capabilities']; label: string }[] = [
  { key: 'login', label: '登录' },
  { key: 'bind', label: '绑定' },
  { key: 'payment', label: '支付' },
  { key: 'booking', label: '预订' },
  { key: 'content_publish', label: '内容发布' },
  { key: 'distribution', label: '分发' },
];

const CHANNEL_STATUS_LABELS: Record<string, string> = {
  active: '启用',
  inactive: '停用',
  disabled: '未开放',
};

export default function ChannelMatrixPanel() {
  const query = useQuery({
    queryKey: ['admin', 'channels'],
    queryFn: listChannels,
    retry: false,
  });
  const channels = query.data ?? [];
  const externalDisabled = externalChannelsDisabled(channels);

  const columns: TableProps<AdminChannelCapability>['columns'] = [
    {
      title: '渠道',
      key: 'channel',
      width: 200,
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Space size={6} wrap>
            <Typography.Text strong>{record.name}</Typography.Text>
            <Tag color={record.is_external ? 'blue' : 'default'}>
              {record.is_external ? '外部渠道' : '内部渠道'}
            </Tag>
          </Space>
          <Typography.Text code>{record.code}</Typography.Text>
          {record.provider && record.provider !== record.code ? (
            <Typography.Text type="secondary">provider：{record.provider}</Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '启用状态',
      key: 'enabled',
      width: 200,
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Space size={6} wrap>
            <Tag color={record.enabled ? 'green' : 'default'}>
              {record.enabled ? '已启用' : '未启用'}
            </Tag>
            <Tag color={record.status === 'active' ? 'blue' : 'default'}>
              {CHANNEL_STATUS_LABELS[record.status] ?? record.status}
            </Tag>
          </Space>
          {record.note ? (
            <Typography.Text type={record.enabled ? 'secondary' : 'warning'}>
              {record.note}
            </Typography.Text>
          ) : (
            <Typography.Text type="secondary">—</Typography.Text>
          )}
        </Space>
      ),
    },
    {
      title: '六类能力状态（login / share / payment / refund / publish / analytics）',
      key: 'capability_details',
      width: 420,
      render: (_, record) => (
        <Space direction="vertical" size={6} style={{ width: '100%' }}>
          {CHANNEL_CAPABILITY_KEYS.map((key) => {
            const detail = record.capability_details?.[key];
            const status = detail?.status ?? 'unsupported';
            return (
              <Space key={key} size={6} align="start" wrap>
                <Typography.Text strong style={{ minWidth: 76, display: 'inline-block' }}>
                  {CHANNEL_CAPABILITY_LABELS[key] ?? key}
                </Typography.Text>
                <Tag color={CHANNEL_CAPABILITY_STATUS_COLORS[status] ?? 'default'}>
                  {CHANNEL_CAPABILITY_STATUS_LABELS[status] ?? status}
                </Tag>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {detail?.notes || '无备注'}
                </Typography.Text>
              </Space>
            );
          })}
        </Space>
      ),
    },
    {
      title: '接口能力（是否可用）',
      key: 'capabilities',
      width: 260,
      render: (_, record) => (
        <Space wrap size={[4, 4]}>
          {API_CAPABILITY_LABELS.map(({ key, label }) => (
            <Tag key={key} color={record.capabilities[key] ? 'green' : 'default'}>
              {label}：{record.capabilities[key] ? '可用' : '不可用'}
            </Tag>
          ))}
        </Space>
      ),
    },
  ];

  return (
    <Card
      title="渠道能力矩阵"
      extra={<Button onClick={() => void query.refetch()}>刷新</Button>}
      data-testid="channel-matrix-panel"
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Alert
          type="info"
          showIcon
          message="渠道能力矩阵（只读参考）"
          description="能力状态 unsupported / unauthorized 表示不可用；sandbox / production 表示可用，其中 sandbox 为模拟或沙盒能力，不代表真实发布。未支持的登录或发布能力以人工发布回填为准；账号授权须在“渠道账号矩阵”登记令牌引用（禁止明文凭证）。"
        />

        {externalDisabled ? (
          <Alert
            data-testid="channel-external-disabled-notice"
            type="warning"
            showIcon
            message="外部渠道当前未开放（channel.external=false）"
            description="外部渠道（抖音 / 快手 / 美团 / 微信等）仅作只读展示；外部渠道账号登记、外部渠道分发与审核操作需先在“功能开关”开启 channel.external。内部模拟渠道（mock）能力不受影响。"
          />
        ) : null}

        <CapabilityNotice
          error={query.error}
          onRetry={() => void query.refetch()}
          notImplementedTitle="渠道能力矩阵接口尚未接入"
          notImplementedDescription="GET /v1/channels 未就绪时仅展示空表与提示，不编造渠道能力数据。"
        />

        <Table<AdminChannelCapability>
          rowKey="code"
          data-testid="channel-matrix-table"
          onRow={(record) => ({ 'data-testid': `channel-row-${record.code}` }) as HTMLAttributes<HTMLElement>}
          loading={query.isLoading}
          columns={columns}
          dataSource={channels}
          pagination={false}
          locale={{ emptyText: '暂无渠道能力数据' }}
        />
      </Space>
    </Card>
  );
}
