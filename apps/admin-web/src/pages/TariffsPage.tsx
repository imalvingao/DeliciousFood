// 费率版本管理（T15/T16）：列出 tariff_version 并创建新的 SaaS 营业日服务费版本（660 分 = 6.60 元）。

import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Empty,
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
  createAdminTariff,
  listAdminTariffs,
  type AdminTariffVersion,
  type CreateTariffInput,
} from '@/lib/api';
import {
  FEE_TYPE_LABELS,
  formatDateTime,
  formatDateTimeLocalInputToIso,
  formatFenYuan,
  TARIFF_STATUS_COLORS,
  TARIFF_STATUS_LABELS,
  yuanToFen,
} from '@/lib/format';
import { SAAS_DAY_FEE_FEN } from '@/lib/product';

interface TariffFormValues {
  amountYuan: number;
  ratioBp?: number | null;
  effectiveFrom?: string;
  status: 'draft' | 'active';
}

export default function TariffsPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<TariffFormValues>();
  const [createOpen, setCreateOpen] = useState(false);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const query = useQuery({
    queryKey: ['admin', 'tariffs'],
    queryFn: () => listAdminTariffs(),
  });

  useEffect(() => {
    if (!createOpen) return;
    form.resetFields();
    form.setFieldsValue({ amountYuan: SAAS_DAY_FEE_FEN / 100, status: 'active' });
    setModalError(undefined);
  }, [createOpen, form]);

  const handleCreate = async (values: TariffFormValues) => {
    const amountFen = yuanToFen(values.amountYuan);
    if (amountFen === undefined || amountFen <= 0) {
      form.setFields([{ name: 'amountYuan', errors: ['金额必须大于 0'] }]);
      return;
    }
    const payload: CreateTariffInput = {
      fee_type: 'saas_day_fee',
      amount_fen: amountFen,
      status: values.status,
    };
    if (typeof values.ratioBp === 'number') payload.ratio_bp = Math.round(values.ratioBp);
    const effectiveFrom = formatDateTimeLocalInputToIso(values.effectiveFrom);
    if (effectiveFrom) payload.effective_from = effectiveFrom;

    setSubmitting(true);
    setModalError(undefined);
    try {
      await createAdminTariff(payload);
      message.success('费率版本已创建');
      setSubmitting(false);
      setCreateOpen(false);
      setModalError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'tariffs'] });
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const columns: TableProps<AdminTariffVersion>['columns'] = [
    {
      title: '版本',
      dataIndex: 'version',
      key: 'version',
      render: (value: number) => <Typography.Text strong>v{value}</Typography.Text>,
    },
    {
      title: '费用类型',
      dataIndex: 'fee_type',
      key: 'fee_type',
      render: (value: string) => FEE_TYPE_LABELS[value] ?? value,
    },
    {
      title: '金额',
      dataIndex: 'amount_fen',
      key: 'amount_fen',
      render: (value: number) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong>{formatFenYuan(value)}</Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {value} 分
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '分成比例',
      dataIndex: 'ratio_bp',
      key: 'ratio_bp',
      render: (value?: number) => {
        if (value === undefined || value === null) return '-';
        return `${value} bp（${(value / 100).toFixed(2)}%）`;
      },
    },
    {
      title: '生效开始',
      dataIndex: 'effective_from',
      key: 'effective_from',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '生效结束',
      dataIndex: 'effective_to',
      key: 'effective_to',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (value: string) => (
        <Tag color={TARIFF_STATUS_COLORS[value] ?? 'default'}>{TARIFF_STATUS_LABELS[value] ?? value}</Tag>
      ),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      render: (value?: string) => formatDateTime(value),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="费率版本管理"
        extra={
          <Button type="primary" onClick={() => setCreateOpen(true)}>
            新建费率版本
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="SaaS 营业日服务费标准为 660 分 / 有效营业日（6.60 元）。"
            description="创建生效中（active）的新版本会自动退役当前生效版本；历史版本保留用于账单追溯。"
          />
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminTariffVersion>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data ?? []}
            locale={{ emptyText: <Empty description="暂无费率版本" /> }}
            pagination={false}
          />
        </Space>
      </Card>

      <Modal
        open={createOpen}
        title="新建费率版本"
        okText="创建"
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => form.submit()}
        onCancel={() => {
          if (!submitting) {
            setCreateOpen(false);
            setModalError(undefined);
          }
        }}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}
          <Form<TariffFormValues>
            form={form}
            layout="vertical"
            name="tariffForm"
            onFinish={(values) => void handleCreate(values)}
          >
            <Form.Item label="费用类型">
              <Select
                disabled
                value="saas_day_fee"
                options={[{ value: 'saas_day_fee', label: FEE_TYPE_LABELS.saas_day_fee }]}
              />
            </Form.Item>
            <Form.Item
              label="日费金额（元）"
              name="amountYuan"
              extra={`默认 ${SAAS_DAY_FEE_FEN} 分 = ${formatFenYuan(SAAS_DAY_FEE_FEN)}；提交时按 1 元 = 100 分换算为分。`}
              rules={[{ required: true, message: '请输入日费金额' }]}
            >
              <InputNumber min={0.01} step={0.01} precision={2} style={{ width: '100%' }} placeholder="6.60" />
            </Form.Item>
            <Form.Item
              label="代理分成比例（基点，可选）"
              name="ratioBp"
              extra="范围为 0–10000 基点，例如 2000 bp = 20%。"
              rules={[{ type: 'number', min: 0, max: 10000, message: '分成比例范围为 0–10000 bp' }]}
            >
              <InputNumber min={0} max={10000} precision={0} style={{ width: '100%' }} placeholder="例如 2000" />
            </Form.Item>
            <Form.Item label="生效开始时间（可选）" name="effectiveFrom">
              <Input type="datetime-local" />
            </Form.Item>
            <Form.Item label="状态" name="status" rules={[{ required: true, message: '请选择状态' }]}>
              <Select
                options={[
                  { value: 'active', label: '生效中（active）' },
                  { value: 'draft', label: '草稿（draft）' },
                ]}
              />
            </Form.Item>
          </Form>
        </Space>
      </Modal>
    </Space>
  );
}
