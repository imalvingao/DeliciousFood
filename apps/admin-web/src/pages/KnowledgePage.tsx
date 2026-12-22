// 知识条目管理（T21）：草稿 → 审核（待审核）→ 发布 → 归档，支持驳回退回草稿与标签。
// 数据接口：GET/POST /v1/admin/knowledge/entries、review/publish/archive；
// 审核/发布/归档均写入审计留痕；服务端仅允许 platform_admin（前端路由同时做角色守卫）。

import { useState } from 'react';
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
  archiveKnowledgeEntry,
  createKnowledgeEntry,
  listAdminKnowledgeEntries,
  publishKnowledgeEntry,
  reviewKnowledgeEntry,
  type AdminKnowledgeEntry,
  type KnowledgeEntryInput,
} from '@/lib/api';
import {
  KNOWLEDGE_STATUS_COLORS,
  KNOWLEDGE_STATUS_LABELS,
  parseKnowledgeTags,
  validateKnowledgeTags,
} from '@/lib/adminDomain';
import { formatDateTime } from '@/lib/format';

interface CreateFormValues {
  category: string;
  title: string;
  content: string;
  tags?: string;
}

interface ReviewFormValues {
  note?: string;
}

type KnowledgeAction = 'submit' | 'reject' | 'publish' | 'archive';

interface ActionState {
  entry: AdminKnowledgeEntry;
  action: KnowledgeAction;
}

const STATUS_OPTIONS = [
  { value: 'draft', label: '草稿（draft）' },
  { value: 'in_review', label: '待审核（in_review）' },
  { value: 'published', label: '已发布（published）' },
  { value: 'archived', label: '已归档（archived）' },
];

const ACTION_META: Record<
  KnowledgeAction,
  { title: string; okText: string; successMessage: string; hint: string; noteRequired?: boolean }
> = {
  submit: {
    title: '提交审核',
    okText: '确认提交审核',
    successMessage: '知识条目已提交审核，状态变为待审核',
    hint: '提交后进入待审核，可继续发布或驳回退回草稿；审核说明可选并写入审计日志。',
  },
  reject: {
    title: '驳回退回草稿',
    okText: '确认驳回',
    successMessage: '知识条目已驳回并退回草稿',
    hint: '驳回原因必填，退回草稿后可在修改内容后重新提交审核。',
    noteRequired: true,
  },
  publish: {
    title: '发布知识条目',
    okText: '确认发布',
    successMessage: '知识条目已发布，版本号已递增并对外可见',
    hint: '仅待审核条目可发布；发布后普通登录用户可在已发布知识列表中查看。',
  },
  archive: {
    title: '归档知识条目',
    okText: '确认归档',
    successMessage: '知识条目已归档，不再对外可见',
    hint: '归档后不可恢复为其他状态，请确认该条目不再需要对外展示。',
  },
};

function statusTag(entry: AdminKnowledgeEntry) {
  return (
    <Tag
      color={KNOWLEDGE_STATUS_COLORS[entry.status] ?? 'default'}
      data-testid={`knowledge-status-${entry.id}`}
    >
      {KNOWLEDGE_STATUS_LABELS[entry.status] ?? entry.status}
    </Tag>
  );
}

