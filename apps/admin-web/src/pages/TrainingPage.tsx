// 培训任务（T16）：培训下发、状态跟踪与完成反馈。

import { useEffect, useMemo, useState } from 'react';
import {
  App,
  Button,
  Card,
  Empty,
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
import ApiErrorAlert from '@/components/ApiErrorAlert';
import {
  createAgentTrainingTask,
  listAgentCities,
  listAgentMerchants,
  listAgentTrainingTasks,
  listAgents,
  patchAgentTrainingTask,
  type AdminTrainingTask,
  type CreateTrainingTaskInput,
  type PatchTrainingTaskInput,
} from '@/lib/api';
import { useAuth } from '@/lib/auth-context';
import {
  formatDateTime,
  formatDateTimeLocalInputToIso,
  TRAINING_STATUS_COLORS,
  TRAINING_STATUS_LABELS,
  TRAINING_STATUS_NEXT,
} from '@/lib/format';

interface CreateFormValues {
  title: string;
  description?: string;
  owner_type: 'merchant' | 'agent';
  owner_id: string;
  city_id?: string;
  assignee_user_id?: string;
  due_at?: string;
}

interface UpdateFormValues {
  status?: string;
  feedback_note?: string;
  assignee_user_id?: string;
  due_at?: string;
}

type ModalState = { type: 'create' } | { type: 'update'; task: AdminTrainingTask };

function summarizeFeedback(task: AdminTrainingTask): string {
  const source = task.feedback ?? task.result;
  if (!source) return '-';
  const note = source.note;
  if (typeof note === 'string' && note.trim()) return note;
  const text = JSON.stringify(source);
  return text.length > 80 ? `${text.slice(0, 80)}…` : text;
}

export default function TrainingPage() {
  const { message } = App.useApp();
  const { roles } = useAuth();
  const isPlatformAdmin = roles.includes('platform_admin');
  const queryClient = useQueryClient();
  const [createForm] = Form.useForm<CreateFormValues>();
  const [updateForm] = Form.useForm<UpdateFormValues>();
  const ownerType = Form.useWatch('owner_type', createForm) ?? 'merchant';
  const [statusFilter, setStatusFilter] = useState<string | undefined>(undefined);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [modal, setModal] = useState<ModalState | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const citiesQuery = useQuery({
    queryKey: ['agent', 'cities', 'options'],
    queryFn: listAgentCities,
  });
  const merchantsQuery = useQuery({
    queryKey: ['agent', 'merchants', 'options'],
    queryFn: () => listAgentMerchants({ page: 1, pageSize: 100 }),
  });
  const agentsQuery = useQuery({
    queryKey: ['admin', 'agents', 'options'],
    queryFn: () => listAgents({ page: 1, pageSize: 100 }),
    enabled: isPlatformAdmin,
  });
  const query = useQuery({
    queryKey: ['agent', 'training-tasks', page, pageSize, statusFilter],
    queryFn: () => listAgentTrainingTasks({ page, pageSize, status: statusFilter }),
  });

  const cityOptions = useMemo(
    () =>
      (citiesQuery.data ?? []).map((city) => ({
        value: city.id,
        label: `${city.name}（${city.code}）`,
      })),
    [citiesQuery.data],
  );
  const merchantOptions = useMemo(
    () =>
      (merchantsQuery.data?.items ?? []).map((merchant) => ({
        value: merchant.id,
        label: merchant.name,
      })),
    [merchantsQuery.data],
  );
  const agentOptions = useMemo(
    () =>
      (agentsQuery.data?.items ?? []).map((agent) => ({
        value: agent.id,
        label: agent.name,
      })),
    [agentsQuery.data],
  );

  const merchantName = (merchantId?: string) => {
    if (!merchantId) return '-';
    const merchant = (merchantsQuery.data?.items ?? []).find((item) => item.id === merchantId);
    return merchant ? merchant.name : merchantId;
  };
  const cityName = (cityId?: string) => {
    if (!cityId) return '-';
    const city = (citiesQuery.data ?? []).find((item) => item.id === cityId);
    return city ? city.name : cityId;
  };

  useEffect(() => {
    if (!modal) return;
    setModalError(undefined);
    if (modal.type === 'create') {
      createForm.resetFields();
      createForm.setFieldsValue({ owner_type: 'merchant' });
    } else {
      updateForm.resetFields();
    }
  }, [modal, createForm, updateForm]);

  const closeModal = () => {
    if (submitting) return;
    setModal(null);
    setModalError(undefined);
  };

  const handleSubmit = async () => {
    if (!modal) return;
    if (modal.type === 'create') {
      let values: CreateFormValues;
      try {
        values = await createForm.validateFields();
      } catch {
        return;
      }
      setSubmitting(true);
      setModalError(undefined);
      try {
        const payload: CreateTrainingTaskInput = {
          title: values.title.trim(),
          owner_type: values.owner_type,
          owner_id: values.owner_id.trim(),
        };
        if (values.description?.trim()) payload.description = values.description.trim();
        if (values.owner_type === 'agent' && values.city_id) payload.city_id = values.city_id;
        if (values.assignee_user_id?.trim()) payload.assignee_user_id = values.assignee_user_id.trim();
        const dueAt = formatDateTimeLocalInputToIso(values.due_at);
        if (dueAt) payload.due_at = dueAt;
        await createAgentTrainingTask(payload);
        message.success('培训任务已下发');
        setSubmitting(false);
        setModal(null);
        setModalError(undefined);
        await queryClient.invalidateQueries({ queryKey: ['agent', 'training-tasks'] });
      } catch (error) {
        setSubmitting(false);
        setModalError(error);
      }
      return;
    }
    let values: UpdateFormValues;
    try {
      values = await updateForm.validateFields();
    } catch {
      return;
    }
    setSubmitting(true);
    setModalError(undefined);
    try {
      const payload: PatchTrainingTaskInput = {};
      if (values.status) payload.status = values.status;
      if (values.feedback_note?.trim()) payload.feedback = { note: values.feedback_note.trim() };
      if (values.assignee_user_id?.trim()) payload.assignee_user_id = values.assignee_user_id.trim();
      const dueAt = formatDateTimeLocalInputToIso(values.due_at);
      if (dueAt) payload.due_at = dueAt;
      await patchAgentTrainingTask(modal.task.id, payload);
      message.success('培训任务已更新');
      setSubmitting(false);
      setModal(null);
      setModalError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['agent', 'training-tasks'] });
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const columns: TableProps<AdminTrainingTask>['columns'] = [
    { title: '任务标题', dataIndex: 'title', key: 'title' },
    {
      title: '归属',
      key: 'owner',
      render: (_, task) => (
        <Space size={4} wrap>
          <Tag>{task.owner_type === 'agent' ? '代理' : '商户'}</Tag>
          <Typography.Text>
            {task.owner_type === 'merchant' ? merchantName(task.owner_id) : task.owner_id}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '城市',
      dataIndex: 'city_id',
      key: 'city_id',
      render: (value?: string) => cityName(value),
    },
    {
      title: '执行人',
      key: 'assignee',
      render: (_, task) => task.assignee_user_id ?? task.assignee_id ?? '-',
    },
    { title: '截止时间', dataIndex: 'due_at', key: 'due_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (value: string) => (
        <Tag color={TRAINING_STATUS_COLORS[value] ?? 'default'}>
          {TRAINING_STATUS_LABELS[value] ?? value}
        </Tag>
      ),
    },
    {
      title: '完成反馈',
      key: 'feedback',
      render: (_, task) => summarizeFeedback(task),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, task) => (
        <Button size="small" onClick={() => setModal({ type: 'update', task })}>
          更新/反馈
        </Button>
      ),
    },
  ];

  const currentTask = modal?.type === 'update' ? modal.task : null;
  const nextStatuses = currentTask ? (TRAINING_STATUS_NEXT[currentTask.status] ?? []) : [];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="培训任务"
        extra={
          <Button
            type="primary"
            onClick={() => {
              setModalError(undefined);
              setModal({ type: 'create' });
            }}
          >
            下发培训任务
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            培训任务支持下发给商户或代理，按 pending / in_progress / completed / overdue / cancelled
            跟踪；填写完成反馈后自动完成并记录反馈结果。
          </Typography.Paragraph>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          {citiesQuery.isError ? <ApiErrorAlert error={citiesQuery.error} /> : null}
          {merchantsQuery.isError ? <ApiErrorAlert error={merchantsQuery.error} /> : null}
          <Space>
            <Select
              allowClear
              placeholder="状态筛选"
              style={{ width: 180 }}
              value={statusFilter}
              onChange={(value) => {
                setStatusFilter(value);
                setPage(1);
              }}
              options={Object.entries(TRAINING_STATUS_LABELS).map(([value, label]) => ({ value, label }))}
            />
          </Space>
          <Table<AdminTrainingTask>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            locale={{ emptyText: <Empty description="暂无培训任务" /> }}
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
        open={modal !== null}
        title={
          modal?.type === 'update' ? `更新培训任务 · ${modal.task.title}` : '下发培训任务'
        }
        okText={modal?.type === 'update' ? '保存' : '下发'}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void handleSubmit()}
        onCancel={closeModal}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}
          {modal?.type === 'create' ? (
            <Form<CreateFormValues> form={createForm} layout="vertical" name="trainingCreateForm">
              <Form.Item
                label="任务标题"
                name="title"
                rules={[
                  { required: true, message: '请输入任务标题' },
                  { max: 128, message: '最多 128 个字符' },
                ]}
              >
                <Input placeholder="如 菜单发布 SOP 培训" />
              </Form.Item>
              <Form.Item label="任务说明" name="description" rules={[{ max: 1024, message: '最多 1024 个字符' }]}>
                <Input.TextArea rows={3} placeholder="培训要求与验收标准" />
              </Form.Item>
              <Form.Item label="归属类型" name="owner_type" rules={[{ required: true, message: '请选择归属类型' }]}>
                <Select
                  options={[
                    { value: 'merchant', label: '商户' },
                    ...(isPlatformAdmin ? [{ value: 'agent', label: '代理' }] : []),
                  ]}
                />
              </Form.Item>
              {ownerType === 'merchant' ? (
                <Form.Item
                  label="归属商户"
                  name="owner_id"
                  rules={[{ required: true, message: '请选择商户' }]}
                >
                  <Select
                    showSearch
                    optionFilterProp="label"
                    options={merchantOptions}
                    loading={merchantsQuery.isLoading}
                    placeholder="选择商户"
                  />
                </Form.Item>
              ) : (
                <>
                  <Form.Item
                    label="归属代理"
                    name="owner_id"
                    rules={[{ required: true, message: '请选择代理' }]}
                  >
                    <Select
                      options={agentOptions}
                      loading={agentsQuery.isLoading}
                      placeholder="选择代理"
                    />
                  </Form.Item>
                  <Form.Item label="所属城市（可选）" name="city_id">
                    <Select allowClear options={cityOptions} loading={citiesQuery.isLoading} />
                  </Form.Item>
                </>
              )}
              <Form.Item label="执行人用户 ID（可选）" name="assignee_user_id">
                <Input placeholder="指定执行人用户 ID" />
              </Form.Item>
              <Form.Item label="截止时间（可选）" name="due_at">
                <Input type="datetime-local" />
              </Form.Item>
            </Form>
          ) : null}
          {modal?.type === 'update' && currentTask ? (
            <Form<UpdateFormValues> form={updateForm} layout="vertical" name="trainingUpdateForm">
              <Form.Item label="当前状态">
                <Tag color={TRAINING_STATUS_COLORS[currentTask.status] ?? 'default'}>
                  {TRAINING_STATUS_LABELS[currentTask.status] ?? currentTask.status}
                </Tag>
              </Form.Item>
              <Form.Item label="更新状态（可选）" name="status">
                <Select
                  allowClear
                  placeholder="保持不变"
                  disabled={nextStatuses.length === 0}
                  options={nextStatuses.map((status) => ({
                    value: status,
                    label: TRAINING_STATUS_LABELS[status] ?? status,
                  }))}
                />
              </Form.Item>
              <Form.Item label="完成反馈" name="feedback_note">
                <Input.TextArea rows={3} placeholder="反馈内容将以 JSON 对象保存；填写后未显式选择状态时会自动完成" />
              </Form.Item>
              <Form.Item label="执行人用户 ID（可选）" name="assignee_user_id">
                <Input placeholder="重新指定执行人" />
              </Form.Item>
              <Form.Item label="截止时间（可选）" name="due_at">
                <Input type="datetime-local" />
              </Form.Item>
            </Form>
          ) : null}
        </Space>
      </Modal>
    </Space>
  );
}
