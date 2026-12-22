// 审计日志：按范围/动作/时间查询与详情查看（仅平台管理员）。

import { useState } from 'react';
import {
  Button,
  Card,
  Descriptions,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import JsonBlock from '@/components/JsonBlock';
import { listAuditLogs, type AdminAuditLog } from '@/lib/api';
import { formatDateTime, formatDateTimeLocalInputToIso } from '@/lib/format';

interface FilterValues {
  scope_type?: string;
  scope_id?: string;
  action?: string;
  from?: string;
  to?: string;
}

interface AppliedFilter {
  scope_type?: string;
  scope_id?: string;
  action?: string;
  from?: string;
  to?: string;
}

const SCOPE_OPTIONS = [
  { value: 'platform', label: '平台（platform）' },
  { value: 'city', label: '城市（city）' },
  { value: 'merchant', label: '商户（merchant）' },
  { value: 'user', label: '用户（user）' },
];

export default function AuditLogsPage() {
  const [form] = Form.useForm<FilterValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [filters, setFilters] = useState<AppliedFilter>({});
  const [detail, setDetail] = useState<AdminAuditLog | null>(null);

  const query = useQuery({
    queryKey: ['admin', 'audit-logs', page, pageSize, filters],
    queryFn: () =>
      listAuditLogs({
        page,
        pageSize,
        scopeType: filters.scope_type,
        scopeId: filters.scope_id,
        action: filters.action,
        from: filters.from,
        to: filters.to,
      }),
  });

  const columns: TableProps<AdminAuditLog>['columns'] = [
    { title: '时间', dataIndex: 'created_at', key: 'created_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '动作',
      dataIndex: 'action',
      key: 'action',
      render: (value: string) => <Tag color="blue">{value}</Tag>,
    },
    {
      title: '操作人',
      key: 'actor',
      render: (_, log) => (
        <Space direction="vertical" size={0}>
          <Typography.Text code>{log.actor_id}</Typography.Text>
          {log.actor_role ? <Typography.Text type="secondary">{log.actor_role}</Typography.Text> : null}
        </Space>
      ),
    },
    {
      title: '范围',
      key: 'scope',
      render: (_, log) => (
        <Space direction="vertical" size={0}>
          <span>{log.scope_type || '-'}</span>
          {log.scope_id ? <Typography.Text code>{log.scope_id}</Typography.Text> : null}
        </Space>
      ),
    },
    {
      title: '目标',
      key: 'target',
      render: (_, log) => (log.target_type || log.target_id ? `${log.target_type ?? '-'} / ${log.target_id ?? '-'}` : '-'),
    },
    { title: '请求 ID', dataIndex: 'request_id', key: 'request_id', render: (value?: string) => value || '-' },
    {
      title: '操作',
      key: 'actions',
      render: (_, log) => (
        <Button size="small" onClick={() => setDetail(log)}>
          详情
        </Button>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card title="审计日志">
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            敏感操作（开关变更、角色授权、代理绑定、城市/商户变更、用户冻结等）均写入 audit_log；日志只追加，不支持修改或删除。
          </Typography.Paragraph>
          <Form<FilterValues>
            name="auditLogFilter"
            form={form}
            layout="inline"
            onFinish={(values) => {
              setPage(1);
              setFilters({
                scope_type: values.scope_type,
                scope_id: values.scope_id?.trim() || undefined,
                action: values.action?.trim() || undefined,
                from: formatDateTimeLocalInputToIso(values.from),
                to: formatDateTimeLocalInputToIso(values.to),
              });
            }}
          >
            <Form.Item name="scope_type" label="范围类型">
              <Select allowClear placeholder="全部" style={{ width: 170 }} options={SCOPE_OPTIONS} />
            </Form.Item>
            <Form.Item name="scope_id" label="范围 ID">
              <Input allowClear placeholder="范围 ID" style={{ width: 200 }} />
            </Form.Item>
            <Form.Item name="action" label="动作">
              <Input allowClear placeholder="如 feature_flag.update" style={{ width: 220 }} />
            </Form.Item>
            <Form.Item name="from" label="开始时间">
              <Input type="datetime-local" style={{ width: 210 }} />
            </Form.Item>
            <Form.Item name="to" label="结束时间">
              <Input type="datetime-local" style={{ width: 210 }} />
            </Form.Item>
            <Form.Item>
              <Space>
                <Button type="primary" htmlType="submit">
                  查询
                </Button>
                <Button
                  onClick={() => {
                    form.resetFields();
                    setPage(1);
                    setFilters({});
                  }}
                >
                  重置
                </Button>
              </Space>
            </Form.Item>
          </Form>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminAuditLog>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            pagination={{
              current: query.data?.page ?? page,
              pageSize: query.data?.page_size ?? pageSize,
              total: query.data?.total ?? 0,
              showSizeChanger: true,
              showTotal: (total) => `共 ${total} 条`,
              onChange: (nextPage, nextPageSize) => {
                setPage(nextPageSize === pageSize ? nextPage : 1);
                setPageSize(nextPageSize);
              },
            }}
          />
        </Space>
      </Card>

      <Modal
        open={detail !== null}
        title="审计日志详情"
        footer={<Button onClick={() => setDetail(null)}>关闭</Button>}
        onCancel={() => setDetail(null)}
        width={760}
        destroyOnHidden
      >
        {detail ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Descriptions bordered size="small" column={2}>
              <Descriptions.Item label="日志 ID" span={2}>
                <Typography.Text code>{detail.id}</Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label="动作">
                <Tag color="blue">{detail.action}</Tag>
              </Descriptions.Item>
              <Descriptions.Item label="时间">{formatDateTime(detail.created_at)}</Descriptions.Item>
              <Descriptions.Item label="操作人 ID">
                <Typography.Text code>{detail.actor_id}</Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label="操作人角色">{detail.actor_role || '-'}</Descriptions.Item>
              <Descriptions.Item label="范围类型">{detail.scope_type || '-'}</Descriptions.Item>
              <Descriptions.Item label="范围 ID">{detail.scope_id || '-'}</Descriptions.Item>
              <Descriptions.Item label="目标类型">{detail.target_type || '-'}</Descriptions.Item>
              <Descriptions.Item label="目标 ID">{detail.target_id || '-'}</Descriptions.Item>
              <Descriptions.Item label="请求 ID" span={2}>
                {detail.request_id || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="来源 IP" span={2}>
                {detail.ip || '-'}
              </Descriptions.Item>
            </Descriptions>
            <div>
              <Typography.Text strong>变更前（before_json）</Typography.Text>
              <JsonBlock value={detail.before_json} maxHeight={200} />
            </div>
            <div>
              <Typography.Text strong>变更后（after_json）</Typography.Text>
              <JsonBlock value={detail.after_json} maxHeight={200} />
            </div>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
