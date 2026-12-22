// 商户管理：列表筛选 / 新建 / 编辑 / 绑定代理 / 跨城转移（平台管理员）。

import { useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Form,
  Input,
  InputNumber,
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
  bindMerchantAgent,
  createMerchant,
  listAgents,
  listCities,
  listMerchants,
  transferMerchantCity,
  updateMerchant,
  type AdminMerchant,
  type CreateMerchantInput,
  type UpdateMerchantInput,
} from '@/lib/api';
import {
  AGENT_STATUS_COLORS,
  AGENT_STATUS_LABELS,
  MERCHANT_STATUS_COLORS,
  MERCHANT_STATUS_LABELS,
  formatDateTime,
} from '@/lib/format';

interface MerchantFormValues {
  name: string;
  city_id?: string;
  owner_user_id?: string;
  category?: string;
  description?: string;
  address?: string;
  phone?: string;
  lat?: number | null;
  lng?: number | null;
  status: 'onboarding' | 'active' | 'suspended' | 'closed';
}

interface FilterValues {
  city_id?: string;
  status?: string;
}

interface BindAgentValues {
  agent_id: string;
  reason: string;
}

interface TransferCityValues {
  city_id: string;
  reason: string;
}

type ModalState =
  | { type: 'create' }
  | { type: 'edit'; merchant: AdminMerchant }
  | { type: 'bind'; merchant: AdminMerchant }
  | { type: 'transfer'; merchant: AdminMerchant };

