// AI 建议复核（列表 + 证据窗口/样本量/不确定性/降级标记 + 通过/驳回/反馈）。
// 数据接口由 T20 提供；接口未就绪（NOT_IMPLEMENTED）或开关关闭（FEATURE_DISABLED）时优雅展示空数据与说明。
// AI 建议不直接更改库存/价格，审批/拒绝/反馈均写入审计留痕。

import { useEffect, useMemo, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import CapabilityNotice from '@/components/CapabilityNotice';
import JsonBlock from '@/components/JsonBlock';
import {
  approveAiAdvice,
  createAiAdvice,
  fetchAiStatus,
  feedbackAiAdvice,
  getAiAdvice,
  listAiAdvice,
  listCities,
  rejectAiAdvice,
  type AdminAiAdvice,
} from '@/lib/api';
import {
  AI_APPROVAL_COLORS,
  AI_APPROVAL_LABELS,
  AI_ASSISTANT_LABELS,
  AI_CONFIDENCE_LABELS,
  AI_DEGRADED_NOTICE,
  AI_RUN_STATUS_COLORS,
  AI_RUN_STATUS_LABELS,
  AI_STATUS_COLORS,
  AI_STATUS_LABELS,
  cityAdviceLines,
  evidenceWindowForDisplay,
  readAiEvidence,
} from '@/lib/adminDomain';
import { formatDateTime } from '@/lib/format';

interface FilterValues {
  assistant_type?: string;
  status?: string;
  scope_type?: string;
  scope_id?: string;
}

interface ApproveFormValues {
  note?: string;
}

interface RejectFormValues {
  reason: string;
}

interface FeedbackFormValues {
  adopted: boolean;
  rating?: number | null;
  effect_note?: string;
}

const ASSISTANT_OPTIONS = Object.entries(AI_ASSISTANT_LABELS).map(([value, label]) => ({
  value,
  label: `${label}（${value}）`,
}));

const RUN_STATUS_OPTIONS = [
  { value: 'succeeded', label: '已生成（succeeded）' },
  { value: 'failed', label: '失败（failed）' },
  { value: 'pending', label: '待审批（pending）' },
  { value: 'approved', label: '已通过（approved）' },
  { value: 'rejected', label: '已驳回（rejected）' },
];

const CITY_TASK_OPTIONS = [
  { value: 'city.content_plan', label: '内容计划（city.content_plan）' },
  { value: 'city.recommendation', label: '推荐草稿（city.recommendation）' },
  { value: 'city.training_task', label: '培训任务（city.training_task）' },
];

const AI_POLL_INTERVAL_MS = 300;
const AI_POLL_MAX_ATTEMPTS = 40;

/** 轮询生成任务（POST 202 返回 job_id，GET /v1/ai/advice/{job_id} 返回 queued/running 或最终建议）。 */
async function pollAiAdvice(jobId: string): Promise<AdminAiAdvice> {
  let latest: AdminAiAdvice | undefined;
  for (let attempt = 0; attempt < AI_POLL_MAX_ATTEMPTS; attempt += 1) {
    latest = await getAiAdvice(jobId);
    if (latest.status === 'succeeded' || latest.status === 'failed') {
      return latest;
    }
    await new Promise((resolve) => setTimeout(resolve, AI_POLL_INTERVAL_MS));
  }
  if (latest) return latest;
  throw new Error('AI 建议生成超时，请稍后在建议列表中查看');
}

const SCOPE_OPTIONS = [
  { value: 'platform', label: '平台（platform）' },
  { value: 'city', label: '城市（city）' },
  { value: 'merchant', label: '商户（merchant）' },
];

function evidenceSummary(record: AdminAiAdvice) {
  return readAiEvidence(record);
}

export default function AiAdvicePage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [filterForm] = Form.useForm<FilterValues>();
  const [approveForm] = Form.useForm<ApproveFormValues>();
  const [rejectForm] = Form.useForm<RejectFormValues>();
  const [feedbackForm] = Form.useForm<FeedbackFormValues>();

  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [filters, setFilters] = useState<FilterValues>({});

  const [detailId, setDetailId] = useState<string | null>(null);
  const [approveTarget, setApproveTarget] = useState<AdminAiAdvice | null>(null);
  const [rejectTarget, setRejectTarget] = useState<AdminAiAdvice | null>(null);
  const [feedbackTarget, setFeedbackTarget] = useState<AdminAiAdvice | null>(null);
  const [actionError, setActionError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  // 城市助手与内容计划入口（仅 ai.city 开关开启时展示）
  const [cityId, setCityId] = useState<string | undefined>(undefined);
  const [cityTask, setCityTask] = useState('city.content_plan');
  const [cityTopic, setCityTopic] = useState('');
  const [cityGenerating, setCityGenerating] = useState(false);
  const [cityError, setCityError] = useState<unknown>(undefined);
  const [cityResult, setCityResult] = useState<AdminAiAdvice | null>(null);
  const [cityPendingNote, setCityPendingNote] = useState('');

  const statusQuery = useQuery({
    queryKey: ['ai', 'status'],
    queryFn: fetchAiStatus,
    retry: false,
  });

  const cityEnabled = statusQuery.isSuccess && statusQuery.data?.assistants?.city === true;

  const citiesQuery = useQuery({
    queryKey: ['ai', 'cities'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
    enabled: cityEnabled,
    retry: false,
  });

  useEffect(() => {
    if (!cityEnabled) return;
    const items = citiesQuery.data?.items ?? [];
    if (items.length > 0 && !items.some((item) => item.id === cityId)) {
      setCityId(items[0]?.id);
    }
  }, [cityEnabled, citiesQuery.data, cityId]);

  const listQuery = useQuery({
    queryKey: ['ai', 'advice', page, pageSize, filters],
    queryFn: () =>
      listAiAdvice({
        page,
        pageSize,
        assistantType: filters.assistant_type,
        status: filters.status,
        scopeType: filters.scope_type,
        scopeId: filters.scope_id?.trim() || undefined,
      }),
    retry: false,
  });

  const detailQuery = useQuery({
    queryKey: ['ai', 'advice', 'detail', detailId],
    queryFn: () => getAiAdvice(detailId as string),
    enabled: Boolean(detailId),
    retry: false,
  });

  useEffect(() => {
    if (approveTarget) {
      approveForm.resetFields();
    }
  }, [approveTarget, approveForm]);

  useEffect(() => {
    if (rejectTarget) {
      rejectForm.resetFields();
    }
  }, [rejectTarget, rejectForm]);

  useEffect(() => {
    if (feedbackTarget) {
      feedbackForm.resetFields();
      feedbackForm.setFieldsValue({ adopted: true, rating: null, effect_note: '' });
    }
  }, [feedbackTarget, feedbackForm]);

  const statusInfo = statusQuery.data;
  const degradedProvider = statusInfo?.status === 'degraded' || statusInfo?.status === 'disabled';

  const invalidateAll = async () => {
    await queryClient.invalidateQueries({ queryKey: ['ai', 'advice'] });
    await queryClient.invalidateQueries({ queryKey: ['ai', 'status'] });
  };

  const handleCityGenerate = async () => {
    if (cityGenerating) return;
    setCityError(undefined);
    setCityPendingNote('');
    if (!cityId) {
      setCityError(new Error('请先选择城市'));
      return;
    }
    setCityGenerating(true);
    try {
      const topic = cityTopic.trim();
      const accepted = await createAiAdvice({
        assistant_type: 'city',
        task_type: cityTask,
        scope_type: 'city',
        scope_id: cityId,
        ...(topic ? { constraints: { topic } } : {}),
      });
      const advice = await pollAiAdvice(accepted.job_id);
      if (advice.status === 'failed') {
        setCityResult(null);
        setCityError(new Error('AI 生成失败，请稍后重试'));
      } else if (advice.status === 'succeeded') {
        setCityResult(advice);
        message.success('城市助手建议已生成，请人工审核后使用');
        await queryClient.invalidateQueries({ queryKey: ['ai', 'advice'] });
      } else {
        setCityResult(null);
        setCityPendingNote('生成仍在处理中，请稍后刷新 AI 建议列表查看结果。');
      }
    } catch (error) {
      setCityResult(null);
      setCityError(error);
    } finally {
      setCityGenerating(false);
    }
  };

  const handleApprove = async () => {
    if (!approveTarget) return;
    const values = await approveForm.validateFields();
    setSubmitting(true);
    setActionError(undefined);
    try {
      await approveAiAdvice(approveTarget.id, values.note ?? '');
      message.success('AI 建议已审批通过，审批人已记录并写入 audit_log');
      setSubmitting(false);
      setApproveTarget(null);
      await invalidateAll();
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const handleReject = async () => {
    if (!rejectTarget) return;
    const values = await rejectForm.validateFields();
    setSubmitting(true);
    setActionError(undefined);
    try {
      await rejectAiAdvice(rejectTarget.id, values.reason.trim());
      message.success('AI 建议已驳回，驳回理由已写入 audit_log');
      setSubmitting(false);
      setRejectTarget(null);
      await invalidateAll();
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const handleFeedback = async () => {
    if (!feedbackTarget) return;
    const values = await feedbackForm.validateFields();
    setSubmitting(true);
    setActionError(undefined);
    try {
      await feedbackAiAdvice(feedbackTarget.id, {
        adopted: values.adopted,
        ...(typeof values.rating === 'number' ? { rating: values.rating } : {}),
        ...(values.effect_note?.trim() ? { effect_note: values.effect_note.trim() } : {}),
      });
      message.success('反馈已记录（adopted/实际效果），已写入 audit_log 留痕');
      setSubmitting(false);
      setFeedbackTarget(null);
      await invalidateAll();
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const columns: TableProps<AdminAiAdvice>['columns'] = [
    {
      title: 'AI 建议',
      key: 'advice',
      render: (_, record) => {
        const evidence = evidenceSummary(record);
        return (
          <Space direction="vertical" size={2}>
            <Space wrap size={4}>
              <Typography.Text strong>{record.title || record.task_type}</Typography.Text>
              {evidence.degraded ? (
                <Tag color="orange" data-testid={`ai-degraded-tag-${record.id}`}>
                  降级输出
                </Tag>
              ) : null}
            </Space>
            {evidence.degraded ? (
              <Typography.Text type="warning" data-testid={`ai-degraded-notice-${record.id}`}>
                {evidence.notice ?? AI_DEGRADED_NOTICE}
              </Typography.Text>
            ) : null}
            <Typography.Text type="secondary">
              {record.summary || '（无摘要）'}
            </Typography.Text>
            <Typography.Text code>{record.id}</Typography.Text>
          </Space>
        );
      },
    },
    {
      title: '助手 / 任务',
      key: 'assistant',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Tag color="blue">{AI_ASSISTANT_LABELS[record.assistant_type] ?? record.assistant_type}</Tag>
          <Typography.Text type="secondary">{record.task_type}</Typography.Text>
        </Space>
      ),
    },
    {
      title: '范围',
      key: 'scope',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>{record.scope_type}</span>
          <Typography.Text code>{record.scope_id}</Typography.Text>
        </Space>
      ),
    },
    {
      title: '状态 / 审批',
      key: 'status',
      render: (_, record) => (
        <Space direction="vertical" size={4}>
          <Tag color={AI_RUN_STATUS_COLORS[record.status] ?? 'default'}>
            {AI_RUN_STATUS_LABELS[record.status] ?? record.status}
          </Tag>
          {record.approval_status ? (
            <Tag color={AI_APPROVAL_COLORS[record.approval_status] ?? 'default'}>
              {AI_APPROVAL_LABELS[record.approval_status] ?? record.approval_status}
            </Tag>
          ) : null}
        </Space>
      ),
    },
    {
      title: '证据窗口 / 样本量 / 不确定性',
      key: 'evidence',
      render: (_, record) => {
        const evidence = evidenceSummary(record);
        return (
          <Space direction="vertical" size={0}>
            <span data-testid={`ai-advice-evidence-${record.id}`}>
              证据窗口：{evidence.windowText}
            </span>
            <Typography.Text type="secondary">样本量：{evidence.sampleSizeText}</Typography.Text>
            <Typography.Text type="secondary">不确定性：{evidence.uncertaintyText}</Typography.Text>
          </Space>
        );
      },
    },
    {
      title: '置信度',
      dataIndex: 'confidence',
      key: 'confidence',
      render: (value?: string) => (value ? AI_CONFIDENCE_LABELS[value] ?? value : '—'),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) => (
        <Space wrap>
          <Button size="small" onClick={() => setDetailId(record.id)}>
            详情
          </Button>
          {record.approval_status === 'pending' ? (
            <>
              <Button
                type="primary"
                size="small"
                data-testid={`ai-advice-approve-${record.id}`}
                onClick={() => {
                  setActionError(undefined);
                  setApproveTarget(record);
                }}
              >
                通过
              </Button>
              <Button
                danger
                size="small"
                data-testid={`ai-advice-reject-${record.id}`}
                onClick={() => {
                  setActionError(undefined);
                  setRejectTarget(record);
                }}
              >
                驳回
              </Button>
            </>
          ) : null}
          <Button
            size="small"
            data-testid={`ai-advice-feedback-${record.id}`}
            onClick={() => {
              setActionError(undefined);
              setFeedbackTarget(record);
            }}
          >
            反馈
          </Button>
        </Space>
      ),
    },
  ];

  const detailData = detailQuery.data;
  const detailEvidence = useMemo(
    () => (detailData ? readAiEvidence(detailData) : null),
    [detailData],
  );
  const cityResultEvidence = useMemo(
    () => (cityResult ? readAiEvidence(cityResult) : null),
    [cityResult],
  );
  const cityLines = useMemo(() => (cityResult ? cityAdviceLines(cityResult) : []), [cityResult]);

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }} data-testid="ai-advice-page">
      <Card title="AI 服务状态" data-testid="ai-status-card">
        {statusQuery.isError ? (
          <CapabilityNotice
            error={statusQuery.error}
            onRetry={() => void statusQuery.refetch()}
            notImplementedTitle="AI 服务状态接口尚未接入"
            notImplementedDescription="GET /v1/ai/status 由 T20 提供；接口未就绪时 AI 建议页面保持空数据与降级提示能力。"
          />
        ) : null}
        {statusQuery.isSuccess && statusInfo ? (
          <Space direction="vertical" size="small" style={{ width: '100%' }}>
            <Space wrap>
              <Tag color={AI_STATUS_COLORS[statusInfo.status] ?? 'default'}>
                {AI_STATUS_LABELS[statusInfo.status] ?? statusInfo.status}
              </Tag>
              <Typography.Text>提供方：{statusInfo.provider || '未配置'}</Typography.Text>
            </Space>
            {degradedProvider ? (
              <Alert
                data-testid="ai-degraded-banner"
                type={statusInfo.status === 'degraded' ? 'warning' : 'info'}
                showIcon
                message={
                  statusInfo.status === 'degraded'
                    ? 'AI 当前处于降级模式'
                    : 'AI 未启用'
                }
                description={
                  statusInfo.message ||
                  (statusInfo.status === 'degraded'
                    ? AI_DEGRADED_NOTICE
                    : '未配置模型服务商时使用降级模板并明确提示；AI 降级不阻断下单、核销、退款等核心交易。')
                }
              />
            ) : null}
            <Space wrap size="middle">
              {(['material', 'business', 'city'] as const).map((assistant) => (
                <Tag
                  key={assistant}
                  color={statusInfo.assistants?.[assistant] ? 'green' : 'default'}
                >
                  {AI_ASSISTANT_LABELS[assistant]}：{statusInfo.assistants?.[assistant] ? '可用' : '不可用'}
                </Tag>
              ))}
            </Space>
          </Space>
        ) : null}
      </Card>

      {cityEnabled ? (
        <Card
          title="城市助手与内容计划"
          data-testid="city-assistant-card"
          extra={<Typography.Text type="secondary">仅生成建议草稿，不自动发布</Typography.Text>}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Alert
              type="info"
              showIcon
              message="城市运营助手"
              description="选择城市与任务类型，生成城市推荐草稿、内容计划或培训任务建议；结果展示证据窗口、样本量、不确定性与降级标记，须人工审核后使用，不自动发布内容。"
            />
            <CapabilityNotice
              error={citiesQuery.error}
              onRetry={() => void citiesQuery.refetch()}
              notImplementedTitle="城市列表接口尚未接入"
            />
            <Space wrap align="end" size="middle">
              <Space direction="vertical" size={4}>
                <Typography.Text>城市</Typography.Text>
                <Select
                  aria-label="城市"
                  data-testid="city-assistant-city"
                  style={{ width: 240 }}
                  placeholder="选择城市"
                  loading={citiesQuery.isLoading}
                  value={cityId}
                  onChange={(value: string) => setCityId(value)}
                  options={(citiesQuery.data?.items ?? []).map((city) => ({
                    value: city.id,
                    label: `${city.name}（${city.code}）`,
                  }))}
                  notFoundContent={citiesQuery.isLoading ? '加载中…' : '暂无可用城市'}
                />
              </Space>
              <Space direction="vertical" size={4}>
                <Typography.Text>任务类型</Typography.Text>
                <Select
                  aria-label="任务类型"
                  data-testid="city-assistant-task"
                  style={{ width: 290 }}
                  value={cityTask}
                  onChange={(value: string) => setCityTask(value)}
                  options={CITY_TASK_OPTIONS}
                />
              </Space>
              <Space direction="vertical" size={4}>
                <Typography.Text>主题/方向（可选）</Typography.Text>
                <Input
                  aria-label="主题/方向（可选）"
                  data-testid="city-assistant-topic"
                  style={{ width: 230 }}
                  value={cityTopic}
                  onChange={(event) => setCityTopic(event.target.value)}
                  placeholder="如：周末夜宵活动"
                />
              </Space>
              <Button
                type="primary"
                data-testid="city-assistant-generate"
                loading={cityGenerating}
                disabled={!cityId || cityGenerating}
                onClick={() => void handleCityGenerate()}
              >
                生成城市建议
              </Button>
            </Space>
            {cityPendingNote ? (
              <Alert data-testid="city-assistant-pending" type="info" showIcon message={cityPendingNote} />
            ) : null}
            {cityError ? <CapabilityNotice error={cityError} /> : null}
            {cityResult ? (
              <Card size="small" title="生成结果" data-testid="city-assistant-result">
                <Space direction="vertical" size="middle" style={{ width: '100%' }}>
                  {cityResultEvidence?.degraded ? (
                    <Alert
                      data-testid="city-assistant-degraded"
                      type="warning"
                      showIcon
                      message="降级输出"
                      description={
                        <span data-testid="city-assistant-degraded-notice">
                          {cityResultEvidence.notice ?? AI_DEGRADED_NOTICE}
                        </span>
                      }
                    />
                  ) : null}
                  <Descriptions
                    size="small"
                    column={2}
                    items={[
                      { key: 'task', label: '任务类型', children: cityResult.task_type },
                      {
                        key: 'status',
                        label: '生成状态',
                        children: AI_RUN_STATUS_LABELS[cityResult.status] ?? cityResult.status,
                      },
                      {
                        key: 'evidence_window',
                        label: '证据窗口',
                        children: cityResultEvidence?.windowText ?? '未提供证据窗口',
                        span: 2,
                      },
                      {
                        key: 'sample_size',
                        label: '样本量',
                        children: cityResultEvidence?.sampleSizeText ?? '未提供',
                      },
                      {
                        key: 'confidence',
                        label: '置信度',
                        children: cityResult.confidence
                          ? AI_CONFIDENCE_LABELS[cityResult.confidence] ?? cityResult.confidence
                          : '—',
                      },
                      {
                        key: 'uncertainty',
                        label: '不确定性说明',
                        children: cityResultEvidence?.uncertaintyText ?? '未提供不确定性说明',
                        span: 2,
                      },
                    ]}
                  />
                  {cityResult.title || cityResult.summary ? (
                    <Typography.Paragraph style={{ marginBottom: 0 }}>
                      {cityResult.title ? (
                        <Typography.Text strong>{cityResult.title}：</Typography.Text>
                      ) : null}
                      {cityResult.summary || ''}
                    </Typography.Paragraph>
                  ) : null}
                  {cityLines.length > 0 ? (
                    <Space direction="vertical" size={2} data-testid="city-assistant-lines">
                      {cityLines.map((line, index) => (
                        <Typography.Text key={`${index}-${line}`}>{line}</Typography.Text>
                      ))}
                    </Space>
                  ) : null}
                  <Card size="small" title="结构化建议内容（content_json）">
                    <JsonBlock value={cityResult.content_json ?? {}} maxHeight={260} />
                  </Card>
                </Space>
              </Card>
            ) : null}
          </Space>
        </Card>
      ) : null}

      <Card
        title="AI 建议复核"
        extra={<Button onClick={() => void listQuery.refetch()}>刷新</Button>}
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="人工确认与留痕"
            description="AI 建议不直接更改库存、价格、收费规则或发布内容；通过/驳回/反馈均记录处理人与理由并写入审计日志。经营建议须展示证据窗口、样本量与不确定性说明，降级输出标注“降级输出”。"
          />

          <CapabilityNotice
            error={listQuery.error}
            onRetry={() => void listQuery.refetch()}
            notImplementedTitle="AI 建议接口尚未接入"
            notImplementedDescription="AI 建议数据接口由 T20 提供；接口未就绪或功能开关关闭时页面展示空数据并说明原因，不编造建议内容。"
          />

          <Form<FilterValues>
            name="aiAdviceFilter"
            form={filterForm}
            layout="inline"
            onFinish={(values) => {
              setPage(1);
              setFilters({
                assistant_type: values.assistant_type || undefined,
                status: values.status || undefined,
                scope_type: values.scope_type || undefined,
                scope_id: values.scope_id?.trim() || undefined,
              });
            }}
          >
            <Form.Item name="assistant_type" label="助手">
              <Select allowClear placeholder="全部助手" style={{ width: 190 }} options={ASSISTANT_OPTIONS} />
            </Form.Item>
            <Form.Item name="status" label="生成状态">
              <Select allowClear placeholder="全部状态" style={{ width: 180 }} options={RUN_STATUS_OPTIONS} />
            </Form.Item>
            <Form.Item name="scope_type" label="范围类型">
              <Select allowClear placeholder="全部范围" style={{ width: 170 }} options={SCOPE_OPTIONS} />
            </Form.Item>
            <Form.Item name="scope_id" label="范围 ID">
              <Input allowClear placeholder="scope_id" style={{ width: 190 }} />
            </Form.Item>
            <Form.Item>
              <Space>
                <Button type="primary" htmlType="submit">
                  查询
                </Button>
                <Button
                  onClick={() => {
                    filterForm.resetFields();
                    setPage(1);
                    setFilters({});
                  }}
                >
                  重置
                </Button>
              </Space>
            </Form.Item>
          </Form>

          <Table<AdminAiAdvice>
            rowKey="id"
            loading={listQuery.isLoading}
            columns={columns}
            dataSource={listQuery.data?.items ?? []}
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
        open={detailId !== null}
        title="AI 建议详情"
        width={760}
        footer={<Button onClick={() => setDetailId(null)}>关闭</Button>}
        onCancel={() => setDetailId(null)}
        destroyOnHidden
      >
        {detailQuery.isLoading ? <Spin /> : null}
        {detailQuery.isError ? (
          <CapabilityNotice
            error={detailQuery.error}
            onRetry={() => void detailQuery.refetch()}
            notImplementedTitle="AI 建议详情接口尚未接入"
            notImplementedDescription="GET /v1/ai/advice/{id} 由 T20 提供。"
          />
        ) : null}
        {detailData && detailEvidence ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {detailEvidence.degraded ? (
              <Alert
                data-testid="ai-detail-degraded-banner"
                type="warning"
                showIcon
                message="降级输出"
                description={
                  <Space direction="vertical" size={2}>
                    <span data-testid="ai-detail-degraded-notice">
                      {detailEvidence.notice ?? AI_DEGRADED_NOTICE}
                    </span>
                    {detailEvidence.degradedReason ? (
                      <Space size={4}>
                        <Typography.Text type="secondary">降级原因：</Typography.Text>
                        <Typography.Text type="secondary">{detailEvidence.degradedReason}</Typography.Text>
                      </Space>
                    ) : null}
                  </Space>
                }
              />
            ) : null}
            <Descriptions
              column={2}
              size="small"
              items={[
                { key: 'id', label: '建议 ID', children: <Typography.Text code>{detailData.id}</Typography.Text>, span: 2 },
                {
                  key: 'assistant',
                  label: '助手',
                  children: AI_ASSISTANT_LABELS[detailData.assistant_type] ?? detailData.assistant_type,
                },
                { key: 'task_type', label: '任务类型', children: detailData.task_type },
                { key: 'scope', label: '范围', children: `${detailData.scope_type} / ${detailData.scope_id}`, span: 2 },
                {
                  key: 'status',
                  label: '生成状态',
                  children: AI_RUN_STATUS_LABELS[detailData.status] ?? detailData.status,
                },
                {
                  key: 'approval',
                  label: '审批状态',
                  children: detailData.approval_status
                    ? AI_APPROVAL_LABELS[detailData.approval_status] ?? detailData.approval_status
                    : '—',
                },
                { key: 'provider', label: '提供方', children: detailData.provider || '未配置' },
                {
                  key: 'confidence',
                  label: '置信度',
                  children: detailData.confidence
                    ? AI_CONFIDENCE_LABELS[detailData.confidence] ?? detailData.confidence
                    : '—',
                },
                {
                  key: 'evidence_window',
                  label: '证据窗口',
                  children: detailEvidence.windowText,
                  span: 2,
                },
                {
                  key: 'sample_size',
                  label: '样本量',
                  children: detailEvidence.sampleSizeText,
                },
                {
                  key: 'degraded',
                  label: '降级标记',
                  children: detailEvidence.degraded ? '是（降级输出）' : '否',
                },
                {
                  key: 'uncertainty',
                  label: '不确定性说明',
                  children: detailEvidence.uncertaintyText,
                  span: 2,
                },
                { key: 'approved_by', label: '审批人', children: detailData.approved_by || '—' },
                { key: 'updated_at', label: '更新时间', children: formatDateTime(detailData.updated_at) },
              ]}
            />
            <Card size="small" title="建议摘要">
              <Typography.Paragraph style={{ marginBottom: 0 }}>
                {detailData.title ? <Typography.Text strong>{detailData.title}：</Typography.Text> : null}
                {detailData.summary || '—'}
              </Typography.Paragraph>
            </Card>
            <Card size="small" title="证据窗口原始数据">
              <JsonBlock value={evidenceWindowForDisplay(detailData)} maxHeight={180} />
            </Card>
            <Card size="small" title="结构化建议内容（content_json）">
              <JsonBlock value={detailData.content_json ?? {}} maxHeight={260} />
            </Card>
            {detailData.feedback ? (
              <Card size="small" title="人工反馈（feedback）">
                <JsonBlock value={detailData.feedback} maxHeight={180} />
              </Card>
            ) : null}
          </Space>
        ) : null}
      </Modal>

      <Modal
        open={approveTarget !== null}
        title={approveTarget ? `审批通过 AI 建议 · ${approveTarget.id}` : ''}
        okText="确认通过"
        cancelText="取消"
        confirmLoading={submitting}
        destroyOnHidden
        onOk={() => void handleApprove().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) {
            setApproveTarget(null);
            setActionError(undefined);
          }
        }}
      >
        {approveTarget ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text type="secondary">
              审批通过后记录审批人并写入 audit_log；AI 建议不会直接修改库存或价格，相关动作仍需人工执行。
            </Typography.Text>
            {actionError ? <CapabilityNotice error={actionError} /> : null}
            <Form<ApproveFormValues> form={approveForm} name="aiApprove" layout="vertical">
              <Form.Item label="审批说明（可选）" name="note">
                <Input.TextArea rows={3} placeholder="审批说明（写入审计留痕）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>

      <Modal
        open={rejectTarget !== null}
        title={rejectTarget ? `驳回 AI 建议 · ${rejectTarget.id}` : ''}
        okText="确认驳回"
        okButtonProps={{ danger: true }}
        cancelText="取消"
        confirmLoading={submitting}
        destroyOnHidden
        onOk={() => void handleReject().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) {
            setRejectTarget(null);
            setActionError(undefined);
          }
        }}
      >
        {rejectTarget ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {actionError ? <CapabilityNotice error={actionError} /> : null}
            <Form<RejectFormValues> form={rejectForm} name="aiReject" layout="vertical">
              <Form.Item
                label="驳回理由"
                name="reason"
                rules={[
                  { required: true, message: '请填写驳回理由' },
                  { max: 255, message: '最多 255 个字符' },
                ]}
              >
                <Input.TextArea rows={3} placeholder="驳回理由（必填，写入审计留痕）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>

      <Modal
        open={feedbackTarget !== null}
        title={feedbackTarget ? `反馈 AI 建议 · ${feedbackTarget.id}` : ''}
        okText="提交反馈"
        cancelText="取消"
        confirmLoading={submitting}
        destroyOnHidden
        onOk={() => void handleFeedback().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) {
            setFeedbackTarget(null);
            setActionError(undefined);
          }
        }}
      >
        {feedbackTarget ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {actionError ? <CapabilityNotice error={actionError} /> : null}
            <Form<FeedbackFormValues>
              form={feedbackForm}
              name="aiFeedback"
              layout="vertical"
              initialValues={{ adopted: true, rating: null, effect_note: '' }}
            >
              <Form.Item
                label="是否采纳"
                name="adopted"
                rules={[{ required: true, message: '请选择是否采纳' }]}
              >
                <Radio.Group
                  options={[
                    { value: true, label: '已采纳' },
                    { value: false, label: '未采纳' },
                  ]}
                />
              </Form.Item>
              <Form.Item label="评分（1-5，可选）" name="rating">
                <InputNumber min={1} max={5} precision={0} style={{ width: 160 }} />
              </Form.Item>
              <Form.Item label="实际效果说明（可选）" name="effect_note">
                <Input.TextArea rows={3} placeholder="采纳后的实际效果（写入审计留痕）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
