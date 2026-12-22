// 分发任务工作台（T19）：列表/详情/创建/编辑/提交审核/批准/驳回/撤回/失败重试/人工发布回填/归因展示。
// 保留 T17 复核入口的文案、testid 与审核行为；新增完整状态流转操作。
// channel.external=false 时外部渠道任务按开关提示并只读展示（操作按钮禁用），mock 等内部渠道不受影响。

import { useEffect, useMemo, useState, type ReactNode } from 'react';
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
import JsonBlock from '@/components/JsonBlock';
import {
  approveAdminDistributionTask,
  createDistributionTask,
  getDistributionTask,
  getDistributionTaskAttribution,
  listAdminDistributionTasks,
  listChannelAccounts,
  listChannels,
  manualPublishDistributionTask,
  rejectAdminDistributionTask,
  submitDistributionTask,
  updateDistributionTask,
  withdrawDistributionTask,
  type AdminChannelCapability,
  type AdminDistributionTask,
} from '@/lib/api';
import {
  CHANNEL_NAME_LABELS,
  DISTRIBUTION_STATUS_COLORS,
  DISTRIBUTION_STATUS_LABELS,
  channelSupportsAutoPublish,
  externalChannelsDisabled,
} from '@/lib/adminDomain';
import { formatDateTime, formatDateTimeLocalInputToIso } from '@/lib/format';

const STATUS_FILTER_OPTIONS = [
  { value: 'pending_review', label: '待审核（pending_review）' },
  { value: 'draft', label: '草稿（draft）' },
  { value: 'approved', label: '已通过（approved）' },
  { value: 'ready', label: '待发布（ready）' },
  { value: 'rejected', label: '已驳回（rejected）' },
  { value: 'published', label: '已发布（published）' },
  { value: 'failed', label: '失败（failed）' },
  { value: 'withdrawn', label: '已撤回（withdrawn）' },
];

interface TaskFormValues {
  content_id?: string;
  channel_account_id?: string;
  title?: string;
  body?: string;
  media_urls?: string;
  scheduled_at?: string;
  license_id?: string;
}

interface ReviewFormValues {
  note?: string;
}

interface ManualPublishFormValues {
  publish_ref?: string;
  publish_url?: string;
  published_at?: string;
  result?: string;
}

type TaskModal =
  | { kind: 'create' }
  | { kind: 'edit'; record: AdminDistributionTask }
  | { kind: 'review'; action: 'approve' | 'reject'; record: AdminDistributionTask }
  | { kind: 'withdraw'; record: AdminDistributionTask }
  | { kind: 'manual'; record: AdminDistributionTask }
  | { kind: 'detail'; record: AdminDistributionTask };

function parseMediaUrls(value?: string): string[] | undefined {
  const parts = (value ?? '')
    .split(/[\n,]+/)
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
  return parts.length > 0 ? parts : undefined;
}

function parseResultJson(value?: string): Record<string, unknown> | undefined {
  const trimmed = (value ?? '').trim();
  if (!trimmed) return undefined;
  const parsed: unknown = JSON.parse(trimmed);
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
    throw new Error('发布结果须为 JSON 对象');
  }
  return parsed as Record<string, unknown>;
}

function formatGmv(gmvFen?: number): string {
  if (typeof gmvFen !== 'number' || Number.isNaN(gmvFen)) return '—';
  return `¥${(gmvFen / 100).toFixed(2)}`;
}

