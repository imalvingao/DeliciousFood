// 分发任务复核视图入口（审核通过/驳回 + 留痕提示）。
// 数据接口由 T18 提供、完整账号矩阵/内容池/人工发布操作由 T19 交付；
// 本页兼容接口未就绪（NOT_IMPLEMENTED）、开关关闭（FEATURE_DISABLED）与空数据状态。

import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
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
import { useQuery, useQueryClient } from '@tanstack/react-query';
import CapabilityNotice from '@/components/CapabilityNotice';
import {
  approveAdminDistributionTask,
  listAdminDistributionTasks,
  rejectAdminDistributionTask,
  type AdminDistributionTask,
} from '@/lib/api';
import {
  DISTRIBUTION_STATUS_COLORS,
  DISTRIBUTION_STATUS_LABELS,
} from '@/lib/adminDomain';
import { formatDateTime } from '@/lib/format';

interface ReviewAction {
  kind: 'approve' | 'reject';
  record: AdminDistributionTask;
}

interface ReviewFormValues {
  note?: string;
}

const STATUS_FILTER_OPTIONS = [
  { value: 'pending_review', label: '待审核（pending_review）' },
  { value: 'draft', label: '草稿（draft）' },
  { value: 'approved', label: '已通过（approved）' },
  { value: 'rejected', label: '已驳回（rejected）' },
  { value: 'published', label: '已发布（published）' },
  { value: 'failed', label: '失败（failed）' },
  { value: 'withdrawn', label: '已撤回（withdrawn）' },
];

