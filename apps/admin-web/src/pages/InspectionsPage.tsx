// 巡检记录（T16）：巡检列表、得分/结果展示与现场巡检提交。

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
  createAgentInspection,
  listAgentInspections,
  listAgentMerchants,
  type AdminInspection,
  type CreateInspectionInput,
} from '@/lib/api';
import {
  formatDateTime,
  formatDateTimeLocalInputToIso,
  formatJson,
  INSPECTION_RESULT_COLORS,
  INSPECTION_RESULT_LABELS,
  INSPECTION_STATUS_COLORS,
  INSPECTION_STATUS_LABELS,
} from '@/lib/format';

interface InspectionFormValues {
  merchant_id: string;
  inspected_at?: string;
  score?: number | null;
  result?: string;
  status?: string;
  note?: string;
  rectification_note?: string;
  media_urls?: string;
}

export default function InspectionsPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<InspectionFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [createOpen, setCreateOpen] = useState(false);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);
  const [detail, setDetail] = useState<AdminInspection | null>(null);

  const merchantsQuery = useQuery({
    queryKey: ['agent', 'merchants', 'options'],
    queryFn: () => listAgentMerchants({ page: 1, pageSize: 100 }),
  });
  const query = useQuery({
    queryKey: ['agent', 'inspections', page, pageSize],
    queryFn: () => listAgentInspections({ page, pageSize }),
  });

  const merchantOptions = useMemo(
    () =>
      (merchantsQuery.data?.items ?? []).map((merchant) => ({
        value: merchant.id,
        label: `${merchant.name}（${merchant.id}）`,
      })),
    [merchantsQuery.data],
  );
  const merchantName = (merchantId: string) => {
    const merchant = (merchantsQuery.data?.items ?? []).find((item) => item.id === merchantId);
    return merchant ? merchant.name : merchantId;
  };

  useEffect(() => {
    if (!createOpen) return;
    form.resetFields();
    form.setFieldsValue({ status: 'submitted' });
    setModalError(undefined);
  }, [createOpen, form]);

  const closeCreate = () => {
    if (submitting) return;
    setCreateOpen(false);
    setModalError(undefined);
  };

  const handleCreate = async (values: InspectionFormValues) => {
    setSubmitting(true);
    setModalError(undefined);
    try {
      const payload: CreateInspectionInput = { merchant_id: values.merchant_id };
      const inspectedAt = formatDateTimeLocalInputToIso(values.inspected_at);
      if (inspectedAt) payload.inspected_at = inspectedAt;
      if (typeof values.score === 'number') payload.score = values.score;
      if (values.result) payload.result = values.result;
      if (values.status) payload.status = values.status;
      if (values.note?.trim()) payload.note = values.note.trim();
      if (values.rectification_note?.trim()) payload.rectification_note = values.rectification_note.trim();
      const urls = (values.media_urls ?? '')
        .split(/[\n,]/)
        .map((item) => item.trim())
        .filter(Boolean);
      if (urls.length > 0) payload.media_urls = urls;
      await createAgentInspection(payload);
      message.success('巡检记录已提交');
      setSubmitting(false);
      setCreateOpen(false);
      setModalError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['agent', 'inspections'] });
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const columns: TableProps<AdminInspection>['columns'] = [
    {
      title: '巡检时间',
      dataIndex: 'inspected_at',
      key: 'inspected_at',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '商户',
      dataIndex: 'merchant_id',
      key: 'merchant_id',
      render: (value: string) => merchantName(value),
    },
    {
      title: '得分',
      dataIndex: 'score',
      key: 'score',
      render: (value?: number) => (value === undefined || value === null ? '-' : value),
    },
    {
      title: '结果',
      dataIndex: 'result',
      key: 'result',
      render: (value: string) => (
        <Tag color={INSPECTION_RESULT_COLORS[value] ?? 'default'}>
          {INSPECTION_RESULT_LABELS[value] ?? value}
        </Tag>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (value: string) => (
        <Tag color={INSPECTION_STATUS_COLORS[value] ?? 'default'}>
          {INSPECTION_STATUS_LABELS[value] ?? value}
        </Tag>
      ),
    },
    {
      title: '检查项',
      dataIndex: 'findings',
      key: 'findings',
      render: (findings?: AdminInspection['findings']) => {
        if (!findings || findings.length === 0) return '-';
        const failed = findings.filter((item) => !item.passed).length;
        return `${findings.length} 项${failed > 0 ? `（${failed} 项未通过）` : '（全部通过）'}`;
      },
    },
    {
      title: '备注',
      dataIndex: 'note',
      key: 'note',
      render: (value?: string) => value || '-',
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) => (
        <Button size="small" onClick={() => setDetail(record)}>
          查看
        </Button>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="巡检记录"
        extra={
          <Button type="primary" onClick={() => setCreateOpen(true)}>
            提交巡检
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            巡检记录用于跟踪商户现场检查结果；未显式指定结果时由得分自动推导（≥90 通过、≥60 待整改、否则不通过）。
          </Typography.Paragraph>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          {merchantsQuery.isError ? <ApiErrorAlert error={merchantsQuery.error} /> : null}
          <Table<AdminInspection>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            locale={{ emptyText: <Empty description="暂无巡检记录" /> }}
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
        title="提交巡检记录"
        okText="提交"
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => form.submit()}
        onCancel={closeCreate}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}
          <Form<InspectionFormValues>
            form={form}
            layout="vertical"
            name="inspectionForm"
            onFinish={(values) => void handleCreate(values)}
          >
            <Form.Item label="商户" name="merchant_id" rules={[{ required: true, message: '请选择商户' }]}>
              <Select
                showSearch
                optionFilterProp="label"
                options={merchantOptions}
                loading={merchantsQuery.isLoading}
                placeholder="选择巡检商户"
              />
            </Form.Item>
            <Form.Item label="巡检时间（可选）" name="inspected_at">
              <Input type="datetime-local" />
            </Form.Item>
            <Form.Item label="巡检得分" name="score" rules={[{ type: 'number', min: 0, max: 100, message: '得分范围 0–100' }]}>
              <InputNumber min={0} max={100} style={{ width: '100%' }} placeholder="0–100" />
            </Form.Item>
            <Form.Item label="巡检结果" name="result">
              <Select
                allowClear
                placeholder="留空则按得分自动推导"
                options={Object.entries(INSPECTION_RESULT_LABELS).map(([value, label]) => ({ value, label }))}
              />
            </Form.Item>
            <Form.Item label="记录状态" name="status">
              <Select
                options={Object.entries(INSPECTION_STATUS_LABELS).map(([value, label]) => ({ value, label }))}
              />
            </Form.Item>
            <Form.Item label="巡检备注" name="note">
              <Input.TextArea rows={3} placeholder="现场发现与说明" />
            </Form.Item>
            <Form.Item label="整改说明（可选）" name="rectification_note">
              <Input.TextArea rows={2} placeholder="需要商户整改的事项" />
            </Form.Item>
            <Form.Item label="媒体附件 URL（可选）" name="media_urls">
              <Input.TextArea rows={2} placeholder="每行一个 URL" />
            </Form.Item>
          </Form>
        </Space>
      </Modal>

      <Drawer
        open={detail !== null}
        title={detail ? `巡检详情 · ${merchantName(detail.merchant_id)}` : '巡检详情'}
        width={560}
        onClose={() => setDetail(null)}
      >
        {detail ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Descriptions
              column={1}
              size="small"
              items={[
                { key: 'id', label: '巡检 ID', children: <Typography.Text code>{detail.id}</Typography.Text> },
                { key: 'merchant', label: '商户', children: merchantName(detail.merchant_id) },
                { key: 'city', label: '城市', children: detail.city_id || '-' },
                { key: 'agent', label: '代理', children: detail.agent_id || '-' },
                { key: 'time', label: '巡检时间', children: formatDateTime(detail.inspected_at) },
                { key: 'score', label: '得分', children: detail.score ?? '-' },
                {
                  key: 'result',
                  label: '结果',
                  children: (
                    <Tag color={INSPECTION_RESULT_COLORS[detail.result] ?? 'default'}>
                      {INSPECTION_RESULT_LABELS[detail.result] ?? detail.result}
                    </Tag>
                  ),
                },
                {
                  key: 'status',
                  label: '状态',
                  children: (
                    <Tag color={INSPECTION_STATUS_COLORS[detail.status] ?? 'default'}>
                      {INSPECTION_STATUS_LABELS[detail.status] ?? detail.status}
                    </Tag>
                  ),
                },
                { key: 'note', label: '备注', children: detail.note || '-' },
                { key: 'rectify', label: '整改说明', children: detail.rectification_note || '-' },
              ]}
            />
            {detail.findings && detail.findings.length > 0 ? (
              <Card size="small" title="检查项">
                <Space direction="vertical" size="small" style={{ width: '100%' }}>
                  {detail.findings.map((finding, index) => (
                    <Space key={`${finding.item}-${index}`} size={6} wrap>
                      <Tag color={finding.passed ? 'green' : 'red'}>
                        {finding.passed ? '通过' : '未通过'}
                      </Tag>
                      <Typography.Text>{finding.item}</Typography.Text>
                      {finding.note ? <Typography.Text type="secondary">：{finding.note}</Typography.Text> : null}
                    </Space>
                  ))}
                </Space>
              </Card>
            ) : null}
            {detail.media_urls && detail.media_urls.length > 0 ? (
              <Card size="small" title="媒体 URL">
                <Typography.Paragraph style={{ whiteSpace: 'pre-wrap', marginBottom: 0 }}>
                  {detail.media_urls.join('\n')}
                </Typography.Paragraph>
              </Card>
            ) : null}
            <Card size="small" title="原始检查清单 / 附件">
              <pre style={{ margin: 0, whiteSpace: 'pre-wrap' }} data-testid="inspection-raw-json">
                {formatJson({ checklist: detail.checklist, attachments: detail.attachments })}
              </pre>
            </Card>
          </Space>
        ) : null}
      </Drawer>
    </Space>
  );
}
