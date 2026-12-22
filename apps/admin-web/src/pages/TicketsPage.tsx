// 服务工单（T16）：工单列表、创建与状态处理（指派、处理中、已解决、关闭）。

import { useEffect, useMemo, useState } from 'react';
import {
  App,
  Button,
  Card,
  Descriptions,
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
  createAgentServiceTicket,
  listAgentMerchants,
  listAgentServiceTickets,
  patchAgentServiceTicket,
  type AdminServiceTicket,
  type CreateServiceTicketInput,
  type PatchServiceTicketInput,
} from '@/lib/api';
import {
  formatDateTime,
  TICKET_PRIORITY_COLORS,
  TICKET_PRIORITY_LABELS,
  TICKET_STATUS_COLORS,
  TICKET_STATUS_LABELS,
  TICKET_STATUS_NEXT,
  TICKET_TYPE_LABELS,
} from '@/lib/format';

interface TicketCreateFormValues {
  merchant_id: string;
  type: string;
  priority: string;
  title: string;
  description?: string;
  assignee_user_id?: string;
  related_booking_id?: string;
}

interface TicketEditFormValues {
  status: string;
  priority: string;
  assignee_user_id?: string;
  resolution?: string;
}

const PRIORITY_OPTIONS = Object.entries(TICKET_PRIORITY_LABELS).map(([value, label]) => ({ value, label }));
const TYPE_OPTIONS = Object.entries(TICKET_TYPE_LABELS).map(([value, label]) => ({ value, label }));

