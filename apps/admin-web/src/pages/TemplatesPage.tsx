// 运营模板管理（T16）：平台管理员创建/筛选/查看模板并执行审核发布、归档。

import { useEffect, useMemo, useState } from 'react';
import {
  App,
  Button,
  Card,
  Descriptions,
  Drawer,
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
  archiveOperatingTemplate,
  createOperatingTemplate,
  listCities,
  listMerchants,
  listOperatingTemplates,
  publishOperatingTemplate,
  type AdminOperatingTemplate,
  type CreateOperatingTemplateInput,
} from '@/lib/api';
import {
  formatDateTime,
  TEMPLATE_CATEGORY_LABELS,
  TEMPLATE_SCOPE_LABELS,
  TEMPLATE_STATUS_COLORS,
  TEMPLATE_STATUS_LABELS,
} from '@/lib/format';

interface TemplateFormValues {
  title: string;
  category: string;
  content: string;
  scope_type: 'platform' | 'city' | 'merchant';
  scope_id?: string;
  status: 'draft' | 'pending_review';
}

const CATEGORY_OPTIONS = Object.entries(TEMPLATE_CATEGORY_LABELS).map(([value, label]) => ({
  value,
  label,
}));

export default function TemplatesPage() {
  const { message, modal: confirmModal } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<TemplateFormValues>();
  const scopeType = Form.useWatch('scope_type', form);
  const [statusFilter, setStatusFilter] = useState<string | undefined>(undefined);
  const [scopeFilter, setScopeFilter] = useState<string | undefined>(undefined);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [createOpen, setCreateOpen] = useState(false);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);
  const [detail, setDetail] = useState<AdminOperatingTemplate | null>(null);

  const citiesQuery = useQuery({
    queryKey: ['admin', 'cities', 'options'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
    enabled: createOpen,
  });
  const merchantsQuery = useQuery({
    queryKey: ['admin', 'merchants', 'options'],
    queryFn: () => listMerchants({ page: 1, pageSize: 100 }),
    enabled: createOpen && scopeType === 'merchant',
  });
  const query = useQuery({
    queryKey: ['admin', 'operating-templates', page, pageSize, statusFilter, scopeFilter],
    queryFn: () =>
      listOperatingTemplates({
        page,
        pageSize,
        status: statusFilter,
        scopeType: scopeFilter,
      }),
  });

  const cityOptions = useMemo(
    () =>
      (citiesQuery.data?.items ?? []).map((city) => ({
        value: city.id,
        label: `${city.name}（${city.code}）`,
      })),
    [citiesQuery.data],
  );
  const merchantOptions = useMemo(
    () =>
      (merchantsQuery.data?.items ?? []).map((merchant) => ({
        value: merchant.id,
        label: `${merchant.name}（${merchant.id}）`,
      })),
    [merchantsQuery.data],
  );

  useEffect(() => {
    if (!createOpen) return;
    form.resetFields();
    form.setFieldsValue({
      category: 'menu_publish',
      scope_type: 'platform',
      status: 'draft',
    });
    setModalError(undefined);
  }, [createOpen, form]);

  const closeCreate = () => {
    if (submitting) return;
    setCreateOpen(false);
    setModalError(undefined);
  };

  const handleCreate = async (values: TemplateFormValues) => {
    setSubmitting(true);
    setModalError(undefined);
    try {
      const payload: CreateOperatingTemplateInput = {
        title: values.title.trim(),
        category: values.category,
        content: values.content.trim(),
        scope_type: values.scope_type,
        status: values.status,
      };
      if (values.scope_type !== 'platform') {
        payload.scope_id = values.scope_id?.trim();
      }
      await createOperatingTemplate(payload);
      message.success('运营模板已创建');
      setSubmitting(false);
      setCreateOpen(false);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'operating-templates'] });
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const handlePublish = (template: AdminOperatingTemplate) => {
    confirmModal.confirm({
      title: '确认发布运营模板',
      content: `发布「${template.title}」后将对授权范围内的代理/运营可见，并记录审核人与发布时间。`,
      okText: '确认发布',
      cancelText: '取消',
      onOk: async () => {
        try {
          await publishOperatingTemplate(template.id);
          message.success('运营模板已发布');
          await queryClient.invalidateQueries({ queryKey: ['admin', 'operating-templates'] });
        } catch (error) {
          message.error('发布失败，请查看列表错误提示后重试');
          throw error;
        }
      },
    });
  };

  const handleArchive = (template: AdminOperatingTemplate) => {
    confirmModal.confirm({
      title: '确认归档运营模板',
      content: `归档「${template.title}」后不再作为可用模板展示，历史版本保留，操作会写入审计日志。`,
      okText: '确认归档',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: async () => {
        try {
          await archiveOperatingTemplate(template.id);
          message.success('运营模板已归档');
          await queryClient.invalidateQueries({ queryKey: ['admin', 'operating-templates'] });
        } catch (error) {
          message.error('归档失败，请查看列表错误提示后重试');
          throw error;
        }
      },
    });
  };

  const columns: TableProps<AdminOperatingTemplate>['columns'] = [
    { title: '模板标题', dataIndex: 'title', key: 'title' },
    {
      title: '分类',
      dataIndex: 'category',
      key: 'category',
      render: (value: string) => TEMPLATE_CATEGORY_LABELS[value] ?? value,
    },
    {
      title: '作用域',
      dataIndex: 'scope_type',
      key: 'scope_type',
      render: (value: string, record) => (
        <Space size={4}>
          <Tag>{TEMPLATE_SCOPE_LABELS[value] ?? value}</Tag>
          {record.scope_id ? <Typography.Text code>{record.scope_id}</Typography.Text> : null}
        </Space>
      ),
    },
    {
      title: '版本',
      dataIndex: 'version',
      key: 'version',
      render: (value: number | undefined) => `v${value ?? 1}`,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (value: string) => (
        <Tag color={TEMPLATE_STATUS_COLORS[value] ?? 'default'}>
          {TEMPLATE_STATUS_LABELS[value] ?? value}
        </Tag>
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
      render: (_, template) => (
        <Space size="small" wrap>
          <Button size="small" onClick={() => setDetail(template)}>
            查看
          </Button>
          {template.status === 'draft' || template.status === 'pending_review' ? (
            <Button size="small" type="primary" onClick={() => handlePublish(template)}>
              发布
            </Button>
          ) : null}
          {template.status !== 'archived' ? (
            <Button size="small" danger onClick={() => handleArchive(template)}>
              归档
            </Button>
          ) : null}
        </Space>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="运营模板管理"
        extra={
          <Button type="primary" onClick={() => setCreateOpen(true)}>
            新建模板
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            运营模板按平台/城市/商户作用域管理；草稿或待审核模板经平台审核发布后生效，发布与归档操作写入审计日志。
          </Typography.Paragraph>
          <Space size="middle" wrap>
            <Select
              allowClear
              placeholder="状态筛选"
              style={{ width: 160 }}
              value={statusFilter}
              onChange={(value) => {
                setStatusFilter(value);
                setPage(1);
              }}
              options={Object.entries(TEMPLATE_STATUS_LABELS).map(([value, label]) => ({ value, label }))}
            />
            <Select
              allowClear
              placeholder="作用域筛选"
              style={{ width: 160 }}
              value={scopeFilter}
              onChange={(value) => {
                setScopeFilter(value);
                setPage(1);
              }}
              options={Object.entries(TEMPLATE_SCOPE_LABELS).map(([value, label]) => ({ value, label }))}
            />
          </Space>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminOperatingTemplate>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            locale={{ emptyText: <Empty description="暂无运营模板" /> }}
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
        title="新建运营模板"
        okText="创建"
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => form.submit()}
        onCancel={closeCreate}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}
          <Form<TemplateFormValues>
            form={form}
            layout="vertical"
            name="operatingTemplateForm"
            onFinish={(values) => void handleCreate(values)}
          >
            <Form.Item
              label="模板标题"
              name="title"
              rules={[
                { required: true, message: '请输入模板标题' },
                { max: 128, message: '最多 128 个字符' },
              ]}
            >
              <Input placeholder="如 晚市菜单发布 SOP" />
            </Form.Item>
            <Form.Item label="分类" name="category" rules={[{ required: true, message: '请选择分类' }]}>
              <Select options={CATEGORY_OPTIONS} />
            </Form.Item>
            <Form.Item label="作用域" name="scope_type" rules={[{ required: true, message: '请选择作用域' }]}>
              <Select
                options={Object.entries(TEMPLATE_SCOPE_LABELS).map(([value, label]) => ({ value, label }))}
              />
            </Form.Item>
            {scopeType === 'city' ? (
              <Form.Item
                label="城市"
                name="scope_id"
                rules={[{ required: true, message: '请选择城市' }]}
              >
                <Select
                  options={cityOptions}
                  loading={citiesQuery.isLoading}
                  placeholder="选择城市"
                />
              </Form.Item>
            ) : null}
            {scopeType === 'merchant' ? (
              <Form.Item
                label="商户"
                name="scope_id"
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
            ) : null}
            <Form.Item label="创建后状态" name="status" rules={[{ required: true, message: '请选择状态' }]}>
              <Select
                options={[
                  { value: 'draft', label: '草稿' },
                  { value: 'pending_review', label: '待审核' },
                ]}
              />
            </Form.Item>
            <Form.Item
              label="模板内容（Markdown）"
              name="content"
              rules={[{ required: true, message: '请输入模板内容' }]}
            >
              <Input.TextArea rows={6} placeholder="填写运营动作说明、检查项或说明文案" />
            </Form.Item>
          </Form>
        </Space>
      </Modal>

      <Drawer
        open={detail !== null}
        title={detail ? `模板详情 · ${detail.title}` : '模板详情'}
        width={560}
        onClose={() => setDetail(null)}
      >
        {detail ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Descriptions
              column={1}
              size="small"
              items={[
                { key: 'id', label: '模板 ID', children: <Typography.Text code>{detail.id}</Typography.Text> },
                {
                  key: 'category',
                  label: '分类',
                  children: TEMPLATE_CATEGORY_LABELS[detail.category] ?? detail.category,
                },
                {
                  key: 'scope',
                  label: '作用域',
                  children: `${TEMPLATE_SCOPE_LABELS[detail.scope_type] ?? detail.scope_type}${detail.scope_id ? ` · ${detail.scope_id}` : ''}`,
                },
                { key: 'version', label: '版本', children: `v${detail.version ?? 1}` },
                {
                  key: 'status',
                  label: '状态',
                  children: (
                    <Tag color={TEMPLATE_STATUS_COLORS[detail.status] ?? 'default'}>
                      {TEMPLATE_STATUS_LABELS[detail.status] ?? detail.status}
                    </Tag>
                  ),
                },
                { key: 'published_at', label: '发布时间', children: formatDateTime(detail.published_at) },
                { key: 'created_at', label: '创建时间', children: formatDateTime(detail.created_at) },
              ]}
            />
            <Card size="small" title="模板内容" data-testid="template-content">
              <Typography.Paragraph style={{ whiteSpace: 'pre-wrap', marginBottom: 0 }}>
                {detail.content || detail.body_md || '-'}
              </Typography.Paragraph>
            </Card>
          </Space>
        ) : null}
      </Drawer>
    </Space>
  );
}
