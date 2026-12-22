// 异常对账：late_callback / amount_mismatch / orphan_callback / refund_failed 等异常工单列表与处理。
// 处理动作写入 reconcile_case 与 audit_log（reconcile_case.resolve）留痕。

import { useEffect, useMemo, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Form,
  Input,
  Modal,
  Radio,
  Select,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import {
  listReconcileCases,
  resolveReconcileCase,
  type AdminReconcileCase,
  type ReconcileResolveInput,
} from '@/lib/api';
import {
  RECONCILE_STATUS_COLORS,
  RECONCILE_STATUS_LABELS,
  RECONCILE_TYPE_COLORS,
  RECONCILE_TYPE_LABELS,
} from '@/lib/adminDomain';
import { formatDateTime } from '@/lib/format';
import { formatFenAsYuan } from '@/lib/product';

interface ResolveFormValues {
  status: 'resolved' | 'ignored';
  resolution: string;
}

const STATUS_FILTER_OPTIONS = [
  { value: 'open', label: '待处理（open）' },
  { value: 'resolved', label: '已处理（resolved）' },
  { value: 'ignored', label: '已忽略（ignored）' },
];

const TYPE_FILTER_OPTIONS = [
  { value: 'all', label: '全部异常类型' },
  { value: 'late_callback', label: '迟到回调（late_callback）' },
  { value: 'amount_mismatch', label: '金额不符（amount_mismatch）' },
  { value: 'orphan_callback', label: '无主回调（orphan_callback）' },
  { value: 'refund_failed', label: '退款失败（refund_failed）' },
];

const CANONICAL_TYPES = ['late_callback', 'amount_mismatch', 'orphan_callback', 'refund_failed'];

function formatFen(value?: number | null): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—';
  return `${formatFenAsYuan(value)} 元`;
}

function amountDiff(record: AdminReconcileCase): string {
  if (
    record.expected_amount_fen === null ||
    record.expected_amount_fen === undefined ||
    record.actual_amount_fen === null ||
    record.actual_amount_fen === undefined
  ) {
    return '—';
  }
  const diff = record.actual_amount_fen - record.expected_amount_fen;
  if (!Number.isFinite(diff)) return '—';
  const sign = diff > 0 ? '+' : '';
  return `${sign}${formatFenAsYuan(diff)} 元`;
}