export default function MerchantsPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [filterForm] = Form.useForm<FilterValues>();
  const [form] = Form.useForm<MerchantFormValues>();
  const [bindForm] = Form.useForm<BindAgentValues>();
  const [transferForm] = Form.useForm<TransferCityValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [filters, setFilters] = useState<FilterValues>({});
  const [modal, setModal] = useState<ModalState | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const citiesQuery = useQuery({
    queryKey: ['admin', 'cities', 'options'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
  });
  const agentsQuery = useQuery({
    queryKey: ['admin', 'agents', 'options'],
    queryFn: () => listAgents({ page: 1, pageSize: 100 }),
  });
  const query = useQuery({
    queryKey: ['admin', 'merchants', page, pageSize, filters],
    queryFn: () => listMerchants({ page, pageSize, cityId: filters.city_id, status: filters.status }),
  });

  const cityOptions = (citiesQuery.data?.items ?? []).map((city) => ({
    value: city.id,
    label: `${city.name}（${city.code}）`,
  }));
  const cityName = (cityId?: string) => {
    const city = (citiesQuery.data?.items ?? []).find((item) => item.id === cityId);
    return city ? city.name : cityId ?? '-';
  };
  const agentOptions = (agentsQuery.data?.items ?? []).map((agent) => ({
    value: agent.id,
    label: `${agent.name}（${AGENT_STATUS_LABELS[agent.status] ?? agent.status}）`,
  }));

  const resetModal = () => {
    setModal(null);
    setModalError(undefined);
  };

  useEffect(() => {
    if (!modal) return;
    if (modal.type === 'create') {
      form.resetFields();
      form.setFieldsValue({ status: 'onboarding', city_id: filters.city_id });
    } else if (modal.type === 'edit') {
      form.resetFields();
      form.setFieldsValue({
        name: modal.merchant.name,
        owner_user_id: modal.merchant.owner_user_id ?? undefined,
        category: modal.merchant.category ?? undefined,
        description: modal.merchant.description ?? undefined,
        address: modal.merchant.address ?? undefined,
        phone: modal.merchant.phone ?? undefined,
        lat: modal.merchant.lat ?? null,
        lng: modal.merchant.lng ?? null,
        status: modal.merchant.status as MerchantFormValues['status'],
      });
    } else if (modal.type === 'bind') {
      bindForm.resetFields();
    } else {
      transferForm.resetFields();
      transferForm.setFieldsValue({ city_id: modal.merchant.city_id });
    }
  }, [modal, form, bindForm, transferForm, filters.city_id]);

  const openCreate = () => {
    setModalError(undefined);
    setModal({ type: 'create' });
  };

  const openEdit = (merchant: AdminMerchant) => {
    setModalError(undefined);
    setModal({ type: 'edit', merchant });
  };

  const openBind = (merchant: AdminMerchant) => {
    setModalError(undefined);
    setModal({ type: 'bind', merchant });
  };

  const openTransfer = (merchant: AdminMerchant) => {
    setModalError(undefined);
    setModal({ type: 'transfer', merchant });
  };

  const submitModal = async () => {
    if (!modal) return;
    if (modal.type === 'create' || modal.type === 'edit') {
      await form.validateFields();
      const values = form.getFieldsValue(true);
      setSubmitting(true);
      setModalError(undefined);
      try {
        if (modal.type === 'create') {
          const payload: CreateMerchantInput = {
            name: values.name.trim(),
            city_id: (values.city_id ?? '').trim(),
            status: values.status,
          };
          if (values.owner_user_id?.trim()) payload.owner_user_id = values.owner_user_id.trim();
          if (values.category?.trim()) payload.category = values.category.trim();
          if (values.description?.trim()) payload.description = values.description.trim();
          if (values.address?.trim()) payload.address = values.address.trim();
          if (values.phone?.trim()) payload.phone = values.phone.trim();
          if (typeof values.lat === 'number') payload.lat = values.lat;
          if (typeof values.lng === 'number') payload.lng = values.lng;
          await createMerchant(payload);
          message.success('商户已创建');
        } else {
          const payload: UpdateMerchantInput = {
            name: values.name.trim(),
            status: values.status,
            owner_user_id: values.owner_user_id?.trim() ?? '',
            category: values.category?.trim() ?? '',
            description: values.description?.trim() ?? '',
            address: values.address?.trim() ?? '',
            phone: values.phone?.trim() ?? '',
          };
          if (typeof values.lat === 'number') payload.lat = values.lat;
          if (typeof values.lng === 'number') payload.lng = values.lng;
          await updateMerchant(modal.merchant.id, payload);
          message.success('商户已更新');
        }
        resetModal();
        await queryClient.invalidateQueries({ queryKey: ['admin', 'merchants'] });
      } catch (error) {
        setModalError(error);
      } finally {
        setSubmitting(false);
      }
      return;
    }
    if (modal.type === 'bind') {
      const values = await bindForm.validateFields();
      setSubmitting(true);
      setModalError(undefined);
      try {
        await bindMerchantAgent(modal.merchant.id, values.agent_id, values.reason.trim());
        message.success('商户代理绑定已更新');
        resetModal();
        await queryClient.invalidateQueries({ queryKey: ['admin', 'merchants'] });
      } catch (error) {
        setModalError(error);
      } finally {
        setSubmitting(false);
      }
      return;
    }
    const values = await transferForm.validateFields();
    setSubmitting(true);
    setModalError(undefined);
    try {
      await transferMerchantCity(modal.merchant.id, values.city_id, values.reason.trim());
      message.success('商户所属城市已转移');
      resetModal();
      await queryClient.invalidateQueries({ queryKey: ['admin', 'merchants'] });
    } catch (error) {
      setModalError(error);
    } finally {
      setSubmitting(false);
    }
  };

  const columns: TableProps<AdminMerchant>['columns'] = [
    { title: '商户名称', dataIndex: 'name', key: 'name' },
    { title: '商户 ID', dataIndex: 'id', key: 'id', render: (value: string) => <Typography.Text code>{value}</Typography.Text> },
    { title: '城市', dataIndex: 'city_id', key: 'city_id', render: (value: string) => cityName(value) },
    { title: '品类', dataIndex: 'category', key: 'category', render: (value?: string) => value || '-' },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (status: string) => (
        <Tag color={MERCHANT_STATUS_COLORS[status] ?? 'default'}>{MERCHANT_STATUS_LABELS[status] ?? status}</Tag>
      ),
    },
    { title: '老板用户 ID', dataIndex: 'owner_user_id', key: 'owner_user_id', render: (value?: string) => value ?? '-' },
    { title: '绑定代理', dataIndex: 'agent_id', key: 'agent_id', render: (value?: string) => value ?? '未绑定' },
    { title: '创建时间', dataIndex: 'created_at', key: 'created_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '操作',
      key: 'actions',
      width: 320,
      render: (_, merchant) => (
        <Space size="small" wrap>
          <Button size="small" onClick={() => openEdit(merchant)}>
            编辑
          </Button>
          <Button size="small" onClick={() => openBind(merchant)}>
            绑定代理
          </Button>
          <Button size="small" onClick={() => openTransfer(merchant)}>
            转移城市
          </Button>
        </Space>
      ),
    },
  ];

  const modalTitle =
    modal?.type === 'create'
      ? '新建商户'
      : modal?.type === 'edit'
        ? `编辑商户 · ${modal.merchant.name}`
        : modal?.type === 'bind'
          ? `绑定代理 · ${modal.merchant.name}`
          : modal?.type === 'transfer'
            ? `转移城市 · ${modal.merchant.name}`
            : '';
  const okText =
    modal?.type === 'create'
      ? '创建'
      : modal?.type === 'edit'
        ? '保存'
        : modal?.type === 'bind'
          ? '确认绑定'
          : '确认转移';

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="商户管理"
        extra={
          <Button type="primary" onClick={openCreate}>
            新建商户
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Form<FilterValues>
            name="merchantFilter"
            form={filterForm}
            layout="inline"
            onFinish={(values) => {
              setPage(1);
              setFilters(values);
            }}
          >
            <Form.Item name="city_id" label="城市">
              <Select allowClear placeholder="全部城市" style={{ width: 220 }} options={cityOptions} loading={citiesQuery.isLoading} />
            </Form.Item>
            <Form.Item name="status" label="状态">
              <Select
                allowClear
                placeholder="全部状态"
                style={{ width: 160 }}
                options={Object.entries(MERCHANT_STATUS_LABELS).map(([value, label]) => ({ value, label }))}
              />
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

          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminMerchant>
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
        open={modal !== null}
        title={modalTitle}
        okText={okText}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void submitModal().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) resetModal();
        }}
        width={modal?.type === 'create' || modal?.type === 'edit' || modal?.type === 'transfer' ? 640 : 520}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}

          {modal?.type === 'create' || modal?.type === 'edit' ? (
            <Form<MerchantFormValues> form={form} name="merchantForm" layout="vertical">
              <Form.Item
                label="商户名称"
                name="name"
                rules={[{ required: true, message: '请输入商户名称' }, { max: 128, message: '最多 128 个字符' }]}
              >
                <Input placeholder="商户名称" />
              </Form.Item>
              {modal.type === 'create' ? (
                <Form.Item label="所属城市" name="city_id" rules={[{ required: true, message: '请选择城市' }]}>
                  <Select placeholder="请选择城市" options={cityOptions} loading={citiesQuery.isLoading} />
                </Form.Item>
              ) : (
                <Form.Item label="所属城市" extra="城市变更请使用“转移城市”操作">
                  <Input value={cityName(modal.merchant.city_id)} disabled />
                </Form.Item>
              )}
              <Form.Item label="老板用户 ID" name="owner_user_id" extra="可选；填写的用户 ID 需已存在">
                <Input placeholder="ULID 用户 ID" />
              </Form.Item>
              <Form.Item label="品类" name="category" rules={[{ max: 64, message: '最多 64 个字符' }]}>
                <Input placeholder="如 烧烤" />
              </Form.Item>
              <Form.Item label="简介" name="description" rules={[{ max: 512, message: '最多 512 个字符' }]}>
                <Input.TextArea rows={2} />
              </Form.Item>
              <Form.Item label="地址" name="address" rules={[{ max: 255, message: '最多 255 个字符' }]}>
                <Input />
              </Form.Item>
              <Form.Item label="联系电话" name="phone" rules={[{ max: 32, message: '最多 32 个字符' }]}>
                <Input />
              </Form.Item>
              <Space size="middle" style={{ width: '100%' }}>
                <Form.Item label="纬度 lat" name="lat" rules={[{ type: 'number', min: -90, max: 90, message: '范围 -90 ~ 90' }]}>
                  <InputNumber style={{ width: 200 }} />
                </Form.Item>
                <Form.Item label="经度 lng" name="lng" rules={[{ type: 'number', min: -180, max: 180, message: '范围 -180 ~ 180' }]}>
                  <InputNumber style={{ width: 200 }} />
                </Form.Item>
              </Space>
              <Form.Item label="状态" name="status" rules={[{ required: true, message: '请选择状态' }]}>
                <Select options={Object.entries(MERCHANT_STATUS_LABELS).map(([value, label]) => ({ value, label }))} />
              </Form.Item>
            </Form>
          ) : null}

          {modal?.type === 'bind' ? (
            <Form<BindAgentValues> form={bindForm} name="bindAgentForm" layout="vertical">
              <Typography.Text type="secondary">
                当前商户：{modal.merchant.name}（城市：{cityName(modal.merchant.city_id)}）
              </Typography.Text>
              <Form.Item label="代理" name="agent_id" rules={[{ required: true, message: '请选择代理' }]}>
                <Select placeholder="请选择代理" options={agentOptions} loading={agentsQuery.isLoading} />
              </Form.Item>
              <Form.Item label="原因" name="reason" rules={[{ required: true, message: '请输入绑定原因' }, { max: 255, message: '最多 255 个字符' }]}>
                <Input.TextArea rows={2} placeholder="绑定原因（写入审计）" />
              </Form.Item>
              <Tag color={AGENT_STATUS_COLORS.active}>代理需对商户所在城市具备有效授权</Tag>
            </Form>
          ) : null}

          {modal?.type === 'transfer' ? (
            <Form<TransferCityValues> form={transferForm} name="transferCityForm" layout="vertical">
              <Typography.Text type="secondary">
                当前商户：{modal.merchant.name}（当前城市：{cityName(modal.merchant.city_id)}）
              </Typography.Text>
              <Form.Item label="目标城市" name="city_id" rules={[{ required: true, message: '请选择目标城市' }]}>
                <Select placeholder="请选择目标城市" options={cityOptions} loading={citiesQuery.isLoading} />
              </Form.Item>
              <Form.Item label="原因" name="reason" rules={[{ required: true, message: '请输入转移原因' }, { max: 255, message: '最多 255 个字符' }]}>
                <Input.TextArea rows={2} placeholder="跨城市转移原因（写入审计）" />
              </Form.Item>
            </Form>
          ) : null}
        </Space>
      </Modal>
    </Space>
  );
}
