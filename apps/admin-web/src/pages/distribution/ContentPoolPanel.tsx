// 内容池与内容授权（T19）：内容池（经 city_pool 有效授权进入的已审核内容）与 content_license 授权列表/新增/撤回。
// 授权范围说明：city_pool 城市内容池；channel_distribution 渠道分发；internal 内部使用。
// 撤回授权幂等：未发布任务级联撤回；已发布任务保持已发布并记录 license_revoked 通知；内容立即移出内容池。

import { useEffect, useState } from 'react';
import {
  Alert,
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
import CapabilityNotice from '@/components/CapabilityNotice';
import {
  createContentLicense,
  listContentLicenses,
  listContentPool,
  revokeContentLicense,
  type AdminContentLicense,
  type AdminContentPost,
} from '@/lib/api';
import {
  LICENSE_SCOPE_LABELS,
  LICENSE_STATUS_COLORS,
  LICENSE_STATUS_LABELS,
  LICENSEE_TYPE_LABELS,
} from '@/lib/adminDomain';
import { formatDateTime, formatDateTimeLocalInputToIso } from '@/lib/format';

const LICENSEE_TYPE_OPTIONS = [
  { value: 'city_operator', label: '城市运营（city_operator，ID 为城市 ID）' },
  { value: 'city_agent', label: '城市代理（city_agent，ID 为城市 ID）' },
  { value: 'merchant', label: '商户（merchant，ID 为商户 ID）' },
];

const LICENSE_SCOPE_OPTIONS = [
  { value: 'city_pool', label: '城市内容池（city_pool）' },
  { value: 'channel_distribution', label: '渠道分发（channel_distribution）' },
  { value: 'internal', label: '内部使用（internal）' },
];

const CONTENT_TYPE_LABELS: Record<string, string> = {
  note: '图文笔记',
  video: '视频',
  dish_story: '菜品故事',
  event: '活动',
  announcement: '公告',
};

interface LicenseFormValues {
  content_id?: string;
  licensee_type?: string;
  licensee_id?: string;
  scope?: string;
  expires_at?: string;
}

type LicenseModal =
  | { kind: 'create'; contentId?: string }
  | { kind: 'revoke'; record: AdminContentLicense };

export default function ContentPoolPanel() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<LicenseFormValues>();
  const [licensePage, setLicensePage] = useState(1);
  const [licensePageSize, setLicensePageSize] = useState(10);
  const [poolPage, setPoolPage] = useState(1);
  const [poolPageSize, setPoolPageSize] = useState(10);
  const [cityFilter, setCityFilter] = useState('');
  const [modal, setModal] = useState<LicenseModal | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const licensesQuery = useQuery({
    queryKey: ['admin', 'content-licenses', licensePage, licensePageSize],
    queryFn: () => listContentLicenses({ page: licensePage, pageSize: licensePageSize }),
    retry: false,
  });
  const poolQuery = useQuery({
    queryKey: ['admin', 'content-pool', poolPage, poolPageSize, cityFilter],
    queryFn: () =>
      listContentPool({
        page: poolPage,
        pageSize: poolPageSize,
        cityId: cityFilter.trim() || undefined,
      }),
    retry: false,
  });

  useEffect(() => {
    if (!modal || modal.kind !== 'create') return;
    form.resetFields();
    form.setFieldsValue({
      content_id: modal.contentId ?? '',
      licensee_type: 'city_operator',
      scope: 'city_pool',
    });
  }, [modal, form]);

  const openModal = (next: LicenseModal) => {
    setModalError(undefined);
    setModal(next);
  };

  const closeModal = () => {
    if (submitting) return;
    setModal(null);
    setModalError(undefined);
  };

  const handleSubmit = async () => {
    if (!modal || modal.kind !== 'create') return;
    const values = await form.validateFields();
    setSubmitting(true);
    setModalError(undefined);
    try {
      const contentId = (values.content_id ?? '').trim();
      await createContentLicense(contentId, {
        licensee_type: values.licensee_type as 'city_agent' | 'city_operator' | 'merchant',
        licensee_id: (values.licensee_id ?? '').trim(),
        scope: values.scope as 'city_pool' | 'channel_distribution' | 'internal',
        expires_at: formatDateTimeLocalInputToIso(values.expires_at),
      });
      message.success('内容授权已创建');
      setSubmitting(false);
      setModal(null);
      setModalError(undefined);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['admin', 'content-licenses'] }),
        queryClient.invalidateQueries({ queryKey: ['admin', 'content-pool'] }),
        queryClient.invalidateQueries({ queryKey: ['admin', 'distribution-tasks'] }),
      ]);
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const handleRevoke = async () => {
    if (!modal || modal.kind !== 'revoke') return;
    setSubmitting(true);
    setModalError(undefined);
    try {
      await revokeContentLicense(modal.record.id);
      message.success('内容授权已撤回（未发布任务已级联撤回）');
      setSubmitting(false);
      setModal(null);
      setModalError(undefined);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['admin', 'content-licenses'] }),
        queryClient.invalidateQueries({ queryKey: ['admin', 'content-pool'] }),
        queryClient.invalidateQueries({ queryKey: ['admin', 'distribution-tasks'] }),
      ]);
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const licenseColumns: TableProps<AdminContentLicense>['columns'] = [
    {
      title: '授权 ID / 内容',
      key: 'license',
      width: 260,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Typography.Text code data-testid={`license-id-${record.id}`}>
            {record.id}
          </Typography.Text>
          <Typography.Text type="secondary">内容：{record.content_id}</Typography.Text>
          {record.licensor_merchant_id ? (
            <Typography.Text type="secondary">授权方商户：{record.licensor_merchant_id}</Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '被授权方',
      key: 'licensee',
      width: 220,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Tag>{LICENSEE_TYPE_LABELS[record.licensee_type] ?? record.licensee_type}</Tag>
          <Typography.Text type="secondary">被授权方 ID：{record.licensee_id}</Typography.Text>
        </Space>
      ),
    },
    {
      title: '授权范围',
      key: 'scope',
      width: 180,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Tag color="geekblue">{LICENSE_SCOPE_LABELS[record.scope] ?? record.scope}</Tag>
          <Typography.Text type="secondary">{record.scope}</Typography.Text>
        </Space>
      ),
    },
    {
      title: '状态',
      key: 'status',
      width: 160,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Tag color={LICENSE_STATUS_COLORS[record.status] ?? 'default'}>
            {LICENSE_STATUS_LABELS[record.status] ?? record.status}
          </Tag>
          <Typography.Text type="secondary">
            过期时间：{formatDateTime(record.expires_at)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 140,
      render: (_, record) => (
        <Button
          size="small"
          danger
          data-testid={`license-revoke-${record.id}`}
          disabled={record.status !== 'active'}
          onClick={() => openModal({ kind: 'revoke', record })}
        >
          撤回授权
        </Button>
      ),
    },
  ];

  const poolColumns: TableProps<AdminContentPost>['columns'] = [
    {
      title: '内容',
      key: 'content',
      width: 300,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Typography.Text strong>{record.title || '（无标题）'}</Typography.Text>
          <Typography.Text code>{record.id}</Typography.Text>
          <Typography.Text type="secondary">
            {CONTENT_TYPE_LABELS[record.type] ?? record.type} · 商户 {record.merchant_id}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '审核 / 发布时间',
      key: 'publish',
      width: 220,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Tag color="green">已审核通过</Tag>
          <Typography.Text type="secondary">
            发布时间：{formatDateTime(record.published_at)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 150,
      render: (_, record) => (
        <Button
          size="small"
          data-testid={`pool-license-${record.id}`}
          onClick={() => openModal({ kind: 'create', contentId: record.id })}
        >
          新增授权
        </Button>
      ),
    },
  ];

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Card
        title="内容授权（content_license）"
        data-testid="content-licenses-panel"
        extra={
          <Space>
            <Button
              type="primary"
              data-testid="license-create-button"
              onClick={() => openModal({ kind: 'create' })}
            >
              新增内容授权
            </Button>
            <Button onClick={() => void licensesQuery.refetch()}>刷新</Button>
          </Space>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="内容授权范围与撤回影响"
            description="授权范围：城市内容池（city_pool）让已审核内容进入对应城市内容池；渠道分发（channel_distribution）允许用于渠道分发任务；内部使用（internal）仅内部使用。被授权方仅支持城市运营、城市代理（ID 填城市 ID）与商户（ID 填商户 ID），不支持授权给平台。撤回授权幂等：未发布任务将级联撤回（withdrawn），已发布任务保持已发布并在发布结果中记录 license_revoked，内容立即移出内容池。"
          />
          <CapabilityNotice
            error={licensesQuery.error}
            onRetry={() => void licensesQuery.refetch()}
            notImplementedTitle="内容授权接口尚未接入"
            notImplementedDescription="GET /v1/content-licenses 未就绪时仅展示空表与提示。"
          />
          <Table<AdminContentLicense>
            rowKey="id"
            data-testid="content-licenses-table"
            loading={licensesQuery.isLoading}
            columns={licenseColumns}
            dataSource={licensesQuery.data?.items ?? []}
            locale={{ emptyText: '暂无内容授权记录' }}
            pagination={{
              current: licensesQuery.data?.page ?? licensePage,
              pageSize: licensesQuery.data?.page_size ?? licensePageSize,
              total: licensesQuery.data?.total ?? 0,
              showSizeChanger: true,
              showTotal: (total) => `共 ${total} 条`,
              onChange: (nextPage, nextPageSize) => {
                setLicensePage(nextPageSize === licensePageSize ? nextPage : 1);
                setLicensePageSize(nextPageSize);
              },
            }}
          />
        </Space>
      </Card>

      <Card
        title="城市内容池"
        data-testid="content-pool-panel"
        extra={<Button onClick={() => void poolQuery.refetch()}>刷新</Button>}
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="内容池口径"
            description="内容池仅包含审核通过、未删除、且在有效期内获得城市内容池（city_pool）有效授权的内容。撤回城市内容池授权后内容立即移出内容池。可按城市 ID 过滤。"
          />
          <Space wrap size="middle">
            <Input
              aria-label="城市 ID 筛选"
              style={{ width: 260 }}
              placeholder="按城市 ID 过滤（可选）"
              value={cityFilter}
              onChange={(event) => {
                setCityFilter(event.target.value);
                setPoolPage(1);
              }}
            />
          </Space>
          <CapabilityNotice
            error={poolQuery.error}
            onRetry={() => void poolQuery.refetch()}
            notImplementedTitle="内容池接口尚未接入"
            notImplementedDescription="GET /v1/content-pool 未就绪时仅展示空表与提示。"
          />
          <Table<AdminContentPost>
            rowKey="id"
            data-testid="content-pool-table"
            loading={poolQuery.isLoading}
            columns={poolColumns}
            dataSource={poolQuery.data?.items ?? []}
            locale={{ emptyText: '暂无进入内容池的内容' }}
            pagination={{
              current: poolQuery.data?.page ?? poolPage,
              pageSize: poolQuery.data?.page_size ?? poolPageSize,
              total: poolQuery.data?.total ?? 0,
              showSizeChanger: true,
              showTotal: (total) => `共 ${total} 条`,
              onChange: (nextPage, nextPageSize) => {
                setPoolPage(nextPageSize === poolPageSize ? nextPage : 1);
                setPoolPageSize(nextPageSize);
              },
            }}
          />
        </Space>
      </Card>

      {modal?.kind === 'create' ? (
        <Modal
          open
          title="新增内容授权"
          okText="确认授权"
          cancelText="取消"
          confirmLoading={submitting}
          destroyOnHidden
          onOk={() => void handleSubmit().catch(() => undefined)}
          onCancel={closeModal}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {modalError ? <CapabilityNotice error={modalError} /> : null}
            <Form<LicenseFormValues> form={form} layout="vertical" name="contentLicenseForm">
              <Form.Item
                label="内容 ID"
                name="content_id"
                rules={[{ required: true, message: '请填写内容 ID' }]}
              >
                <Input placeholder="已审核通过的内容 ID" />
              </Form.Item>
              <Form.Item
                label="被授权方类型"
                name="licensee_type"
                rules={[{ required: true, message: '请选择被授权方类型' }]}
              >
                <Select options={LICENSEE_TYPE_OPTIONS} />
              </Form.Item>
              <Form.Item
                label="被授权方 ID"
                name="licensee_id"
                extra="城市运营/城市代理填写城市 ID；商户填写商户 ID"
                rules={[{ required: true, message: '请填写被授权方 ID' }]}
              >
                <Input placeholder="被授权城市或商户 ID" />
              </Form.Item>
              <Form.Item
                label="授权范围"
                name="scope"
                rules={[{ required: true, message: '请选择授权范围' }]}
              >
                <Select options={LICENSE_SCOPE_OPTIONS} />
              </Form.Item>
              <Form.Item
                label="过期时间（可选）"
                name="expires_at"
                extra="留空表示长期有效；填写时须晚于当前时间"
              >
                <Input type="datetime-local" />
              </Form.Item>
            </Form>
          </Space>
        </Modal>
      ) : null}

      {modal?.kind === 'revoke' ? (
        <Modal
          open
          title={`撤回内容授权 · ${modal.record.id}`}
          okText="确认撤回"
          okButtonProps={{ danger: true }}
          cancelText="取消"
          confirmLoading={submitting}
          destroyOnHidden
          onOk={() => void handleRevoke()}
          onCancel={closeModal}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {modalError ? <CapabilityNotice error={modalError} /> : null}
            <Alert
              type="warning"
              showIcon
              message="撤回授权的影响"
              description="未发布的分发任务将级联撤回（withdrawn）；已发布任务保持已发布，并在发布结果中追加 license_revoked 通知；对应内容立即移出内容池。撤回操作幂等。"
            />
            <Typography.Text type="secondary">
              内容：{modal.record.content_id} · 被授权方：
              {LICENSEE_TYPE_LABELS[modal.record.licensee_type] ?? modal.record.licensee_type} /{' '}
              {modal.record.licensee_id} · 范围：
              {LICENSE_SCOPE_LABELS[modal.record.scope] ?? modal.record.scope}
            </Typography.Text>
          </Space>
        </Modal>
      ) : null}
    </Space>
  );
}