export default function TicketsPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [createForm] = Form.useForm<TicketCreateFormValues>();
  const [editForm] = Form.useForm<TicketEditFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [statusFilter, setStatusFilter] = useState<string | undefined>(undefined);
  const [createOpen, setCreateOpen] = useState(false);
  const [createError, setCreateError] = useState<unknown>(undefined);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<AdminServiceTicket | null>(null);
  const [editError, setEditError] = useState<unknown>(undefined);
  const [updating, setUpdating] = useState(false);

  const merchantsQuery = useQuery({
    queryKey: ['agent', 'merchants', 'options'],
    queryFn: () => listAgentMerchants({ page: 1, pageSize: 100 }),
  });
  const query = useQuery({
    queryKey: ['agent', 'service-tickets', page, pageSize, statusFilter],
    queryFn: () => listAgentServiceTickets({ page, pageSize, status: statusFilter }),
  });

  const merchantOptions = useMemo(
    () =>
      (merchantsQuery.data?.items ?? []).map((merchant) => ({
        value: merchant.id,
        label: `${merchant.name}（${merchant.id}）`,
      })),
    [merchantsQuery.data],
  );
  const merchantName = (merchantId?: string) => {
    if (!merchantId) return '-';
    const merchant = (merchantsQuery.data?.items ?? []).find((item) => item.id === merchantId);
    return merchant ? merchant.name : merchantId;
  };

  useEffect(() => {
    if (!createOpen) return;
    createForm.resetFields();
    createForm.setFieldsValue({ type: 'complaint', priority: 'normal' });
    setCreateError(undefined);
  }, [createOpen, createForm]);

  useEffect(() => {
    if (!editing) return;
    editForm.setFieldsValue({
      status: editing.status,
      priority: editing.priority,
      assignee_user_id: editing.assignee_user_id ?? editing.assignee_id,
      resolution: editing.resolution ?? '',
    });
    setEditError(undefined);
  }, [editing, editForm]);

  const handleCreate = async (values: TicketCreateFormValues) => {
    setCreating(true);
    setCreateError(undefined);
    try {
      const payload: CreateServiceTicketInput = {
        merchant_id: values.merchant_id,
        type: values.type,
        priority: values.priority,
        title: values.title.trim(),
      };
      if (values.description?.trim()) payload.description = values.description.trim();
      if (values.assignee_user_id?.trim()) payload.assignee_user_id = values.assignee_user_id.trim();
      if (values.related_booking_id?.trim()) payload.related_booking_id = values.related_booking_id.trim();
      await createAgentServiceTicket(payload);
      message.success('服务工单已创建');
      setCreating(false);
      setCreateOpen(false);
      setCreateError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['agent', 'service-tickets'] });
    } catch (error) {
      setCreating(false);
      setCreateError(error);
    }
  };

  const handleUpdate = async (values: TicketEditFormValues) => {
    if (!editing) return;
    setUpdating(true);
    setEditError(undefined);
    try {
      const payload: PatchServiceTicketInput = { priority: values.priority };
      if (values.status && values.status !== editing.status) payload.status = values.status;
      if (values.assignee_user_id?.trim() && values.assignee_user_id.trim() !== (editing.assignee_user_id ?? editing.assignee_id)) {
        payload.assignee_user_id = values.assignee_user_id.trim();
      }
      if ((values.resolution ?? '').trim() !== (editing.resolution ?? '')) {
        payload.resolution = (values.resolution ?? '').trim();
      }
      await patchAgentServiceTicket(editing.id, payload);
      message.success('工单已更新');
      setUpdating(false);
      setEditing(null);
      setEditError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['agent', 'service-tickets'] });
    } catch (error) {
      setUpdating(false);
      setEditError(error);
    }
  };

  const columns: TableProps<AdminServiceTicket>['columns'] = [
    {
      title: '工单号',
      dataIndex: 'ticket_no',
      key: 'ticket_no',
      render: (value: string, record) => (
        <Typography.Text code copyable={{ text: record.ticket_no }}>
          {value}
        </Typography.Text>
      ),
    },
    {
      title: '类型',
      dataIndex: 'type',
      key: 'type',
      render: (value: string) => TICKET_TYPE_LABELS[value] ?? value,
    },
    {
      title: '优先级',
      dataIndex: 'priority',
      key: 'priority',
      render: (value: string) => (
        <Tag color={TICKET_PRIORITY_COLORS[value] ?? 'default'}>{TICKET_PRIORITY_LABELS[value] ?? value}</Tag>
      ),
    },
    {
      title: '标题',
      dataIndex: 'title',
      key: 'title',
    },
    {
      title: '商户',
      dataIndex: 'merchant_id',
      key: 'merchant_id',
      render: (value?: string) => merchantName(value),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (value: string) => (
        <Tag color={TICKET_STATUS_COLORS[value] ?? 'default'}>{TICKET_STATUS_LABELS[value] ?? value}</Tag>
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
      render: (_, record) => (
        <Button size="small" onClick={() => setEditing(record)}>
          处理
        </Button>
      ),
    },
  ];

  const editStatusOptions = editing
    ? [editing.status, ...(TICKET_STATUS_NEXT[editing.status] ?? [])].map((value) => ({
        value,
        label: TICKET_STATUS_LABELS[value] ?? value,
      }))
    : [];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="服务工单"
        extra={
          <Button type="primary" onClick={() => setCreateOpen(true)}>
            新建工单
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Space wrap>
            <Select
              allowClear
              style={{ width: 200 }}
              placeholder="按状态筛选"
              value={statusFilter}
              options={Object.entries(TICKET_STATUS_LABELS).map(([value, label]) => ({ value, label }))}
              onChange={(value) => {
                setStatusFilter(value);
                setPage(1);
              }}
            />
          </Space>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          {merchantsQuery.isError ? <ApiErrorAlert error={merchantsQuery.error} /> : null}
          <Table<AdminServiceTicket>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            locale={{
              emptyText: <Empty description={statusFilter ? '当前筛选条件下暂无工单' : '暂无服务工单'} />,
            }}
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
        open={createOpen}
        title="新建服务工单"
        okText="创建"
        cancelText="取消"
        confirmLoading={creating}
        onOk={() => createForm.submit()}
        onCancel={() => {
          if (!creating) {
            setCreateOpen(false);
            setCreateError(undefined);
          }
        }}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {createError ? <ApiErrorAlert error={createError} /> : null}
          <Form<TicketCreateFormValues>
            form={createForm}
            layout="vertical"
            name="ticketCreateForm"
            onFinish={(values) => void handleCreate(values)}
          >
            <Form.Item label="商户" name="merchant_id" rules={[{ required: true, message: '请选择商户' }]}>
              <Select
                showSearch
                optionFilterProp="label"
                options={merchantOptions}
                loading={merchantsQuery.isLoading}
                placeholder="选择关联商户"
              />
            </Form.Item>
            <Form.Item label="工单类型" name="type" rules={[{ required: true, message: '请选择工单类型' }]}>
              <Select options={TYPE_OPTIONS} />
            </Form.Item>
            <Form.Item label="优先级" name="priority" rules={[{ required: true, message: '请选择优先级' }]}>
              <Select options={PRIORITY_OPTIONS} />
            </Form.Item>
            <Form.Item
              label="标题"
              name="title"
              rules={[
                { required: true, whitespace: true, message: '请输入工单标题' },
                { max: 128, message: '标题不能超过 128 个字符' },
              ]}
            >
              <Input placeholder="简要描述问题" />
            </Form.Item>
            <Form.Item label="详细描述" name="description" rules={[{ max: 2048, message: '描述不能超过 2048 个字符' }]}>
              <Input.TextArea rows={3} placeholder="问题详情与诉求" />
            </Form.Item>
            <Form.Item label="处理人用户 ID（可选）" name="assignee_user_id">
              <Input placeholder="指定后工单自动变为已指派" />
            </Form.Item>
            <Form.Item label="关联预订 ID（可选）" name="related_booking_id">
              <Input placeholder="异常订单工单可关联预订" />
            </Form.Item>
          </Form>
        </Space>
      </Modal>

      <Modal
        open={editing !== null}
        title={editing ? `处理工单 · ${editing.ticket_no}` : '处理工单'}
        okText="保存"
        cancelText="取消"
        confirmLoading={updating}
        onOk={() => editForm.submit()}
        onCancel={() => {
          if (!updating) {
            setEditing(null);
            setEditError(undefined);
          }
        }}
        destroyOnHidden
      >
        {editing ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {editError ? <ApiErrorAlert error={editError} /> : null}
            <Descriptions
              size="small"
              column={1}
              items={[
                { key: 'title', label: '标题', children: editing.title },
                { key: 'desc', label: '描述', children: editing.description || '-' },
                { key: 'merchant', label: '商户', children: merchantName(editing.merchant_id) },
              ]}
            />
            <Form<TicketEditFormValues>
              form={editForm}
              layout="vertical"
              name="ticketEditForm"
              onFinish={(values) => void handleUpdate(values)}
            >
              <Form.Item label="状态" name="status" rules={[{ required: true, message: '请选择状态' }]}>
                <Select options={editStatusOptions} />
              </Form.Item>
              <Form.Item label="优先级" name="priority" rules={[{ required: true, message: '请选择优先级' }]}>
                <Select options={PRIORITY_OPTIONS} />
              </Form.Item>
              <Form.Item label="处理人用户 ID" name="assignee_user_id">
                <Input placeholder="留空表示不修改处理人" />
              </Form.Item>
              <Form.Item label="处理结果" name="resolution" rules={[{ max: 1024, message: '处理结果不能超过 1024 个字符' }]}>
                <Input.TextArea rows={3} placeholder="处理过程与结果说明" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
