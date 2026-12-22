// 城市运营：列表 / 新建 / 编辑（平台管理员）。

import { useEffect, useState } from 'react';
import {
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
import ApiErrorAlert from '@/components/ApiErrorAlert';
import { createCity, listCities, updateCity, type AdminCity, type CityUpsertInput } from '@/lib/api';
import { formatDateTime } from '@/lib/format';

interface CityFormValues {
  code: string;
  name: string;
  timezone: string;
  status: 'active' | 'inactive';
}

type ModalState = { mode: 'create' } | { mode: 'edit'; city: AdminCity };

export default function CitiesPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<CityFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [modal, setModal] = useState<ModalState | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const query = useQuery({
    queryKey: ['admin', 'cities', page, pageSize],
    queryFn: () => listCities({ page, pageSize }),
  });

  useEffect(() => {
    if (!modal) return;
    form.resetFields();
    if (modal.mode === 'create') {
      form.setFieldsValue({ timezone: 'Asia/Shanghai', status: 'active' });
    } else {
      form.setFieldsValue({
        code: modal.city.code,
        name: modal.city.name,
        timezone: modal.city.timezone,
        status: modal.city.status,
      });
    }
  }, [modal, form]);

  const openCreate = () => {
    setModalError(undefined);
    setModal({ mode: 'create' });
  };

  const openEdit = (city: AdminCity) => {
    setModalError(undefined);
    setModal({ mode: 'edit', city });
  };

  const closeModal = () => {
    if (submitting) return;
    setModal(null);
    setModalError(undefined);
  };

  const handleSubmit = async (values: CityFormValues) => {
    if (!modal) return;
    setSubmitting(true);
    setModalError(undefined);
    const payload: CityUpsertInput = {
      code: values.code.trim(),
      name: values.name.trim(),
      timezone: values.timezone.trim(),
      status: values.status,
    };
    try {
      if (modal.mode === 'create') {
        await createCity(payload);
        message.success('城市已创建');
      } else {
        await updateCity(modal.city.id, payload);
        message.success('城市已更新');
      }
      setSubmitting(false);
      setModal(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'cities'] });
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const columns: TableProps<AdminCity>['columns'] = [
    {
      title: '城市编码',
      dataIndex: 'code',
      key: 'code',
      render: (value: string) => <Typography.Text code>{value}</Typography.Text>,
    },
    { title: '城市名称', dataIndex: 'name', key: 'name' },
    { title: '时区', dataIndex: 'timezone', key: 'timezone' },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (status: string) => (
        <Tag color={status === 'active' ? 'green' : 'default'}>{status === 'active' ? '启用中' : '已停用'}</Tag>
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
      render: (_, city) => (
        <Button size="small" onClick={() => openEdit(city)}>
          编辑
        </Button>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="城市运营"
        extra={
          <Button type="primary" onClick={openCreate}>
            新建城市
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            城市是平台组织与商户归属的基本维度；停用城市后公开城市列表不再返回该城市。
          </Typography.Paragraph>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminCity>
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
        title={modal?.mode === 'edit' ? `编辑城市 · ${modal.city.name}` : '新建城市'}
        okText={modal?.mode === 'edit' ? '保存' : '创建'}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => form.submit()}
        onCancel={closeModal}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}
          <Form<CityFormValues> form={form} name="cityForm" layout="vertical" onFinish={(values) => void handleSubmit(values)}>
            <Form.Item
              label="城市编码"
              name="code"
              rules={[
                { required: true, message: '请输入城市编码' },
                { pattern: /^[A-Za-z0-9_-]{1,32}$/, message: '仅支持字母、数字、下划线和短横线（最多 32 位）' },
              ]}
            >
              <Input placeholder="如 CITY001" maxLength={32} />
            </Form.Item>
            <Form.Item label="城市名称" name="name" rules={[{ required: true, message: '请输入城市名称' }, { max: 128, message: '最多 128 个字符' }]}>
              <Input placeholder="如 杭州" />
            </Form.Item>
            <Form.Item label="时区" name="timezone" rules={[{ required: true, message: '请输入 IANA 时区' }]}>
              <Input placeholder="Asia/Shanghai" />
            </Form.Item>
            <Form.Item label="状态" name="status" rules={[{ required: true, message: '请选择状态' }]}>
              <Select
                options={[
                  { value: 'active', label: '启用中' },
                  { value: 'inactive', label: '已停用' },
                ]}
              />
            </Form.Item>
          </Form>
        </Space>
      </Modal>
    </Space>
  );
}
