// 营业日账单（T15/T16）：账单列表、详情、确认、标记支付、豁免与人工调整（660 分 = 6.60 元）。

import { useMemo, useState } from 'react';
import {
  Alert,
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
  Statistic,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import {
  adjustAdminBill,
  confirmAdminBill,
  listAdminBills,
  listCities,
  listMerchants,
  markAdminBillPaid,
  waiveAdminBill,
  type AdminServiceDayBill,
} from '@/lib/api';
import {
  BILL_STATUS_COLORS,
  BILL_STATUS_LABELS,
  FEE_TYPE_LABELS,
  formatDateTime,
  formatFenYuan,
  yuanToFen,
} from '@/lib/format';

interface WaiveFormValues {
  reason: string;
}

interface AdjustFormValues {
  adjustmentYuan: number;
  reason: string;
}

/** 将分金额格式化为“6.60 元”，同时返回分单位便于双口径展示。 */
function FenAmount({ fen }: { fen?: number | null }) {
  if (fen === undefined || fen === null) return <>-</>;
  return (
    <Space size={4} direction="vertical" style={{ lineHeight: 1.2 }}>
      <Typography.Text strong>{formatFenYuan(fen)}</Typography.Text>
      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
        {fen} 分
      </Typography.Text>
    </Space>
  );
}

export default function BillsPage() {
  const { message, modal } = App.useApp();
  const queryClient = useQueryClient();
  const [waiveForm] = Form.useForm<WaiveFormValues>();
  const [adjustForm] = Form.useForm<AdjustFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [cityId, setCityId] = useState<string | undefined>(undefined);
  const [merchantId, setMerchantId] = useState<string | undefined>(undefined);
  const [businessDay, setBusinessDay] = useState('');
  const [detail, setDetail] = useState<AdminServiceDayBill | null>(null);
  const [waiving, setWaiving] = useState<AdminServiceDayBill | null>(null);
  const [adjusting, setAdjusting] = useState<AdminServiceDayBill | null>(null);
  const [actionError, setActionError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);
  const [actingId, setActingId] = useState<string | null>(null);

  const citiesQuery = useQuery({
    queryKey: ['admin', 'cities', 'options'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
  });
  const merchantsQuery = useQuery({
    queryKey: ['admin', 'merchants', 'options'],
    queryFn: () => listMerchants({ page: 1, pageSize: 100 }),
  });
  const query = useQuery({
    queryKey: ['admin', 'bills', page, pageSize, cityId, merchantId, businessDay],
    queryFn: () =>
      listAdminBills({
        page,
        pageSize,
        cityId,
        merchantId,
        businessDay: businessDay.trim() || undefined,
      }),
  });

  const cityOptions = useMemo(
    () =>
      (citiesQuery.data?.items ?? []).map((city) => ({
        value: city.id,
        label: city.name,
      })),
    [citiesQuery.data],
  );
  const merchantOptions = useMemo(
    () =>
      (merchantsQuery.data?.items ?? [])
        .filter((merchant) => !cityId || merchant.city_id === cityId)
        .map((merchant) => ({
          value: merchant.id,
          label: merchant.name,
        })),
    [merchantsQuery.data, cityId],
  );
  const cityName = (id?: string) => {
    if (!id) return '-';
    return (citiesQuery.data?.items ?? []).find((city) => city.id === id)?.name ?? id;
  };
  const merchantName = (id?: string) => {
    if (!id) return '-';
    return (merchantsQuery.data?.items ?? []).find((merchant) => merchant.id === id)?.name ?? id;
  };

  const refreshBills = async (updated?: AdminServiceDayBill) => {
    await queryClient.invalidateQueries({ queryKey: ['admin', 'bills'] });
    if (updated) setDetail((current) => (current && current.id === updated.id ? updated : current));
  };

  const runAction = async (
    bill: AdminServiceDayBill,
    label: string,
    action: () => Promise<AdminServiceDayBill>,
  ) => {
    setActingId(bill.id);
    try {
      const updated = await action();
      message.success(`${label}成功`);
      setActingId(null);
      await refreshBills(updated);
    } catch (error) {
      setActingId(null);
      message.error(`${label}失败`);
      setActionError(error);
      setDetail(bill);
    }
  };

  const handleConfirm = (bill: AdminServiceDayBill) => {
    modal.confirm({
      title: '确认账单',
      content: `确认账单 ${bill.bill_no ?? bill.id}（${formatFenYuan(bill.payable_fen ?? bill.amount_fen)}）？`,
      okText: '确认账单',
      cancelText: '取消',
      onOk: () => runAction(bill, '确认账单', () => confirmAdminBill(bill.id)),
    });
  };

  const handleMarkPaid = (bill: AdminServiceDayBill) => {
    modal.confirm({
      title: '标记账单已支付',
      content: `确认已收到商户款项 ${formatFenYuan(bill.payable_fen ?? bill.amount_fen)}（${bill.payable_fen ?? bill.amount_fen} 分）？`,
      okText: '确认已支付',
      cancelText: '取消',
      onOk: () => runAction(bill, '标记已支付', () => markAdminBillPaid(bill.id)),
    });
  };

  const handleWaive = async (values: WaiveFormValues) => {
    if (!waiving) return;
    setSubmitting(true);
    setActionError(undefined);
    try {
      const updated = await waiveAdminBill(waiving.id, values.reason.trim());
      message.success('账单已豁免');
      setSubmitting(false);
      setWaiving(null);
      await refreshBills(updated);
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const handleAdjust = async (values: AdjustFormValues) => {
    if (!adjusting) return;
    const adjustmentFen = yuanToFen(values.adjustmentYuan);
    if (adjustmentFen === undefined || adjustmentFen === 0) {
      adjustForm.setFields([{ name: 'adjustmentYuan', errors: ['调整金额不能为 0'] }]);
      return;
    }
    setSubmitting(true);
    setActionError(undefined);
    try {
      const updated = await adjustAdminBill(adjusting.id, adjustmentFen, values.reason.trim());
      message.success('账单调整已生效');
      setSubmitting(false);
      setAdjusting(null);
      await refreshBills(updated);
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const columns: TableProps<AdminServiceDayBill>['columns'] = [
    {
      title: '账单号',
      dataIndex: 'bill_no',
      key: 'bill_no',
      render: (value: string | undefined, record) => (
        <Typography.Text code>{value || record.id}</Typography.Text>
      ),
    },
    {
      title: '营业日',
      dataIndex: 'business_day',
      key: 'business_day',
    },
    {
      title: '商户 / 城市',
      key: 'merchant',
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <span>{merchantName(record.merchant_id)}</span>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {cityName(record.city_id)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '费用类型',
      dataIndex: 'fee_type',
      key: 'fee_type',
      render: (value: string) => FEE_TYPE_LABELS[value] ?? value,
    },
    {
      title: '应收金额',
      dataIndex: 'amount_fen',
      key: 'amount_fen',
      render: (value: number) => <FenAmount fen={value} />,
    },
    {
      title: '调整金额',
      dataIndex: 'adjustment_fen',
      key: 'adjustment_fen',
      render: (value?: number) => <FenAmount fen={value ?? 0} />,
    },
    {
      title: '应付金额',
      dataIndex: 'payable_fen',
      key: 'payable_fen',
      render: (value: number | undefined, record) => <FenAmount fen={value ?? record.amount_fen} />,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (value: string) => (
        <Tag color={BILL_STATUS_COLORS[value] ?? 'default'}>{BILL_STATUS_LABELS[value] ?? value}</Tag>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) => {
        const busy = actingId === record.id;
        const canAdjust = record.status !== 'waived';
        return (
          <Space wrap size={4}>
            <Button size="small" onClick={() => setDetail(record)}>
              查看
            </Button>
            {record.status === 'pending' ? (
              <Button size="small" type="primary" loading={busy} onClick={() => handleConfirm(record)}>
                确认
              </Button>
            ) : null}
            {record.status === 'confirmed' ? (
              <Button size="small" type="primary" loading={busy} onClick={() => handleMarkPaid(record)}>
                标记已支付
              </Button>
            ) : null}
            {(record.status === 'pending' || record.status === 'confirmed') ? (
              <Button
                size="small"
                onClick={() => {
                  setActionError(undefined);
                  waiveForm.resetFields();
                  setWaiving(record);
                }}
              >
                豁免
              </Button>
            ) : null}
            {canAdjust ? (
              <Button
                size="small"
                onClick={() => {
                  setActionError(undefined);
                  adjustForm.resetFields();
                  adjustForm.setFieldsValue({ adjustmentYuan: 0 });
                  setAdjusting(record);
                }}
              >
                调整
              </Button>
            ) : null}
          </Space>
        );
      },
    },
  ];

  const actionErrorAlert = actionError ? (
    <ApiErrorAlert error={actionError} />
  ) : null;

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card title="营业日账单">
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="计费口径：SaaS 营业日服务费 660 分 / 有效营业日，展示为 6.60 元（1 元 = 100 分）。"
            description="账单支持人工调整，调整提交后立即生效并记录审计日志（审批人与操作人一致）。"
          />
          <Space wrap>
            <Select
              allowClear
              style={{ width: 180 }}
              placeholder="按城市筛选"
              value={cityId}
              options={cityOptions}
              onChange={(value) => {
                setCityId(value);
                setMerchantId(undefined);
                setPage(1);
              }}
            />
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              style={{ width: 220 }}
              placeholder="按商户筛选"
              value={merchantId}
              options={merchantOptions}
              onChange={(value) => {
                setMerchantId(value);
                setPage(1);
              }}
            />
            <Input
              type="date"
              style={{ width: 180 }}
              aria-label="营业日筛选"
              value={businessDay}
              onChange={(event) => {
                setBusinessDay(event.target.value);
                setPage(1);
              }}
            />
            <Button
              onClick={() => {
                setCityId(undefined);
                setMerchantId(undefined);
                setBusinessDay('');
                setPage(1);
              }}
            >
              重置筛选
            </Button>
          </Space>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminServiceDayBill>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            scroll={{ x: 1100 }}
            locale={{
              emptyText: (
                <Empty description={cityId || merchantId || businessDay ? '当前筛选条件下暂无账单' : '暂无账单'}>
                  {cityId || merchantId || businessDay ? (
                    <Button
                      size="small"
                      onClick={() => {
                        setCityId(undefined);
                        setMerchantId(undefined);
                        setBusinessDay('');
                        setPage(1);
                      }}
                    >
                      重置筛选
                    </Button>
                  ) : null}
                </Empty>
              ),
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

      <Drawer
        open={detail !== null}
        title={detail ? `账单详情 · ${detail.bill_no ?? detail.id}` : '账单详情'}
        width={600}
        onClose={() => {
          setDetail(null);
          setActionError(undefined);
        }}
      >
        {detail ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {actionErrorAlert}
            <Space size="large" wrap>
              <Statistic title="应收金额（元）" value={formatFenYuan(detail.amount_fen)} />
              <Statistic title="调整金额（元）" value={formatFenYuan(detail.adjustment_fen ?? 0)} />
              <Statistic title="应付金额（元）" value={formatFenYuan(detail.payable_fen ?? detail.amount_fen)} />
            </Space>
            <Descriptions
              column={1}
              size="small"
              items={[
                { key: 'id', label: '账单 ID', children: <Typography.Text code>{detail.id}</Typography.Text> },
                { key: 'bill_no', label: '账单号', children: detail.bill_no || '-' },
                {
                  key: 'status',
                  label: '状态',
                  children: (
                    <Tag color={BILL_STATUS_COLORS[detail.status] ?? 'default'}>
                      {BILL_STATUS_LABELS[detail.status] ?? detail.status}
                    </Tag>
                  ),
                },
                { key: 'merchant', label: '商户', children: `${merchantName(detail.merchant_id)}（${detail.merchant_id}）` },
                { key: 'city', label: '城市', children: cityName(detail.city_id) },
                { key: 'business_day', label: '营业日', children: detail.business_day },
                { key: 'fee_type', label: '费用类型', children: FEE_TYPE_LABELS[detail.fee_type] ?? detail.fee_type },
                { key: 'tariff', label: '费率版本', children: detail.tariff_version ?? '-' },
                {
                  key: 'amount_fen',
                  label: '应收金额',
                  children: `${formatFenYuan(detail.amount_fen)}（${detail.amount_fen} 分）`,
                },
                {
                  key: 'adjustment_fen',
                  label: '调整金额',
                  children: `${formatFenYuan(detail.adjustment_fen ?? 0)}（${detail.adjustment_fen ?? 0} 分）`,
                },
                {
                  key: 'payable_fen',
                  label: '应付金额',
                  children: `${formatFenYuan(detail.payable_fen ?? detail.amount_fen)}（${
                    detail.payable_fen ?? detail.amount_fen
                  } 分）`,
                },
                { key: 'confirmed_at', label: '确认时间', children: formatDateTime(detail.confirmed_at) },
                { key: 'paid_at', label: '支付时间', children: formatDateTime(detail.paid_at) },
                { key: 'waived_at', label: '豁免时间', children: formatDateTime(detail.waived_at) },
                { key: 'waive_reason', label: '豁免原因', children: detail.waive_reason || '-' },
                { key: 'created_at', label: '创建时间', children: formatDateTime(detail.created_at) },
                { key: 'updated_at', label: '更新时间', children: formatDateTime(detail.updated_at) },
              ]}
            />
            <Space wrap>
              {detail.status === 'pending' ? (
                <Button type="primary" onClick={() => handleConfirm(detail)}>
                  确认账单
                </Button>
              ) : null}
              {detail.status === 'confirmed' ? (
                <Button type="primary" onClick={() => handleMarkPaid(detail)}>
                  标记已支付
                </Button>
              ) : null}
              {(detail.status === 'pending' || detail.status === 'confirmed') ? (
                <Button
                  onClick={() => {
                    setActionError(undefined);
                    waiveForm.resetFields();
                    setWaiving(detail);
                  }}
                >
                  豁免
                </Button>
              ) : null}
              {detail.status !== 'waived' ? (
                <Button
                  onClick={() => {
                    setActionError(undefined);
                    adjustForm.resetFields();
                    adjustForm.setFieldsValue({ adjustmentYuan: 0 });
                    setAdjusting(detail);
                  }}
                >
                  调整账单
                </Button>
              ) : null}
            </Space>
          </Space>
        ) : null}
      </Drawer>

      <Modal
        open={waiving !== null}
        title={waiving ? `豁免账单 · ${waiving.bill_no ?? waiving.id}` : '豁免账单'}
        okText="确认豁免"
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => waiveForm.submit()}
        onCancel={() => {
          if (!submitting) {
            setWaiving(null);
            setActionError(undefined);
          }
        }}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {actionErrorAlert}
          <Alert type="warning" showIcon message="豁免后该账单不再收取，状态将变为已豁免。" />
          <Form<WaiveFormValues>
            form={waiveForm}
            layout="vertical"
            name="billWaiveForm"
            onFinish={(values) => void handleWaive(values)}
          >
            <Form.Item
              label="豁免原因"
              name="reason"
              rules={[
                { required: true, whitespace: true, message: '请输入豁免原因' },
                { max: 255, message: '原因不能超过 255 个字符' },
              ]}
            >
              <Input.TextArea rows={3} placeholder="请说明豁免依据" />
            </Form.Item>
          </Form>
        </Space>
      </Modal>

      <Modal
        open={adjusting !== null}
        title={adjusting ? `账单调整 · ${adjusting.bill_no ?? adjusting.id}` : '账单调整'}
        okText="提交调整"
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => adjustForm.submit()}
        onCancel={() => {
          if (!submitting) {
            setAdjusting(null);
            setActionError(undefined);
          }
        }}
        destroyOnHidden
      >
        {adjusting ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {actionErrorAlert}
            <Alert
              type="info"
              showIcon
              message="调整提交后立即生效（视为已完成审批）并写入审计日志；应付金额不能为负。"
              description={`当前应收 ${formatFenYuan(adjusting.amount_fen)}（${adjusting.amount_fen} 分），当前应付 ${formatFenYuan(
                adjusting.payable_fen ?? adjusting.amount_fen,
              )}（${adjusting.payable_fen ?? adjusting.amount_fen} 分）。`}
            />
            <Form<AdjustFormValues>
              form={adjustForm}
              layout="vertical"
              name="billAdjustForm"
              onFinish={(values) => void handleAdjust(values)}
            >
              <Form.Item
                label="调整金额（元，可为负）"
                name="adjustmentYuan"
                extra="例如输入 -0.50 表示调减 0.50 元（-50 分）；660 分 = 6.60 元。"
                rules={[{ required: true, message: '请输入调整金额' }]}
              >
                <InputNumber step={0.01} precision={2} style={{ width: '100%' }} placeholder="0.00" />
              </Form.Item>
              <Form.Item
                label="调整原因"
                name="reason"
                rules={[
                  { required: true, whitespace: true, message: '请输入调整原因' },
                  { max: 255, message: '原因不能超过 255 个字符' },
                ]}
              >
                <Input.TextArea rows={3} placeholder="请说明调整依据" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