export default function KnowledgePage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [createForm] = Form.useForm<CreateFormValues>();
  const [reviewForm] = Form.useForm<ReviewFormValues>();

  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [statusFilter, setStatusFilter] = useState<string | undefined>(undefined);

  const [createOpen, setCreateOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [createError, setCreateError] = useState<unknown>(undefined);

  const [actionState, setActionState] = useState<ActionState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [actionError, setActionError] = useState<unknown>(undefined);

  const listQuery = useQuery({
    queryKey: ['knowledge', 'admin', page, pageSize, statusFilter],
    queryFn: () =>
      listAdminKnowledgeEntries({
        page,
        pageSize,
        status: statusFilter,
      }),
  });

  const invalidateList = async () => {
    await queryClient.invalidateQueries({ queryKey: ['knowledge', 'admin'] });
  };

  const openCreate = () => {
    createForm.resetFields();
    setCreateError(undefined);
    setCreateOpen(true);
  };

  const handleCreate = async () => {
    if (creating) return;
    let values: CreateFormValues;
    try {
      values = await createForm.validateFields();
    } catch {
      return;
    }
    const tags = parseKnowledgeTags(values.tags);
    const input: KnowledgeEntryInput = {
      category: values.category.trim(),
      title: values.title.trim(),
      content: values.content.trim(),
      ...(tags.length > 0 ? { tags } : {}),
    };
    setCreating(true);
    setCreateError(undefined);
    try {
      await createKnowledgeEntry(input);
      message.success('知识条目已创建（草稿）');
      setCreateOpen(false);
      setCreating(false);
      // 新条目为草稿；清除状态筛选与页码以确保可见
      setStatusFilter(undefined);
      setPage(1);
      await invalidateList();
    } catch (error) {
      setCreating(false);
      setCreateError(error);
    }
  };

  const openAction = (entry: AdminKnowledgeEntry, action: KnowledgeAction) => {
    setActionError(undefined);
    reviewForm.resetFields();
    setActionState({ entry, action });
  };

  const handleAction = async () => {
    if (!actionState || submitting) return;
    const { entry, action } = actionState;
    let note: string | undefined;
    if (action === 'submit' || action === 'reject') {
      try {
        const values = await reviewForm.validateFields();
        note = values.note?.trim() || undefined;
      } catch {
        return;
      }
    }
    setSubmitting(true);
    setActionError(undefined);
    try {
      if (action === 'submit') {
        await reviewKnowledgeEntry(entry.id, {
          resolution: 'approve',
          ...(note ? { note } : {}),
        });
      } else if (action === 'reject') {
        await reviewKnowledgeEntry(entry.id, {
          resolution: 'reject',
          ...(note ? { note } : {}),
        });
      } else if (action === 'publish') {
        await publishKnowledgeEntry(entry.id);
      } else {
        await archiveKnowledgeEntry(entry.id);
      }
      message.success(ACTION_META[action].successMessage);
      setSubmitting(false);
      setActionState(null);
      await invalidateList();
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const columns: TableProps<AdminKnowledgeEntry>['columns'] = [
    {
      title: '知识条目',
      key: 'entry',
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Typography.Text strong>{record.title}</Typography.Text>
          <Typography.Text code>{record.id}</Typography.Text>
          {record.content ? (
            <Typography.Paragraph
              type="secondary"
              ellipsis={{ rows: 2 }}
              style={{ marginBottom: 0, maxWidth: 460 }}
            >
              {record.content}
            </Typography.Paragraph>
          ) : null}
        </Space>
      ),
    },
    {
      title: '分类 / 标签',
      key: 'category',
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Tag color="blue">{record.category || '未分类'}</Tag>
          <Space wrap size={4}>
            {(record.tags ?? []).map((tag) => (
              <Tag key={tag}>{tag}</Tag>
            ))}
            {(record.tags ?? []).length === 0 ? (
              <Typography.Text type="secondary">—</Typography.Text>
            ) : null}
          </Space>
        </Space>
      ),
    },
    {
      title: '状态',
      key: 'status',
      render: (_, record) => statusTag(record),
    },
    {
      title: '版本',
      key: 'version',
      render: (_, record) => (record.version !== undefined ? `v${record.version}` : '—'),
    },
    {
      title: '更新时间',
      key: 'updated_at',
      render: (_, record) => formatDateTime(record.updated_at ?? record.created_at ?? ''),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) => {
        const status = record.status;
        const actions: Array<{ action: KnowledgeAction; label: string; danger?: boolean; primary?: boolean }> = [];
        if (status === 'draft') {
          actions.push({ action: 'submit', label: '提交审核', primary: true });
          actions.push({ action: 'archive', label: '归档', danger: true });
        } else if (status === 'in_review') {
          actions.push({ action: 'publish', label: '发布', primary: true });
          actions.push({ action: 'reject', label: '驳回', danger: true });
          actions.push({ action: 'archive', label: '归档' });
        } else if (status === 'published') {
          actions.push({ action: 'archive', label: '归档', danger: true });
        }
        if (actions.length === 0) {
          return <Typography.Text type="secondary">已归档</Typography.Text>;
        }
        return (
          <Space wrap>
            {actions.map((item) => (
              <Button
                key={item.action}
                size="small"
                type={item.primary ? 'primary' : 'default'}
                danger={item.danger}
                data-testid={`knowledge-${item.action}-${record.id}`}
                onClick={() => openAction(record, item.action)}
              >
                {item.label}
              </Button>
            ))}
          </Space>
        );
      },
    },
  ];

  const meta = actionState ? ACTION_META[actionState.action] : null;

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }} data-testid="knowledge-page">
      <Card
        title="知识条目管理"
        extra={
          <Space>
            <Button onClick={() => void listQuery.refetch()}>刷新</Button>
            <Button type="primary" data-testid="knowledge-create-open" onClick={openCreate}>
              新建知识条目
            </Button>
          </Space>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="生命周期：草稿 → 审核 → 发布 → 归档"
            description="新建条目为草稿；提交审核后进入待审核（可发布或驳回退回草稿）；发布后版本号递增并对外可见；归档后不可恢复。审核、发布与归档操作均写入审计日志。"
          />
          <Space wrap align="center">
            <Typography.Text>状态筛选</Typography.Text>
            <Select
              allowClear
              aria-label="状态筛选"
              data-testid="knowledge-status-filter"
              placeholder="全部状态"
              style={{ width: 200 }}
              value={statusFilter}
              onChange={(value?: string) => {
                setPage(1);
                setStatusFilter(value || undefined);
              }}
              options={STATUS_OPTIONS}
            />
          </Space>
          <CapabilityNotice
            error={listQuery.error}
            onRetry={() => void listQuery.refetch()}
            notImplementedTitle="知识条目接口尚未接入"
            notImplementedDescription="GET /v1/admin/knowledge/entries 由 T20 提供；接口未就绪时保持空数据，不编造条目。"
          />
          <Table<AdminKnowledgeEntry>
            rowKey="id"
            loading={listQuery.isLoading}
            columns={columns}
            dataSource={listQuery.data?.items ?? []}
            locale={{ emptyText: '暂无知识条目' }}
            pagination={{
              current: listQuery.data?.page ?? page,
              pageSize: listQuery.data?.page_size ?? pageSize,
              total: listQuery.data?.total ?? 0,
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
        open={createOpen}
        title="新建知识条目"
        okText="创建条目"
        cancelText="取消"
        confirmLoading={creating}
        destroyOnHidden
        onOk={() => void handleCreate()}
        onCancel={() => {
          if (!creating) {
            setCreateOpen(false);
            setCreateError(undefined);
          }
        }}
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {createError ? <CapabilityNotice error={createError} /> : null}
          <Form<CreateFormValues> form={createForm} name="knowledgeCreate" layout="vertical">
            <Form.Item
              label="分类"
              name="category"
              rules={[
                { required: true, message: '请填写分类' },
                { max: 64, message: '分类长度不能超过 64' },
              ]}
            >
              <Input placeholder="如：经营技巧 / 平台规则" />
            </Form.Item>
            <Form.Item
              label="标题"
              name="title"
              rules={[
                { required: true, message: '请填写标题' },
                { max: 200, message: '标题长度不能超过 200' },
              ]}
            >
              <Input placeholder="知识条目标题" />
            </Form.Item>
            <Form.Item
              label="内容"
              name="content"
              rules={[
                { required: true, message: '请填写内容' },
                { max: 20000, message: '内容长度不能超过 20000' },
              ]}
            >
              <Input.TextArea rows={5} placeholder="知识条目正文（支持 Markdown）" />
            </Form.Item>
            <Form.Item
              label="标签（可选，逗号分隔）"
              name="tags"
              rules={[
                {
                  validator: async (_, value?: string) => {
                    const error = validateKnowledgeTags(value);
                    if (error) throw new Error(error);
                  },
                },
              ]}
            >
              <Input placeholder="如：备货,发布时机（最多 20 个）" />
            </Form.Item>
          </Form>
        </Space>
      </Modal>

      <Modal
        open={actionState !== null}
        title={actionState && meta ? `${meta.title} · ${actionState.entry.title}` : ''}
        okText={meta?.okText}
        okButtonProps={{ danger: actionState?.action === 'reject' || actionState?.action === 'archive' }}
        cancelText="取消"
        confirmLoading={submitting}
        destroyOnHidden
        onOk={() => void handleAction()}
        onCancel={() => {
          if (!submitting) {
            setActionState(null);
            setActionError(undefined);
          }
        }}
      >
        {actionState && meta ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Alert type="info" showIcon message={meta.hint} />
            {actionError ? <CapabilityNotice error={actionError} /> : null}
            {actionState.action === 'submit' || actionState.action === 'reject' ? (
              <Form<ReviewFormValues> form={reviewForm} name="knowledgeReview" layout="vertical">
                <Form.Item
                  label={actionState.action === 'reject' ? '驳回原因' : '审核说明（可选）'}
                  name="note"
                  rules={
                    actionState.action === 'reject'
                      ? [
                          { required: true, message: '请填写驳回原因' },
                          { max: 500, message: '最多 500 个字符' },
                        ]
                      : [{ max: 500, message: '最多 500 个字符' }]
                  }
                >
                  <Input.TextArea
                    rows={3}
                    placeholder={
                      actionState.action === 'reject'
                        ? '驳回原因（必填，写入审计留痕）'
                        : '审核说明（可选，写入审计留痕）'
                    }
                  />
                </Form.Item>
              </Form>
            ) : null}
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