export default function DistributionTasksPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [reviewForm] = Form.useForm<ReviewFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [statusFilter, setStatusFilter] = useState<string | undefined>('pending_review');
  const [action, setAction] = useState<ReviewAction | null>(null);
  const [actionError, setActionError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const query = useQuery({
    queryKey: ['admin', 'distribution-tasks', page, pageSize, statusFilter],
    queryFn: () =>
      listAdminDistributionTasks({ page, pageSize, status: statusFilter }),
    retry: false,
  });

  useEffect(() => {
    if (!action) return;
    reviewForm.resetFields();
  }, [action, reviewForm]);

  const handleSubmit = async () => {
    if (!action) return;
    const values = await reviewForm.validateFields();
    const note = (values.note ?? '').trim();
    setSubmitting(true);
    setActionError(undefined);
    try {
      if (action.kind === 'approve') {
        await approveAdminDistributionTask(action.record.id, note || '审核通过');
        message.success('分发任务已审核通过，审核记录写入 audit_log 留痕');
      } else {
        await rejectAdminDistributionTask(action.record.id, note);
        message.success('分发任务已驳回，驳回理由写入 audit_log 留痕');
      }
      setSubmitting(false);
      setAction(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'distribution-tasks'] });
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const columns: TableProps<AdminDistributionTask>['columns'] = [
    {
      title: '任务',
      key: 'id',
      width: 220,
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Typography.Text code>{record.id}</Typography.Text>
          <Tag color={DISTRIBUTION_STATUS_COLORS[record.status] ?? 'default'}>
            {DISTRIBUTION_STATUS_LABELS[record.status] ?? record.status}
          </Tag>
        </Space>
      ),
    },
    {
      title: '内容 / 渠道账号',
      key: 'refs',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>内容：<Typography.Text code>{record.content_id}</Typography.Text></span>
          <span>账号：<Typography.Text code>{record.channel_account_id}</Typography.Text></span>
          {record.channel_code ? (
            <Typography.Text type="secondary">渠道：{record.channel_code}</Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '标题 / 正文',
      key: 'content',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong>{record.title || '（无标题）'}</Typography.Text>
          {record.body ? (
            <Typography.Text type="secondary">
              {record.body.length > 80 ? `${record.body.slice(0, 80)}…` : record.body}
            </Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '计划发布时间',
      dataIndex: 'scheduled_at',
      key: 'scheduled_at',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '提交 / 审核',
      key: 'review',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          {record.submitted_by ? (
            <Typography.Text type="secondary">提交人：{record.submitted_by}</Typography.Text>
          ) : null}
          {record.reviewed_by ? (
            <Typography.Text type="secondary">
              审核人：{record.reviewed_by} · {formatDateTime(record.reviewed_at)}
            </Typography.Text>
          ) : null}
          {record.reject_reason ? (
            <Typography.Text type="danger">驳回原因：{record.reject_reason}</Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) =>
        record.status === 'pending_review' ? (
          <Space>
            <Button
              type="primary"
              size="small"
              data-testid={`distribution-approve-${record.id}`}
              onClick={() => {
                setActionError(undefined);
                setAction({ kind: 'approve', record });
              }}
            >
              通过
            </Button>
            <Button
              danger
              size="small"
              data-testid={`distribution-reject-${record.id}`}
              onClick={() => {
                setActionError(undefined);
                setAction({ kind: 'reject', record });
              }}
            >
              驳回
            </Button>
          </Space>
        ) : (
          <Typography.Text type="secondary">—</Typography.Text>
        ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }} data-testid="distribution-tasks-page">
      <Card
        title="分发任务复核"
        extra={<Button onClick={() => void query.refetch()}>刷新</Button>}
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="分发任务复核视图（T17 入口）"
            description="状态流转：草稿 → 审核（pending_review）→ 待发布 → 已发布 / 失败 / 撤回。审核通过或驳回须留痕（写入 audit_log）；未授权或已撤回内容不可分发。账号矩阵、内容池与人工发布操作由 T19 界面交付；外部发布仅在具备官方 API 时自动执行，否则以人工发布结果为准，模拟/沙盒结果不代表真实发布。"
          />
          <Space wrap size="middle">
            <Select
              aria-label="分发任务状态筛选"
              style={{ width: 240 }}
              allowClear
              placeholder="全部状态"
              value={statusFilter}
              options={STATUS_FILTER_OPTIONS}
              onChange={(value) => {
                setStatusFilter(value);
                setPage(1);
              }}
            />
          </Space>

          <CapabilityNotice
            error={query.error}
            onRetry={() => void query.refetch()}
            notImplementedTitle="分发任务接口尚未接入"
            notImplementedDescription="分发任务数据接口由 T18 提供；接口未就绪或 content.publish 开关关闭时页面展示空数据与提示，不编造任务记录。"
          />

          <Table<AdminDistributionTask>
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
        open={action !== null}
        title={
          action
            ? `${action.kind === 'approve' ? '审核通过' : '驳回'}分发任务 · ${action.record.id}`
            : ''
        }
        okText={action?.kind === 'approve' ? '确认通过' : '确认驳回'}
        okButtonProps={action?.kind === 'reject' ? { danger: true } : undefined}
        cancelText="取消"
        confirmLoading={submitting}
        destroyOnHidden
        onOk={() => void handleSubmit().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) {
            setAction(null);
            setActionError(undefined);
          }
        }}
      >
        {action ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              内容：<Typography.Text code>{action.record.content_id}</Typography.Text> · 账号：
              <Typography.Text code>{action.record.channel_account_id}</Typography.Text>
            </Typography.Text>
            {actionError ? <CapabilityNotice error={actionError} /> : null}
            <Form<ReviewFormValues> form={reviewForm} name="distributionReview" layout="vertical">
              <Form.Item
                label={action.kind === 'approve' ? '审核说明（可选）' : '驳回理由'}
                name="note"
                rules={
                  action.kind === 'reject'
                    ? [
                        { required: true, message: '请填写驳回理由' },
                        { max: 512, message: '最多 512 个字符' },
                      ]
                    : [{ max: 512, message: '最多 512 个字符' }]
                }
              >
                <Input.TextArea rows={3} placeholder="审核说明 / 驳回理由（写入审计留痕）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
