// 内容审核、举报与申诉处理（平台管理员）。
// 覆盖：内容审核队列（通过/驳回/理由）、审核工单（举报/申诉处理与裁决，含 appeal_of 关联展示）。
// 所有处理动作写入 moderation_case 与 audit_log；界面明示留痕并展示处理人/理由/时间。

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
  Table,
  Tabs,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import {
  decideModerationAppeal,
  listAdminContents,
  listAuditLogs,
  listModerationCases,
  resolveModerationCase,
  reviewAdminContent,
  type AdminContentPost,
  type AdminModerationCase,
  type AdminModerationResolution,
  type ModerationResolveActionInput,
} from '@/lib/api';
import {
  APPEAL_DECISION_OPTIONS,
  CONTENT_REVIEW_STATUS_COLORS,
  CONTENT_REVIEW_STATUS_LABELS,
  CONTENT_TYPE_LABELS,
  MODERATION_RESOLUTION_LABELS,
  MODERATION_RESOLVE_OPTIONS,
  MODERATION_STATUS_COLORS,
  MODERATION_STATUS_LABELS,
  MODERATION_TARGET_LABELS,
  buildAppealLinkIndex,
} from '@/lib/adminDomain';
import { formatDateTime } from '@/lib/format';

interface CaseFilterValues {
  status?: string;
  target_type?: string;
}

type CaseAction =
  | { kind: 'resolve'; record: AdminModerationCase }
  | { kind: 'appeal'; record: AdminModerationCase };

interface CaseActionFormValues {
  resolution: string;
  note: string;
}

interface ContentActionFormValues {
  note: string;
}

interface ContentAction {
  record: AdminContentPost;
  resolution: 'approve' | 'reject_content';
}

const CASE_STATUS_OPTIONS = [
  { value: 'open', label: '待处理（open）' },
  { value: 'appealed', label: '申诉中（appealed）' },
  { value: 'resolved', label: '已处理（resolved）' },
  { value: 'closed', label: '已关闭（closed）' },
];

const TARGET_TYPE_OPTIONS = Object.entries(MODERATION_TARGET_LABELS)
  .filter(([value]) => !['content_post', 'user_report'].includes(value))
  .map(([value, label]) => ({ value, label: `${label}（${value}）` }));

const CONTENT_REVIEW_OPTIONS = [
  { value: 'pending', label: '待审核（pending）' },
  { value: 'approved', label: '已通过（approved）' },
  { value: 'rejected', label: '已驳回（rejected）' },
];

function targetLabel(targetType: string): string {
  return MODERATION_TARGET_LABELS[targetType] ?? targetType;
}