export default function ReconcilePage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [resolveForm] = Form.useForm<ResolveFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [statusFilter, setStatusFilter] = useState<string | undefined>('open');
  const [typeFilter, setTypeFilter] = useState<string>('all');
  const [resolving, setResolving] = useState<AdminReconcileCase | null>(null);
  const [resolveError, setResolveError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const query = useQuery({
    queryKey: ['admin', 'reconcile-cases', page, pageSize, statusFilter],
    queryFn: () => listReconcileCases({ page, pageSize, status: statusFilter }),
  });

  useEffect(() => {
    if (!resolving) return;
    resolveForm.resetFields();
    resolveForm.setFieldsValue({ status: 'resolved', resolution: '' });
  }, [resolving, resolveForm]);

  const items = useMemo(() => query.data?.items ?? [], [query.data]);
  const visibleItems = useMemo(
    () => (typeFilter === 'all' ? items : items.filter((item) => item.type === typeFilter)),
    [items, typeFilter],
  );
  const typeCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const item of items) {
      counts[item.type] = (counts[item.type] ?? 0) + 1;
    }
    return counts;
  }, [items]);

  const handleResolve = async () => {
    if (!resolving) return;
    const values = await resolveForm.validateFields();
    setSubmitting(true);
    setResolveError(undefined);
    try {
      const input: ReconcileResolveInput = {
        status: values.status,
        resolution: values.resolution.trim(),
      };
      await resolveReconcileCase(resolving.id, input);
      message.success('对账异常已处理，处理结果已写入 audit_log 留痕');
      setSubmitting(false);
      setResolving(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'reconcile-cases'] });
    } catch (error) {
      setSubmitting(false);
      setResolveError(error);
    }
  };

  const columns: TableProps<AdminReconcileCase>['columns'] = [
    {
      title: '异常工单',
      key: 'id',
      width: 210,
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Typography.Text code>{record.id}</Typography.Text>
          <Space wrap size={4}>
            <Tag color={RECONCILE_TYPE_COLORS[record.type] ?? 'default'}>
              {RECONCILE_TYPE_LABELS[record.type] ?? record.type}
            </Tag>
            <Tag color={RECONCILE_STATUS_COLORS[record.status] ?? 'default'}>
              {RECONCILE_STATUS_LABELS[record.status] ?? record.status}
            </Tag>
          </Space>
          <Typography.Text type="secondary">{record.type}</Typography.Text>
        </Space>
      ),
    },
    {
      title: '支付 / 订单',
      key: 'refs',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>支付单：{record.payment_id ? <Typography.Text code>{record.payment_id}</Typography.Text> : '—'}</span>
          <span>订单：{record.booking_id ? <Typography.Text code>{record.booking_id}</Typography.Text> : '—'}</span>
          {record.provider ? <Typography.Text type="secondary">渠道：{record.provider}</Typography.Text> : null}
        </Space>
      ),
    },
    {
      title: '金额（期望 / 实际 / 差额）',
      key: 'amounts',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>期望：{formatFen(record.expected_amount_fen)}</span>
          <span>实际：{formatFen(record.actual_amount_fen)}</span>
          <span>差额：{amountDiff(record)}</span>
        </Space>
      ),
    },
    {
      title: '处理结果',
      key: 'resolution',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>{record.resolution || '—'}</span>
          {record.resolved_by ? (
            <Typography.Text type="secondary">
              {record.resolved_by} · {formatDateTime(record.resolved_at)}
            </Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) =>
        record.status === 'open' ? (
          <Button
            type="primary"
            size="small"
            data-testid={`reconcile-resolve-btn-${record.id}`}
            onClick={() => {
              setResolveError(undefined);
              setResolving(record);
            }}
          >
            处理
          </Button>
        ) : (
          <Typography.Text type="secondary">
            已于 {formatDateTime(record.resolved_at)} 处理
          </Typography.Text>
        ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }} data-testid="reconcile-page">
      <Card title="异常对账">
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="支付 / 退款对账异常处理"
            description="迟到回调（late_callback）、金额不符（amount_mismatch）、无主回调（orphan_callback）、退款失败（refund_failed）等异常工单进入本页处理；处理结果写入 reconcile_case 并记录 audit_log（reconcile_case.resolve）。"
          />
          <Space wrap size="middle">
            <Select
              aria-label="对账状态筛选"
              style={{ width: 220 }}
              allowClear
              placeholder="全部状态"
              value={statusFilter}
              options={STATUS_FILTER_OPTIONS}
              onChange={(value) => {
                setStatusFilter(value);
                setPage(1);
              }}
            />
            <Select
              aria-label="异常类型筛选"
              style={{ width: 240 }}
              value={typeFilter}
              options={TYPE_FILTER_OPTIONS}
              onChange={(value) => setTypeFilter(value)}
            />
            <Button onClick={() => void query.refetch()}>刷新</Button>
            <Typography.Text type="secondary">
              异常类型筛选作用于当前页数据（接口仅支持按 status 查询）
            </Typography.Text>
          </Space>
          <Space wrap size="large">
            {CANONICAL_TYPES.map((type) => (
              <Statistic
                key={type}
                title={RECONCILE_TYPE_LABELS[type] ?? type}
                value={typeCounts[type] ?? 0}
                suffix="条"
              />
            ))}
          </Space>
          {query.isError ? (
            <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} />
          ) : null}
          <Table<AdminReconcileCase>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={visibleItems}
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
        open={resolving !== null}
        title={resolving ? `处理异常对账 · ${resolving.id}` : ''}
        okText="确认处理"
        cancelText="取消"
        confirmLoading={submitting}
        destroyOnHidden
        onOk={() => void handleResolve().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) {
            setResolving(null);
            setResolveError(undefined);
          }
        }}
      >
        {resolving ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              异常类型：{RECONCILE_TYPE_LABELS[resolving.type] ?? resolving.type} · 渠道：
              {resolving.provider ?? '—'}
            </Typography.Text>
            {resolving.payment_id ? (
              <Typography.Text>
                支付单：<Typography.Text code>{resolving.payment_id}</Typography.Text>
              </Typography.Text>
            ) : null}
            {resolveError ? <ApiErrorAlert error={resolveError} /> : null}
            <Form<ResolveFormValues>
              form={resolveForm}
              name="reconcileResolve"
              layout="vertical"
              initialValues={{ status: 'resolved', resolution: '' }}
            >
              <Form.Item
                label="处理状态"
                name="status"
                rules={[{ required: true, message: '请选择处理状态' }]}
              >
                <Radio.Group
                  options={[
                    { value: 'resolved', label: '已处理（resolved）' },
                    { value: 'ignored', label: '已忽略（ignored）' },
                  ]}
                />
              </Form.Item>
              <Form.Item
                label="处理说明"
                name="resolution"
                rules={[
                  { required: true, message: '请填写处理说明（写入审计留痕）' },
                  { max: 512, message: '最多 512 个字符' },
                ]}
              >
                <Input.TextArea rows={3} placeholder="处理说明（必填，写入 reconcile_case 与 audit_log）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
