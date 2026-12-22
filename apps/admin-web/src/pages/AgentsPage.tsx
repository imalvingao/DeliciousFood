// 代理管理：列表 / 新建 / 编辑 / 代理城市授权与收回（平台管理员）。

import { useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Descriptions,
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
  createAgent,
  grantAgentCity,
  listAgents,
  listCities,
  revokeAgentCity,
  updateAgent,
  type AdminAgent,
} from '@/lib/api';
import { AGENT_STATUS_COLORS, AGENT_STATUS_LABELS, formatDateTime, formatDateTimeLocalInputToIso } from '@/lib/format';
import { describeApiError } from '@/lib/errors';

interface AgentFormValues {
  name: string;
  user_id?: string;
  contact_name?: string;
  contact_phone?: string;
  status: 'active' | 'suspended' | 'terminated';
}

interface GrantCityValues {
  city_id: string;
  valid_from?: string;
  valid_to?: string;
}

type ModalState =
  | { type: 'create' }
  | { type: 'edit'; agent: AdminAgent }
  | { type: 'grant'; agent: AdminAgent };

export default function AgentsPage() {
  const { message, modal: confirmModal } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<AgentFormValues>();
  const [grantForm] = Form.useForm<GrantCityValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [modal, setModal] = useState<ModalState | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);
  const [revokeError, setRevokeError] = useState<unknown>(undefined);

  const citiesQuery = useQuery({
    queryKey: ['admin', 'cities', 'options'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
  });
  const query = useQuery({
    queryKey: ['admin', 'agents', page, pageSize],
    queryFn: () => listAgents({ page, pageSize }),
  });

  const cityOptions = (citiesQuery.data?.items ?? []).map((city) => ({
    value: city.id,
    label: `${city.name}（${city.code}）`,
  }));
  const cityLabel = (cityId: string) => {
    const city = (citiesQuery.data?.items ?? []).find((item) => item.id === cityId);
    return city ? `${city.name}` : cityId;
  };

  const resetModal = () => {
    setModal(null);
    setModalError(undefined);
  };

  useEffect(() => {
    if (!modal) return;
    if (modal.type === 'create') {
      form.resetFields();
      form.setFieldsValue({ status: 'active' });
    } else if (modal.type === 'edit') {
      form.resetFields();
      form.setFieldsValue({
        name: modal.agent.name,
        user_id: modal.agent.user_id ?? undefined,
        contact_name: modal.agent.contact_name ?? undefined,
        contact_phone: modal.agent.contact_phone ?? undefined,
        status: modal.agent.status as AgentFormValues['status'],
      });
    } else {
      grantForm.resetFields();
    }
  }, [modal, form, grantForm]);

  const openCreate = () => {
    setModalError(undefined);
    setModal({ type: 'create' });
  };

  const openEdit = (agent: AdminAgent) => {
    setModalError(undefined);
    setModal({ type: 'edit', agent });
  };

  const openGrant = (agent: AdminAgent) => {
    setModalError(undefined);
    setModal({ type: 'grant', agent });
  };

  const submitModal = async () => {
    if (!modal) return;
    if (modal.type === 'create' || modal.type === 'edit') {
      const values = await form.validateFields();
      setSubmitting(true);
      setModalError(undefined);
      try {
        if (modal.type === 'create') {
          await createAgent({
            name: values.name.trim(),
            user_id: values.user_id?.trim() || undefined,
            contact_name: values.contact_name?.trim() || undefined,
            contact_phone: values.contact_phone?.trim() || undefined,
            status: values.status,
          });
          message.success('代理已创建');
        } else {
          await updateAgent(modal.agent.id, {
            name: values.name.trim(),
            user_id: values.user_id?.trim() ?? '',
            contact_name: values.contact_name?.trim() ?? '',
            contact_phone: values.contact_phone?.trim() ?? '',
            status: values.status,
          });
          message.success('代理已更新');
        }
        resetModal();
        await queryClient.invalidateQueries({ queryKey: ['admin', 'agents'] });
      } catch (error) {
        setModalError(error);
      } finally {
        setSubmitting(false);
      }
      return;
    }
    const values = await grantForm.validateFields();
    setSubmitting(true);
    setModalError(undefined);
    try {
      await grantAgentCity(
        modal.agent.id,
        values.city_id,
        formatDateTimeLocalInputToIso(values.valid_from),
        formatDateTimeLocalInputToIso(values.valid_to),
      );
      message.success('代理城市授权已生效');
      resetModal();
      await queryClient.invalidateQueries({ queryKey: ['admin', 'agents'] });
    } catch (error) {
      setModalError(error);
    } finally {
      setSubmitting(false);
    }
  };

  const handleRevokeCity = (agent: AdminAgent, cityId: string) => {
    setRevokeError(undefined);
    confirmModal.confirm({
      title: '确认收回代理城市授权',
      content: `将收回代理「${agent.name}」对城市「${cityLabel(cityId)}」的授权，该操作会写入审计日志。`,
      okText: '确认收回',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: async () => {
        try {
          await revokeAgentCity(agent.id, cityId);
          message.success('代理城市授权已收回');
          await queryClient.invalidateQueries({ queryKey: ['admin', 'agents'] });
        } catch (error) {
          const info = describeApiError(error);
          setRevokeError(error);
          message.error(`收回失败：${info.message}（${info.code}）`);
          throw error;
        }
      },
    });
  };

  const columns: TableProps<AdminAgent>['columns'] = [
    { title: '代理名称', dataIndex: 'name', key: 'name' },
    { title: '代理 ID', dataIndex: 'id', key: 'id', render: (value: string) => <Typography.Text code>{value}</Typography.Text> },
    { title: '联系人', dataIndex: 'contact_name', key: 'contact_name', render: (value?: string) => value || '-' },
    { title: '联系电话', dataIndex: 'contact_phone', key: 'contact_phone', render: (value?: string) => value || '-' },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (status: string) => (
        <Tag color={AGENT_STATUS_COLORS[status] ?? 'default'}>{AGENT_STATUS_LABELS[status] ?? status}</Tag>
      ),
    },
    {
      title: '授权城市',
      dataIndex: 'city_ids',
      key: 'city_ids',
      render: (cityIds: string[] | undefined, agent) => (
        <Space size={[4, 4]} wrap>
          {(cityIds ?? []).length === 0 ? (
            <Typography.Text type="secondary">未授权</Typography.Text>
          ) : (
            (cityIds ?? []).map((cityId) => (
              <Tag
                key={cityId}
                closable
                onClose={(event) => {
                  event.preventDefault();
                  handleRevokeCity(agent, cityId);
                }}
              >
                {cityLabel(cityId)}
              </Tag>
            ))
          )}
        </Space>
      ),
    },
    { title: '创建时间', dataIndex: 'created_at', key: 'created_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '操作',
      key: 'actions',
      render: (_, agent) => (
        <Space size="small" wrap>
          <Button size="small" onClick={() => openEdit(agent)}>
            编辑
          </Button>
          <Button size="small" onClick={() => openGrant(agent)}>
            授权城市
          </Button>
        </Space>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="代理管理"
        extra={
          <Button type="primary" onClick={openCreate}>
            新建代理
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            首期生产种子不创建代理且关闭城市代理开关；本页用于完整组织能力管理与后续运营期配置。
          </Typography.Paragraph>
          {revokeError ? <ApiErrorAlert error={revokeError} /> : null}
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminAgent>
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
        title={
          modal?.type === 'create'
            ? '新建代理'
            : modal?.type === 'edit'
              ? `编辑代理 · ${modal.agent.name}`
              : modal?.type === 'grant'
                ? `授权城市 · ${modal.agent.name}`
                : ''
        }
        okText={modal?.type === 'grant' ? '确认授权' : modal?.type === 'edit' ? '保存' : '创建'}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void submitModal().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) resetModal();
        }}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}
          {modal?.type === 'create' || modal?.type === 'edit' ? (
            <Form<AgentFormValues> form={form} name="agentForm" layout="vertical">
              <Form.Item label="代理名称" name="name" rules={[{ required: true, message: '请输入代理名称' }, { max: 128, message: '最多 128 个字符' }]}>
                <Input />
              </Form.Item>
              <Form.Item label="关联登录用户 ID" name="user_id" extra="可选；城市代理角色授予前需先配置代理主体">
                <Input placeholder="ULID 用户 ID" />
              </Form.Item>
              <Form.Item label="联系人" name="contact_name" rules={[{ max: 64, message: '最多 64 个字符' }]}>
                <Input />
              </Form.Item>
              <Form.Item label="联系电话" name="contact_phone" rules={[{ max: 32, message: '最多 32 个字符' }]}>
                <Input />
              </Form.Item>
              <Form.Item label="状态" name="status" rules={[{ required: true, message: '请选择状态' }]}>
                <Select options={Object.entries(AGENT_STATUS_LABELS).map(([value, label]) => ({ value, label }))} />
              </Form.Item>
            </Form>
          ) : null}
          {modal?.type === 'grant' ? (
            <Form<GrantCityValues> form={grantForm} name="grantCityForm" layout="vertical">
              <Descriptions size="small" column={1} bordered>
                <Descriptions.Item label="当前已授权城市">
                  {(modal.agent.city_ids ?? []).length > 0
                    ? (modal.agent.city_ids ?? []).map((id) => cityLabel(id)).join('、')
                    : '无'}
                </Descriptions.Item>
              </Descriptions>
              <Form.Item label="授权城市" name="city_id" rules={[{ required: true, message: '请选择城市' }]}>
                <Select placeholder="请选择城市" options={cityOptions} loading={citiesQuery.isLoading} />
              </Form.Item>
              <Form.Item label="生效时间（可选）" name="valid_from" extra="留空表示立即生效">
                <Input type="datetime-local" />
              </Form.Item>
              <Form.Item label="失效时间（可选）" name="valid_to">
                <Input type="datetime-local" />
              </Form.Item>
            </Form>
          ) : null}
        </Space>
      </Modal>
    </Space>
  );
}