export default function TaskBoardPanel() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [taskForm] = Form.useForm<TaskFormValues>();
  const [reviewForm] = Form.useForm<ReviewFormValues>();
  const [manualForm] = Form.useForm<ManualPublishFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [statusFilter, setStatusFilter] = useState<string | undefined>('pending_review');
  const [modal, setModal] = useState<TaskModal | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const query = useQuery({
    queryKey: ['admin', 'distribution-tasks', page, pageSize, statusFilter],
    queryFn: () => listAdminDistributionTasks({ page, pageSize, status: statusFilter }),
    retry: false,
  });

  const channelsQuery = useQuery({
    queryKey: ['admin', 'channels'],
    queryFn: listChannels,
    retry: false,
  });

  const accountsQuery = useQuery({
    queryKey: ['admin', 'channel-accounts-for-task'],
    queryFn: () => listChannelAccounts({ page: 1, pageSize: 100 }),
    retry: false,
  });

  const channels = useMemo(() => channelsQuery.data ?? [], [channelsQuery.data]);
  const accounts = useMemo(() => accountsQuery.data?.items ?? [], [accountsQuery.data]);
  const externalDisabled = externalChannelsDisabled(channels);

  const channelByCode = (code?: string): AdminChannelCapability | undefined =>
    channels.find((item) => item.code === code);

  const isExternalTask = (record: AdminDistributionTask): boolean => {
    const channel = channelByCode(record.channel_code);
    if (channel) return channel.is_external === true;
    return false;
  };

  const taskReadOnly = (record: AdminDistributionTask): boolean =>
    externalDisabled && isExternalTask(record);

  const detailQuery = useQuery({
    queryKey: ['admin', 'distribution-task-detail', modal?.kind === 'detail' ? modal.record.id : ''],
    queryFn: () => getDistributionTask(modal && modal.kind === 'detail' ? modal.record.id : ''),
    enabled: modal?.kind === 'detail',
    retry: false,
  });

  const attributionQuery = useQuery({
    queryKey: [
      'admin',
      'distribution-task-attribution',
      modal?.kind === 'detail' ? modal.record.id : '',
    ],
    queryFn: () =>
      getDistributionTaskAttribution(modal && modal.kind === 'detail' ? modal.record.id : ''),
    enabled: modal?.kind === 'detail',
    retry: false,
  });

  useEffect(() => {
    if (!modal) return;
    if (modal.kind === 'create') {
      taskForm.resetFields();
      taskForm.setFieldsValue({
        title: '',
        body: '',
        media_urls: '',
        scheduled_at: '',
        license_id: '',
      });
    } else if (modal.kind === 'edit') {
      taskForm.resetFields();
      taskForm.setFieldsValue({
        title: modal.record.title ?? '',
        body: modal.record.body ?? '',
        media_urls: (modal.record.media_urls ?? []).join('\n'),
        scheduled_at: '',
      });
    } else if (modal.kind === 'review') {
      reviewForm.resetFields();
    } else if (modal.kind === 'manual') {
      manualForm.resetFields();
    }
  }, [modal, taskForm, reviewForm, manualForm]);

  const openModal = (next: TaskModal) => {
    setModalError(undefined);
    setModal(next);
  };

  const closeModal = () => {
    if (submitting) return;
    setModal(null);
    setModalError(undefined);
  };

  const invalidateTasks = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['admin', 'distribution-tasks'] }),
      queryClient.invalidateQueries({ queryKey: ['admin', 'distribution-task-detail'] }),
      queryClient.invalidateQueries({ queryKey: ['admin', 'distribution-task-attribution'] }),
    ]);
  };

  const activeAccountOptions = accounts
    .filter((account) => account.status === 'active')
    .map((account) => {
      const channel = channelByCode(account.channel_code);
      const blocked = externalDisabled && channel?.is_external === true;
      return {
        value: account.id,
        disabled: blocked,
        label: `${account.display_name || account.id} · ${account.channel_code} · 归属 ${
          account.owner_type
        }${blocked ? '（channel.external 未开启，只读不可选）' : ''}`,
      };
    });

  const handleCreateOrEdit = async () => {
    if (!modal || (modal.kind !== 'create' && modal.kind !== 'edit')) return;
    const values = await taskForm.validateFields();
    setSubmitting(true);
    setModalError(undefined);
    try {
      if (modal.kind === 'create') {
        await createDistributionTask({
          content_id: (values.content_id ?? '').trim(),
          channel_account_id: values.channel_account_id ?? '',
          title: (values.title ?? '').trim() || undefined,
          body: (values.body ?? '').trim() || undefined,
          media_urls: parseMediaUrls(values.media_urls),
          scheduled_at: formatDateTimeLocalInputToIso(values.scheduled_at),
          license_id: (values.license_id ?? '').trim() || undefined,
        });
        message.success('分发任务已创建（草稿）');
        setSubmitting(false);
        setModal(null);
        setStatusFilter('draft');
        setPage(1);
      } else {
        await updateDistributionTask(modal.record.id, {
          title: (values.title ?? '').trim() || undefined,
          body: (values.body ?? '').trim() || undefined,
          media_urls: parseMediaUrls(values.media_urls),
          scheduled_at: formatDateTimeLocalInputToIso(values.scheduled_at),
        });
        message.success('分发任务已更新');
        setSubmitting(false);
        setModal(null);
      }
      await invalidateTasks();
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const handleReview = async () => {
    if (!modal || modal.kind !== 'review') return;
    const values = await reviewForm.validateFields();
    const note = (values.note ?? '').trim();
    setSubmitting(true);
    setModalError(undefined);
    try {
      if (modal.action === 'approve') {
        await approveAdminDistributionTask(modal.record.id, note || '审核通过');
        if (channelSupportsAutoPublish(channelByCode(modal.record.channel_code))) {
          message.success('分发任务已审核通过，已进入自动发布队列（发布记录写入 audit_log 留痕）');
        } else {
          message.success('分发任务已审核通过，渠道不支持自动发布，请待发布后人工发布并回填结果');
        }
        // 审核通过后任务进入待发布（ready），切换到待发布筛选便于继续人工发布回填。
        setStatusFilter('ready');
        setPage(1);
      } else {
        await rejectAdminDistributionTask(modal.record.id, note);
        message.success('分发任务已驳回，驳回理由写入 audit_log 留痕');
      }
      setSubmitting(false);
      setModal(null);
      await invalidateTasks();
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const handleWithdraw = async () => {
    if (!modal || modal.kind !== 'withdraw') return;
    setSubmitting(true);
    setModalError(undefined);
    try {
      await withdrawDistributionTask(modal.record.id);
      message.success('分发任务已撤回');
      setSubmitting(false);
      setModal(null);
      await invalidateTasks();
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const handleManualPublish = async () => {
    if (!modal || modal.kind !== 'manual') return;
    const values = await manualForm.validateFields();
    setSubmitting(true);
    setModalError(undefined);
    try {
      let result: Record<string, unknown> | undefined;
      try {
        result = parseResultJson(values.result);
      } catch (error) {
        throw error instanceof Error ? error : new Error('发布结果格式不正确');
      }
      await manualPublishDistributionTask(modal.record.id, {
        publish_ref: (values.publish_ref ?? '').trim(),
        publish_url: (values.publish_url ?? '').trim(),
        published_at: formatDateTimeLocalInputToIso(values.published_at),
        result,
      });
      message.success('人工发布结果已回填，任务状态已更新为已发布');
      setStatusFilter('published');
      setPage(1);
      setSubmitting(false);
      setModal(null);
      await invalidateTasks();
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const handleSubmitTask = async (record: AdminDistributionTask) => {
    setModalError(undefined);
    try {
      await submitDistributionTask(record.id);
      message.success(
        record.status === 'failed'
          ? '失败任务已重试提交，进入待审核'
          : '分发任务已提交审核',
      );
      setStatusFilter('pending_review');
      setPage(1);
      await invalidateTasks();
    } catch (error) {
      message.error(error instanceof Error ? error.message : '提交失败');
    }
  };

  const renderTaskActions = (record: AdminDistributionTask) => {
    const readOnly = taskReadOnly(record);
    const readOnlyTitle = readOnly ? 'channel.external 未开启，外部渠道任务只读展示' : undefined;
    const buttons: ReactNode[] = [];

    if (record.status === 'pending_review') {
      buttons.push(
        <Button
          key="approve"
          type="primary"
          size="small"
          data-testid={`distribution-approve-${record.id}`}
          disabled={readOnly}
          title={readOnlyTitle}
          onClick={() => openModal({ kind: 'review', action: 'approve', record })}
        >
          通过
        </Button>,
        <Button
          key="reject"
          danger
          size="small"
          data-testid={`distribution-reject-${record.id}`}
          disabled={readOnly}
          title={readOnlyTitle}
          onClick={() => openModal({ kind: 'review', action: 'reject', record })}
        >
          驳回
        </Button>,
      );
    }

    if (record.status === 'draft' || record.status === 'rejected' || record.status === 'failed') {
      buttons.push(
        <Button
          key="edit"
          size="small"
          data-testid={`distribution-edit-${record.id}`}
          disabled={readOnly}
          title={readOnlyTitle}
          onClick={() => openModal({ kind: 'edit', record })}
        >
          编辑
        </Button>,
        <Button
          key="submit"
          type="primary"
          size="small"
          data-testid={
            record.status === 'failed'
              ? `distribution-retry-${record.id}`
              : `distribution-submit-${record.id}`
          }
          disabled={readOnly}
          title={readOnlyTitle}
          onClick={() => void handleSubmitTask(record)}
        >
          {record.status === 'failed' ? '失败重试' : record.status === 'rejected' ? '重新提交' : '提交审核'}
        </Button>,
      );
    }

    if (record.status === 'ready') {
      buttons.push(
        <Button
          key="manual"
          type="primary"
          size="small"
          data-testid={`distribution-manual-publish-${record.id}`}
          disabled={readOnly}
          title={readOnlyTitle}
          onClick={() => openModal({ kind: 'manual', record })}
        >
          人工发布回填
        </Button>,
      );
    }

    if (record.status !== 'withdrawn') {
      buttons.push(
        <Button
          key="withdraw"
          size="small"
          data-testid={`distribution-withdraw-${record.id}`}
          disabled={readOnly}
          title={readOnlyTitle}
          onClick={() => openModal({ kind: 'withdraw', record })}
        >
          撤回
        </Button>,
      );
    }

    buttons.push(
      <Button
        key="detail"
        size="small"
        type="link"
        data-testid={`distribution-detail-${record.id}`}
        onClick={() => openModal({ kind: 'detail', record })}
      >
        详情 / 归因
      </Button>,
    );

    return <Space wrap size={4}>{buttons}</Space>;
  };

  const columns: TableProps<AdminDistributionTask>['columns'] = [
    {
      title: '任务',
      key: 'id',
      width: 220,
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Typography.Text code>{record.id}</Typography.Text>
          <Space size={4} wrap>
            <Tag color={DISTRIBUTION_STATUS_COLORS[record.status] ?? 'default'}>
              {DISTRIBUTION_STATUS_LABELS[record.status] ?? record.status}
            </Tag>
            {taskReadOnly(record) ? <Tag color="default">外部渠道只读</Tag> : null}
          </Space>
        </Space>
      ),
    },
    {
      title: '内容 / 渠道账号',
      key: 'refs',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>
            内容：<Typography.Text code>{record.content_id}</Typography.Text>
          </span>
          <span>
            账号：<Typography.Text code>{record.channel_account_id}</Typography.Text>
          </span>
          {record.channel_code ? (
            <Typography.Text type="secondary">
              渠道：{CHANNEL_NAME_LABELS[record.channel_code] ?? record.channel_code}（
              {record.channel_code}）
            </Typography.Text>
          ) : null}
          {record.content_license_id ? (
            <Typography.Text type="secondary">
              授权：<Typography.Text code>{record.content_license_id}</Typography.Text>
            </Typography.Text>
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
          {record.error_message ? (
            <Typography.Text type="danger">失败原因：{record.error_message}</Typography.Text>
          ) : null}
          {record.publish_ref || record.publish_url ? (
            <Typography.Text type="secondary">
              发布结果：{record.publish_ref ?? '—'} · {record.publish_url ?? '—'}
            </Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 280,
      render: (_, record) => renderTaskActions(record),
    },
  ];

  const detailRecord = detailQuery.data ?? (modal?.kind === 'detail' ? modal.record : undefined);
  const attribution = attributionQuery.data;

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="分发任务复核"
        data-testid="distribution-task-board"
        extra={
          <Space>
            <Button
              type="primary"
              data-testid="distribution-create-button"
              onClick={() => openModal({ kind: 'create' })}
            >
              新建分发任务
            </Button>
            <Button onClick={() => void query.refetch()}>刷新</Button>
          </Space>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="分发任务复核视图（T17 入口）"
            description="状态流转：草稿 → 审核（pending_review）→ 待发布 → 已发布 / 失败 / 撤回。审核通过或驳回须留痕（写入 audit_log）；未授权或已撤回内容不可分发。账号矩阵、内容池与人工发布操作由 T19 界面交付；外部发布仅在具备官方 API 时自动执行，否则以人工发布结果为准，模拟/沙盒结果不代表真实发布。"
          />

          {externalDisabled ? (
            <Alert
              data-testid="distribution-external-disabled-notice"
              type="warning"
              showIcon
              message="外部渠道当前未开放（channel.external=false）"
              description="外部渠道任务按开关只读展示，审核、提交、人工发布与撤回操作已禁用；mock 等内部渠道不受影响。请在“功能开关”开启 channel.external 后恢复外部渠道操作。"
            />
          ) : null}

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
            data-testid="distribution-tasks-table"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            locale={{ emptyText: '暂无分发任务' }}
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

      {(modal?.kind === 'create' || modal?.kind === 'edit') && (
        <Modal
          open
          title={modal.kind === 'create' ? '新建分发任务' : `编辑分发任务 · ${modal.record.id}`}
          okText={modal.kind === 'create' ? '创建草稿' : '保存修改'}
          cancelText="取消"
          confirmLoading={submitting}
          destroyOnHidden
          onOk={() => void handleCreateOrEdit().catch(() => undefined)}
          onCancel={closeModal}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {modalError ? <CapabilityNotice error={modalError} /> : null}
            <Alert
              type="info"
              showIcon
              message="任务创建与编辑约束"
              description="仅审核通过且持有有效授权的内容可创建分发任务；账号须为生效且已授权状态；外部渠道还受 channel.external 开关限制。草稿、已驳回与失败任务可编辑并重新提交；content.publish 开关关闭时创建与提交将被拒绝。"
            />
            <Form<TaskFormValues> form={taskForm} layout="vertical" name="distributionTaskForm">
              {modal.kind === 'create' ? (
                <>
                  <Form.Item
                    label="内容 ID"
                    name="content_id"
                    rules={[{ required: true, message: '请填写内容 ID' }]}
                  >
                    <Input placeholder="审核通过的内容 ID" />
                  </Form.Item>
                  <Form.Item
                    label="渠道账号"
                    name="channel_account_id"
                    extra="仅展示生效账号；外部渠道在 channel.external=false 时不可选"
                    rules={[{ required: true, message: '请选择渠道账号' }]}
                  >
                    <Select
                      placeholder="选择已授权渠道账号"
                      options={activeAccountOptions}
                      loading={accountsQuery.isLoading}
                    />
                  </Form.Item>
                  <Form.Item
                    label="授权 ID（license_id，可选）"
                    name="license_id"
                    extra="缺省时服务端按内容与账号归属自动匹配有效授权"
                  >
                    <Input placeholder="content_license ID（可选）" />
                  </Form.Item>
                </>
              ) : null}
              <Form.Item
                label="标题"
                name="title"
                rules={[{ max: 200, message: '最多 200 个字符' }]}
              >
                <Input placeholder="分发标题（可选）" />
              </Form.Item>
              <Form.Item
                label="正文 / 文案"
                name="body"
                rules={[{ max: 5000, message: '最多 5000 个字符' }]}
              >
                <Input.TextArea rows={4} placeholder="渠道发布文案（可选）" />
              </Form.Item>
              <Form.Item
                label="媒体 URL（每行一个或用逗号分隔，可选）"
                name="media_urls"
                extra="仅接受 URL 列表；留空表示无媒体"
              >
                <Input.TextArea rows={2} placeholder="https://cdn.example.com/media/1.jpg" />
              </Form.Item>
              <Form.Item label="计划发布时间（可选）" name="scheduled_at">
                <Input type="datetime-local" />
              </Form.Item>
            </Form>
          </Space>
        </Modal>
      )}

      {modal?.kind === 'review' && (
        <Modal
          open
          title={`${modal.action === 'approve' ? '审核通过' : '驳回'}分发任务 · ${modal.record.id}`}
          okText={modal.action === 'approve' ? '确认通过' : '确认驳回'}
          okButtonProps={modal.action === 'reject' ? { danger: true } : undefined}
          cancelText="取消"
          confirmLoading={submitting}
          destroyOnHidden
          onOk={() => void handleReview().catch(() => undefined)}
          onCancel={closeModal}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              内容：<Typography.Text code>{modal.record.content_id}</Typography.Text> · 账号：
              <Typography.Text code>{modal.record.channel_account_id}</Typography.Text>
            </Typography.Text>
            {modal.action === 'approve' ? (
              <Alert
                type="info"
                showIcon
                message="通过后的流转"
                description={
                  channelSupportsAutoPublish(channelByCode(modal.record.channel_code))
                    ? '该渠道内容发布能力为沙盒/正式可用：通过后进入待发布并自动入队发布（模拟/沙盒结果不代表真实发布）。'
                    : '该渠道无官方内容发布 API：通过后进入待发布（ready），请使用“人工发布回填”登记渠道发布结果。'
                }
              />
            ) : null}
            {modalError ? <CapabilityNotice error={modalError} /> : null}
            <Form<ReviewFormValues> form={reviewForm} name="distributionReview" layout="vertical">
              <Form.Item
                label={modal.action === 'approve' ? '审核说明（可选）' : '驳回理由'}
                name="note"
                rules={
                  modal.action === 'reject'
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
        </Modal>
      )}

      {modal?.kind === 'withdraw' && (
        <Modal
          open
          title={`撤回分发任务 · ${modal.record.id}`}
          okText="确认撤回"
          okButtonProps={{ danger: true }}
          cancelText="取消"
          confirmLoading={submitting}
          destroyOnHidden
          onOk={() => void handleWithdraw()}
          onCancel={closeModal}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {modalError ? <CapabilityNotice error={modalError} /> : null}
            <Typography.Text>
              撤回后任务状态变为“已撤回”（withdrawn），不再进入发布流程；已发布任务撤回仅变更任务状态，不自动删除渠道侧已发布内容。
            </Typography.Text>
            <Typography.Text type="secondary">
              内容：{modal.record.content_id} · 账号：{modal.record.channel_account_id}
            </Typography.Text>
          </Space>
        </Modal>
      )}

      {modal?.kind === 'manual' && (
        <Modal
          open
          title={`人工发布结果回填 · ${modal.record.id}`}
          okText="确认回填"
          cancelText="取消"
          confirmLoading={submitting}
          destroyOnHidden
          onOk={() => void handleManualPublish().catch(() => undefined)}
          onCancel={closeModal}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Alert
              type="info"
              showIcon
              message="人工发布结果回填（待发布 → 已发布）"
              description="仅待发布（ready）任务可回填；需填写渠道侧发布 ID 与发布链接（含 ://）。回填后任务状态变为已发布，并作为后续归因统计依据。"
            />
            {modalError ? <CapabilityNotice error={modalError} /> : null}
            <Form<ManualPublishFormValues>
              form={manualForm}
              layout="vertical"
              name="manualPublishForm"
            >
              <Form.Item
                label="渠道侧发布 ID（publish_ref）"
                name="publish_ref"
                rules={[
                  { required: true, message: '请填写渠道侧发布 ID' },
                  { max: 255, message: '最多 255 个字符' },
                ]}
              >
                <Input placeholder="例如：note-20261222-001" />
              </Form.Item>
              <Form.Item
                label="发布链接（publish_url）"
                name="publish_url"
                rules={[
                  { required: true, message: '请填写发布链接' },
                  { max: 512, message: '最多 512 个字符' },
                  {
                    validator: async (_, value) => {
                      const text = String(value ?? '').trim();
                      if (!text) return;
                      if (!text.includes('://')) {
                        throw new Error('发布链接须为有效 URL（包含 ://）');
                      }
                    },
                  },
                ]}
              >
                <Input placeholder="https://example.com/posts/123" />
              </Form.Item>
              <Form.Item label="实际发布时间（published_at，可选）" name="published_at">
                <Input type="datetime-local" />
              </Form.Item>
              <Form.Item
                label="发布结果（result，可选 JSON 对象）"
                name="result"
                rules={[
                  {
                    validator: async (_, value) => {
                      const text = String(value ?? '').trim();
                      if (!text) return;
                      try {
                        const parsed: unknown = JSON.parse(text);
                        if (
                          typeof parsed !== 'object' ||
                          parsed === null ||
                          Array.isArray(parsed)
                        ) {
                          throw new Error('not-object');
                        }
                      } catch {
                        throw new Error('请输入合法的 JSON 对象');
                      }
                    },
                  },
                ]}
              >
                <Input.TextArea
                  rows={3}
                  placeholder='{"platform":"wechat","operator":"ops"}'
                />
              </Form.Item>
            </Form>
          </Space>
        </Modal>
      )}

      {modal?.kind === 'detail' && (
        <Modal
          open
          width={760}
          title={`分发任务详情 · ${modal.record.id}`}
          footer={<Button onClick={closeModal}>关闭</Button>}
          onCancel={closeModal}
          destroyOnHidden
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <CapabilityNotice
              error={detailQuery.error}
              onRetry={() => void detailQuery.refetch()}
              notImplementedTitle="分发任务详情接口尚未接入"
              notImplementedDescription="GET /v1/distribution-tasks/{id} 未就绪时展示列表中的任务快照。"
            />
            {detailRecord ? (
              <Space direction="vertical" size={4} style={{ width: '100%' }}>
                <Space wrap size={8}>
                  <Tag color={DISTRIBUTION_STATUS_COLORS[detailRecord.status] ?? 'default'}>
                    {DISTRIBUTION_STATUS_LABELS[detailRecord.status] ?? detailRecord.status}
                  </Tag>
                  <Typography.Text>内容：{detailRecord.content_id}</Typography.Text>
                  <Typography.Text>账号：{detailRecord.channel_account_id}</Typography.Text>
                  {detailRecord.channel_code ? (
                    <Typography.Text>渠道：{detailRecord.channel_code}</Typography.Text>
                  ) : null}
                </Space>
                <Typography.Text strong>{detailRecord.title || '（无标题）'}</Typography.Text>
                {detailRecord.body ? <Typography.Text>{detailRecord.body}</Typography.Text> : null}
                {detailRecord.media_urls && detailRecord.media_urls.length > 0 ? (
                  <Typography.Text type="secondary">
                    媒体 URL：{detailRecord.media_urls.join('，')}
                  </Typography.Text>
                ) : null}
                <Typography.Text type="secondary">
                  计划发布：{formatDateTime(detailRecord.scheduled_at)} · 实际发布：
                  {formatDateTime(detailRecord.published_at)}
                </Typography.Text>
                {detailRecord.reject_reason ? (
                  <Typography.Text type="danger">驳回原因：{detailRecord.reject_reason}</Typography.Text>
                ) : null}
                {detailRecord.error_message ? (
                  <Typography.Text type="danger">失败原因：{detailRecord.error_message}</Typography.Text>
                ) : null}
                {detailRecord.publish_ref || detailRecord.publish_url ? (
                  <Alert
                    type="success"
                    showIcon
                    message="发布结果"
                    description={
                      <Space direction="vertical" size={2}>
                        <span>渠道侧发布 ID：{detailRecord.publish_ref ?? '—'}</span>
                        <span>发布链接：{detailRecord.publish_url ?? '—'}</span>
                        {detailRecord.attribution ? (
                          <span>归因参数：{JSON.stringify(detailRecord.attribution)}</span>
                        ) : null}
                      </Space>
                    }
                  />
                ) : null}
                {detailRecord.publish_result ? (
                  <Space direction="vertical" size={2} style={{ width: '100%' }}>
                    <Typography.Text strong>发布结果附加数据</Typography.Text>
                    <JsonBlock value={detailRecord.publish_result} maxHeight={160} />
                  </Space>
                ) : null}
              </Space>
            ) : null}

            <Space direction="vertical" size="small" style={{ width: '100%' }}>
              <Typography.Title level={5} style={{ margin: 0 }}>
                归因数据
              </Typography.Title>
              <CapabilityNotice
                error={attributionQuery.error}
                onRetry={() => void attributionQuery.refetch()}
                notImplementedTitle="归因接口尚未接入"
                notImplementedDescription="GET /v1/distribution-tasks/{id}/attribution 未就绪时仅展示提示，不编造计数。"
              />
              {attributionQuery.isLoading ? (
                <Typography.Text type="secondary">正在加载归因数据…</Typography.Text>
              ) : attribution ? (
                attribution.available === false ? (
                  <Alert
                    data-testid="distribution-attribution-unavailable"
                    type="warning"
                    showIcon
                    message="归因数据暂不可用（不展示编造计数）"
                    description={
                      attribution.note ||
                      '暂无可用分享/归因事件数据；页面不编造曝光、点击、订单或交易额。'
                    }
                  />
                ) : (
                  <Alert
                    data-testid="distribution-attribution-available"
                    type="success"
                    showIcon
                    message="归因数据"
                    description={
                      <Space direction="vertical" size={2}>
                        <Space wrap size={16}>
                          <span data-testid="attribution-views">
                            曝光/浏览量：{attribution.views ?? 0}
                          </span>
                          <span data-testid="attribution-clicks">
                            点击量：{attribution.clicks ?? 0}
                          </span>
                          <span data-testid="attribution-bookings">
                            归因订单数：{attribution.bookings ?? 0}
                          </span>
                          <span data-testid="attribution-gmv">
                            归因交易额：{formatGmv(attribution.gmv_fen)}
                          </span>
                        </Space>
                        {attribution.publish_url ? (
                          <span>发布链接：{attribution.publish_url}</span>
                        ) : null}
                        {attribution.note ? <span>说明：{attribution.note}</span> : null}
                        <span>更新时间：{formatDateTime(attribution.updated_at)}</span>
                      </Space>
                    }
                  />
                )
              ) : null}
            </Space>
          </Space>
        </Modal>
      )}
    </Space>
  );
}