export default function ModerationPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [caseForm] = Form.useForm<CaseFilterValues>();
  const [caseActionForm] = Form.useForm<CaseActionFormValues>();
  const [contentActionForm] = Form.useForm<ContentActionFormValues>();
  const [activeTab, setActiveTab] = useState<'cases' | 'contents'>('cases');

  const [casePage, setCasePage] = useState(1);
  const [casePageSize, setCasePageSize] = useState(10);
  const [caseFilters, setCaseFilters] = useState<CaseFilterValues>({});

  const [contentPage, setContentPage] = useState(1);
  const [contentPageSize, setContentPageSize] = useState(10);
  const [contentReviewStatus, setContentReviewStatus] = useState<string | undefined>(undefined);

  const [caseAction, setCaseAction] = useState<CaseAction | null>(null);
  const [caseActionError, setCaseActionError] = useState<unknown>(undefined);
  const [contentAction, setContentAction] = useState<ContentAction | null>(null);
  const [contentActionError, setContentActionError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const casesQuery = useQuery({
    queryKey: ['admin', 'moderation-cases', casePage, casePageSize, caseFilters],
    queryFn: () =>
      listModerationCases({
        page: casePage,
        pageSize: casePageSize,
        status: caseFilters.status,
        targetType: caseFilters.target_type,
      }),
    enabled: activeTab === 'cases',
  });

  // appeal_of 关联：优先使用 DTO 字段，其次从审计日志显式关联字段补全（兼容服务端 DTO 暂未返回该字段）。
  const appealAuditQuery = useQuery({
    queryKey: ['admin', 'moderation-appeal-links'],
    queryFn: () =>
      listAuditLogs({ page: 1, pageSize: 100, action: 'moderation.case.appeal' }),
    enabled: activeTab === 'cases',
    retry: false,
  });
  const appealLinkIndex = useMemo(
    () => buildAppealLinkIndex(appealAuditQuery.data?.items),
    [appealAuditQuery.data],
  );

  const contentsQuery = useQuery({
    queryKey: ['admin', 'contents', contentPage, contentPageSize, contentReviewStatus],
    queryFn: () =>
      listAdminContents({
        page: contentPage,
        pageSize: contentPageSize,
        reviewStatus: contentReviewStatus,
      }),
    enabled: activeTab === 'contents',
  });

  useEffect(() => {
    if (!caseAction) return;
    caseActionForm.resetFields();
    caseActionForm.setFieldsValue({
      resolution: caseAction.kind === 'resolve' ? 'uphold' : 'restore',
      note: '',
    });
  }, [caseAction, caseActionForm]);

  useEffect(() => {
    if (!contentAction) return;
    contentActionForm.resetFields();
  }, [contentAction, contentActionForm]);

  const appealOf = (record: AdminModerationCase): string | undefined =>
    record.appeal_of ?? appealLinkIndex.appealOfByCaseId[record.id] ?? undefined;
  const appealCaseIdOf = (record: AdminModerationCase): string | undefined =>
    appealLinkIndex.appealCaseIdByOriginalId[record.id] ?? undefined;

  const submitCaseAction = async () => {
    if (!caseAction) return;
    const values = await caseActionForm.validateFields();
    const note = values.note.trim();
    setSubmitting(true);
    setCaseActionError(undefined);
    try {
      if (caseAction.kind === 'resolve') {
        const input: ModerationResolveActionInput = {
          resolution: values.resolution as AdminModerationResolution,
          note,
        };
        await resolveModerationCase(caseAction.record.id, input);
        message.success('审核工单已处理，处置已写入 audit_log 留痕');
      } else {
        await decideModerationAppeal(caseAction.record.id, { resolution: values.resolution, note });
        message.success('申诉已裁决，处置已写入 audit_log 留痕');
      }
      setSubmitting(false);
      setCaseAction(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'moderation-cases'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'moderation-appeal-links'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'contents'] });
    } catch (error) {
      setSubmitting(false);
      setCaseActionError(error);
    }
  };

  const submitContentAction = async () => {
    if (!contentAction) return;
    const values = await contentActionForm.validateFields();
    setSubmitting(true);
    setContentActionError(undefined);
    try {
      await reviewAdminContent(contentAction.record.id, {
        resolution: contentAction.resolution,
        note: values.note.trim(),
      });
      message.success('内容审核已提交，处置已写入 moderation_case 与 audit_log 留痕');
      setSubmitting(false);
      setContentAction(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'contents'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'moderation-cases'] });
    } catch (error) {
      setSubmitting(false);
      setContentActionError(error);
    }
  };

  const caseColumns: TableProps<AdminModerationCase>['columns'] = [
    {
      title: '工单',
      key: 'id',
      width: 200,
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Typography.Text code>{record.id}</Typography.Text>
          <Tag color={MODERATION_STATUS_COLORS[record.status] ?? 'default'}>
            {MODERATION_STATUS_LABELS[record.status] ?? record.status}
          </Tag>
        </Space>
      ),
    },
    {
      title: '目标 / 举报人',
      key: 'target',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>
            {targetLabel(record.target_type)} · <Typography.Text code>{record.target_id}</Typography.Text>
          </span>
          {record.reporter_id ? (
            <Typography.Text type="secondary">举报人：{record.reporter_id}</Typography.Text>
          ) : null}
          {record.appellant_id ? (
            <Typography.Text type="secondary">申诉人：{record.appellant_id}</Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '举报/申诉理由',
      dataIndex: 'reason',
      key: 'reason',
      render: (value?: string) => value || '-',
    },
    {
      title: '申诉关联',
      key: 'appeal',
      render: (_, record) => {
        const originalId = appealOf(record);
        const appealId = appealCaseIdOf(record);
        if (originalId) {
          return (
            <span data-testid={`appeal-link-${record.id}`}>
              申诉单 → 原工单 <Typography.Text code>{originalId}</Typography.Text>
            </span>
          );
        }
        if (appealId) {
          return (
            <span data-testid={`appeal-link-${record.id}`}>
              原工单 → 申诉单 <Typography.Text code>{appealId}</Typography.Text>
            </span>
          );
        }
        return <Typography.Text type="secondary">—</Typography.Text>;
      },
    },
    {
      title: '处理结果',
      key: 'resolution',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>
            {record.resolution
              ? MODERATION_RESOLUTION_LABELS[record.resolution] ?? record.resolution
              : '—'}
          </span>
          {record.resolution_note ? (
            <Typography.Text type="secondary">理由：{record.resolution_note}</Typography.Text>
          ) : null}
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
      render: (_, record) => {
        const isAppealCase = Boolean(appealOf(record));
        if (record.status === 'appealed' || (isAppealCase && record.status === 'open')) {
          return (
            <Button
              type="primary"
              size="small"
              data-testid={`moderation-appeal-btn-${record.id}`}
              onClick={() => {
                setCaseActionError(undefined);
                setCaseAction({ kind: 'appeal', record });
              }}
            >
              裁决申诉
            </Button>
          );
        }
        if (record.status === 'open') {
          return (
            <Button
              type="primary"
              size="small"
              data-testid={`moderation-resolve-btn-${record.id}`}
              onClick={() => {
                setCaseActionError(undefined);
                setCaseAction({ kind: 'resolve', record });
              }}
            >
              处理
            </Button>
          );
        }
        return <Typography.Text type="secondary">已处理</Typography.Text>;
      },
    },
  ];

  const contentColumns: TableProps<AdminContentPost>['columns'] = [
    {
      title: '内容',
      key: 'content',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong>{record.title}</Typography.Text>
          <Typography.Text code>{record.id}</Typography.Text>
          {record.body ? (
            <Typography.Text type="secondary">
              {record.body.length > 80 ? `${record.body.slice(0, 80)}…` : record.body}
            </Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '类型',
      dataIndex: 'type',
      key: 'type',
      render: (value: string) => <Tag color="blue">{CONTENT_TYPE_LABELS[value] ?? value}</Tag>,
    },
    {
      title: '商户',
      dataIndex: 'merchant_id',
      key: 'merchant_id',
      render: (value: string) => <Typography.Text code>{value}</Typography.Text>,
    },
    {
      title: '审核状态',
      dataIndex: 'review_status',
      key: 'review_status',
      render: (value: string) => (
        <Tag color={CONTENT_REVIEW_STATUS_COLORS[value] ?? 'default'}>
          {CONTENT_REVIEW_STATUS_LABELS[value] ?? value}
        </Tag>
      ),
    },
    {
      title: '浏览 / 点赞 / 分享',
      key: 'stats',
      render: (_, record) => (
        <span>
          {record.stats?.views ?? 0} / {record.stats?.likes ?? 0} / {record.stats?.shares ?? 0}
        </span>
      ),
    },
    {
      title: '发布时间',
      dataIndex: 'published_at',
      key: 'published_at',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) => (
        <Space>
          {record.review_status !== 'approved' ? (
            <Button
              type="primary"
              size="small"
              data-testid={`content-approve-btn-${record.id}`}
              onClick={() => {
                setContentActionError(undefined);
                setContentAction({ record, resolution: 'approve' });
              }}
            >
              通过
            </Button>
          ) : null}
          {record.review_status !== 'rejected' ? (
            <Button
              danger
              size="small"
              data-testid={`content-reject-btn-${record.id}`}
              onClick={() => {
                setContentActionError(undefined);
                setContentAction({ record, resolution: 'reject_content' });
              }}
            >
              驳回
            </Button>
          ) : null}
        </Space>
      ),
    },
  ];

  const casesTab = (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Alert
        type="info"
        showIcon
        message="举报 → 审核 → 处置/驳回 → 申诉 → 复核 全流程写入 moderation_case 与 audit_log"
        description="处理时须填写理由（留痕处理人、理由、时间）。申诉工单通过 appeal_of 关联原工单；正常负面评价不得仅因低分被删除或隐藏。"
      />
      <Form<CaseFilterValues>
        name="moderationCaseFilter"
        form={caseForm}
        layout="inline"
        onFinish={(values) => {
          setCasePage(1);
          setCaseFilters({
            status: values.status || undefined,
            target_type: values.target_type || undefined,
          });
        }}
      >
        <Form.Item name="status" label="状态">
          <Select allowClear placeholder="全部状态" style={{ width: 180 }} options={CASE_STATUS_OPTIONS} />
        </Form.Item>
        <Form.Item name="target_type" label="目标类型">
          <Select allowClear placeholder="全部类型" style={{ width: 200 }} options={TARGET_TYPE_OPTIONS} />
        </Form.Item>
        <Form.Item>
          <Space>
            <Button type="primary" htmlType="submit">
              查询
            </Button>
            <Button
              onClick={() => {
                caseForm.resetFields();
                setCasePage(1);
                setCaseFilters({});
              }}
            >
              重置
            </Button>
          </Space>
        </Form.Item>
      </Form>
      {casesQuery.isError ? (
        <ApiErrorAlert error={casesQuery.error} onRetry={() => void casesQuery.refetch()} />
      ) : null}
      <Table<AdminModerationCase>
        rowKey="id"
        loading={casesQuery.isLoading}
        columns={caseColumns}
        dataSource={casesQuery.data?.items ?? []}
        pagination={{
          current: casesQuery.data?.page ?? casePage,
          pageSize: casesQuery.data?.page_size ?? casePageSize,
          total: casesQuery.data?.total ?? 0,
          showSizeChanger: true,
          showTotal: (total) => `共 ${total} 条`,
          onChange: (nextPage, nextPageSize) => {
            setCasePage(nextPageSize === casePageSize ? nextPage : 1);
            setCasePageSize(nextPageSize);
          },
        }}
      />
    </Space>
  );

  const contentsTab = (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Alert
        type="info"
        showIcon
        message="内容审核队列"
        description="审核结论：通过（approve）或驳回（reject_content），理由必填并写入 moderation_case 与 audit_log。正常负面评价不得仅因低分被删除或隐藏。"
      />
      <Space wrap>
        <Select
          allowClear
          aria-label="审核状态筛选"
          placeholder="全部审核状态"
          style={{ width: 220 }}
          value={contentReviewStatus}
          options={CONTENT_REVIEW_OPTIONS}
          onChange={(value) => {
            setContentReviewStatus(value);
            setContentPage(1);
          }}
        />
        <Button onClick={() => void contentsQuery.refetch()}>刷新</Button>
      </Space>
      {contentsQuery.isError ? (
        <ApiErrorAlert error={contentsQuery.error} onRetry={() => void contentsQuery.refetch()} />
      ) : null}
      <Table<AdminContentPost>
        rowKey="id"
        loading={contentsQuery.isLoading}
        columns={contentColumns}
        dataSource={contentsQuery.data?.items ?? []}
        pagination={{
          current: contentsQuery.data?.page ?? contentPage,
          pageSize: contentsQuery.data?.page_size ?? contentPageSize,
          total: contentsQuery.data?.total ?? 0,
          showSizeChanger: true,
          showTotal: (total) => `共 ${total} 条`,
          onChange: (nextPage, nextPageSize) => {
            setContentPage(nextPageSize === contentPageSize ? nextPage : 1);
            setContentPageSize(nextPageSize);
          },
        }}
      />
    </Space>
  );

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }} data-testid="moderation-page">
      <Card title="内容审核与举报申诉">
        <Tabs
          activeKey={activeTab}
          onChange={(key) => setActiveTab(key as 'cases' | 'contents')}
          items={[
            {
              key: 'cases',
              label: <span data-testid="moderation-cases-tab">审核工单（举报 / 申诉）</span>,
              children: casesTab,
            },
            {
              key: 'contents',
              label: <span data-testid="moderation-contents-tab">内容审核队列</span>,
              children: contentsTab,
            },
          ]}
        />
      </Card>

      <Modal
        open={caseAction !== null}
        title={
          caseAction
            ? caseAction.kind === 'resolve'
              ? `处理审核工单 · ${caseAction.record.id}`
              : `裁决申诉 · ${caseAction.record.id}`
            : ''
        }
        okText={caseAction?.kind === 'resolve' ? '确认处理' : '确认裁决'}
        cancelText="取消"
        confirmLoading={submitting}
        width={620}
        destroyOnHidden
        onOk={() => void submitCaseAction().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) {
            setCaseAction(null);
            setCaseActionError(undefined);
          }
        }}
      >
        {caseAction ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              目标：{targetLabel(caseAction.record.target_type)} ·
              <Typography.Text code>{caseAction.record.target_id}</Typography.Text>
              {appealOf(caseAction.record) ? (
                <>
                  {' '}· 申诉关联原工单 <Typography.Text code>{appealOf(caseAction.record)}</Typography.Text>
                </>
              ) : null}
            </Typography.Text>
            {caseAction.record.reason ? (
              <Typography.Text>举报/申诉理由：{caseAction.record.reason}</Typography.Text>
            ) : null}
            {caseActionError ? <ApiErrorAlert error={caseActionError} /> : null}
            <Form<CaseActionFormValues>
              form={caseActionForm}
              name="moderationCaseAction"
              layout="vertical"
              initialValues={{
                resolution: caseAction.kind === 'resolve' ? 'uphold' : 'restore',
                note: '',
              }}
            >
              <Form.Item
                label={caseAction.kind === 'resolve' ? '处理结论' : '申诉裁决'}
                name="resolution"
                rules={[{ required: true, message: '请选择处理结论' }]}
              >
                <Radio.Group
                  options={
                    caseAction.kind === 'resolve'
                      ? MODERATION_RESOLVE_OPTIONS.map((item) => ({ ...item }))
                      : APPEAL_DECISION_OPTIONS.map((item) => ({ ...item }))
                  }
                />
              </Form.Item>
              <Form.Item
                label="处理说明"
                name="note"
                rules={[
                  { required: true, message: '请填写处理理由（写入审计留痕）' },
                  { max: 1000, message: '最多 1000 个字符' },
                ]}
              >
                <Input.TextArea rows={3} placeholder="处理理由（必填，写入 moderation_case 与 audit_log）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>

      <Modal
        open={contentAction !== null}
        title={
          contentAction
            ? `审核内容 · ${contentAction.resolution === 'approve' ? '通过' : '驳回'} · ${contentAction.record.id}`
            : ''
        }
        okText={contentAction?.resolution === 'approve' ? '确认通过' : '确认驳回'}
        okButtonProps={contentAction?.resolution === 'reject_content' ? { danger: true } : undefined}
        cancelText="取消"
        confirmLoading={submitting}
        destroyOnHidden
        onOk={() => void submitContentAction().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) {
            setContentAction(null);
            setContentActionError(undefined);
          }
        }}
      >
        {contentAction ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text strong>{contentAction.record.title}</Typography.Text>
            {contentActionError ? <ApiErrorAlert error={contentActionError} /> : null}
            <Form<ContentActionFormValues>
              form={contentActionForm}
              name="contentReviewAction"
              layout="vertical"
            >
              <Form.Item
                label="审核理由"
                name="note"
                rules={[
                  { required: true, message: '请填写审核理由（写入审计留痕）' },
                  { max: 1000, message: '最多 1000 个字符' },
                ]}
              >
                <Input.TextArea rows={3} placeholder="审核理由（必填，写入 moderation_case 与 audit_log）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
