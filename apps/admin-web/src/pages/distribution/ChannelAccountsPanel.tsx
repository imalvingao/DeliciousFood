// 渠道账号矩阵（T19）：账号列表与绑定状态、登记/编辑/撤回授权。
// 仅展示脱敏凭据占位信息：接口 DTO 不返回 credential_ref 或令牌明文，页面也不渲染任何凭证字段。
// channel.external=false 时按开关提示并只读展示（禁用登记、编辑与撤回操作）。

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
  createChannelAccount,
  listChannelAccounts,
  listChannels,
  revokeChannelAccount,
  updateChannelAccount,
  type AdminChannelAccount,
} from '@/lib/api';
import {
  CHANNEL_ACCOUNT_AUTH_LABELS,
  CHANNEL_ACCOUNT_STATUS_COLORS,
  CHANNEL_ACCOUNT_STATUS_LABELS,
  CHANNEL_NAME_LABELS,
  CHANNEL_OWNER_TYPE_LABELS,
  externalChannelsDisabled,
} from '@/lib/adminDomain';
import { formatDateTime, formatDateTimeLocalInputToIso } from '@/lib/format';

const OWNER_TYPE_OPTIONS = [
  { value: 'platform', label: '平台（platform）' },
  { value: 'merchant', label: '商户（merchant）' },
  { value: 'city_operator', label: '城市运营（city_operator）' },
  { value: 'city_agent', label: '城市代理（city_agent）' },
];

interface AccountFormValues {
  channel_code?: string;
  owner_type?: string;
  owner_id?: string;
  display_name?: string;
  external_account_id?: string;
  access_token_ref?: string;
  refresh_token_ref?: string;
  expires_at?: string;
}

type AccountModal =
  | { kind: 'create' }
  | { kind: 'edit'; record: AdminChannelAccount }
  | { kind: 'revoke'; record: AdminChannelAccount };

export default function ChannelAccountsPanel() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<AccountFormValues>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [ownerTypeFilter, setOwnerTypeFilter] = useState<string | undefined>(undefined);
  const [ownerIdFilter, setOwnerIdFilter] = useState('');
  const [modal, setModal] = useState<AccountModal | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const channelsQuery = useQuery({
    queryKey: ['admin', 'channels'],
    queryFn: listChannels,
    retry: false,
  });
  const accountsQuery = useQuery({
    queryKey: ['admin', 'channel-accounts', page, pageSize, ownerTypeFilter, ownerIdFilter],
    queryFn: () =>
      listChannelAccounts({
        page,
        pageSize,
        ownerType: ownerTypeFilter,
        ownerId: ownerIdFilter.trim() || undefined,
      }),
    retry: false,
  });

  const channels = channelsQuery.data ?? [];
  const externalDisabled = externalChannelsDisabled(channels);

  const channelLabel = (code: string): string => {
    const info = channels.find((item) => item.code === code);
    if (info) return `${info.name}（${code}）`;
    return `${CHANNEL_NAME_LABELS[code] ?? code}（${code}）`;
  };

  useEffect(() => {
    if (!modal) return;
    form.resetFields();
    if (modal.kind === 'edit') {
      const record = modal.record;
      form.setFieldsValue({
        display_name: record.display_name ?? '',
        external_account_id: record.external_account_id ?? '',
        access_token_ref: '',
        refresh_token_ref: '',
        expires_at: '',
      });
    } else if (modal.kind === 'create') {
      form.setFieldsValue({ owner_type: 'platform', owner_id: '' });
    }
  }, [modal, form]);

  const openModal = (next: AccountModal) => {
    setModalError(undefined);
    setModal(next);
  };

  const closeModal = () => {
    if (submitting) return;
    setModal(null);
    setModalError(undefined);
  };

  const handleSubmit = async () => {
    if (!modal || modal.kind === 'revoke') return;
    const values = await form.validateFields();
    setSubmitting(true);
    setModalError(undefined);
    try {
      if (modal.kind === 'create') {
        if (externalDisabled) {
          throw new Error('外部渠道分发开关 channel.external 未开启，渠道账号为只读展示');
        }
        const ownerType = values.owner_type ?? 'platform';
        const expiresAt = formatDateTimeLocalInputToIso(values.expires_at);
        await createChannelAccount({
          channel_code: values.channel_code ?? '',
          owner_type: ownerType as 'platform' | 'merchant' | 'city_agent' | 'city_operator',
          owner_id: ownerType === 'platform' ? '' : (values.owner_id ?? '').trim(),
          display_name: (values.display_name ?? '').trim(),
          external_account_id: (values.external_account_id ?? '').trim() || undefined,
          access_token_ref: (values.access_token_ref ?? '').trim() || undefined,
          refresh_token_ref: (values.refresh_token_ref ?? '').trim() || undefined,
          expires_at: expiresAt,
        });
        message.success('渠道账号已登记（仅保存令牌引用，不保存明文凭证）');
      } else {
        const record = modal.record;
        const patch: {
          display_name?: string;
          external_account_id?: string;
          access_token_ref?: string;
          refresh_token_ref?: string;
          expires_at?: string;
        } = {};
        const displayName = (values.display_name ?? '').trim();
        if (displayName && displayName !== (record.display_name ?? '')) {
          patch.display_name = displayName;
        }
        const externalId = (values.external_account_id ?? '').trim();
        if (externalId !== (record.external_account_id ?? '')) {
          patch.external_account_id = externalId;
        }
        const accessRef = (values.access_token_ref ?? '').trim();
        if (accessRef) patch.access_token_ref = accessRef;
        const refreshRef = (values.refresh_token_ref ?? '').trim();
        if (refreshRef) patch.refresh_token_ref = refreshRef;
        const expiresAt = formatDateTimeLocalInputToIso(values.expires_at);
        if (expiresAt) patch.expires_at = expiresAt;
        await updateChannelAccount(record.id, patch);
        message.success('渠道账号绑定信息已更新');
      }
      setSubmitting(false);
      setModal(null);
      setModalError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'channel-accounts'] });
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
      await revokeChannelAccount(modal.record.id);
      message.success('渠道账号授权已撤回（幂等）');
      setSubmitting(false);
      setModal(null);
      setModalError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'channel-accounts'] });
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const columns: TableProps<AdminChannelAccount>['columns'] = [
    {
      title: '账号',
      key: 'account',
      width: 220,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Typography.Text strong>{record.display_name || '（未命名账号）'}</Typography.Text>
          <Typography.Text code>{record.id}</Typography.Text>
          {record.external_account_id ? (
            <Typography.Text type="secondary">
              渠道侧账号：{record.external_account_id}
            </Typography.Text>
          ) : (
            <Typography.Text type="secondary">渠道侧账号：未登记</Typography.Text>
          )}
        </Space>
      ),
    },
    {
      title: '渠道',
      key: 'channel',
      width: 180,
      render: (_, record) => {
        const info = channels.find((item) => item.code === record.channel_code);
        return (
          <Space direction="vertical" size={2}>
            <span>{channelLabel(record.channel_code)}</span>
            <Tag color={info?.is_external ? 'blue' : 'default'}>
              {info?.is_external ? '外部渠道' : '内部渠道'}
            </Tag>
          </Space>
        );
      },
    },
    {
      title: '归属',
      key: 'owner',
      width: 200,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Tag>{CHANNEL_OWNER_TYPE_LABELS[record.owner_type] ?? record.owner_type}</Tag>
          <Typography.Text type="secondary">
            归属 ID：{record.owner_id || '—'}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '绑定 / 授权状态',
      key: 'status',
      width: 220,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Space size={4} wrap>
            <Tag color={CHANNEL_ACCOUNT_STATUS_COLORS[record.status] ?? 'default'}>
              {CHANNEL_ACCOUNT_STATUS_LABELS[record.status] ?? record.status}
            </Tag>
            {record.auth_status ? (
              <Tag>{CHANNEL_ACCOUNT_AUTH_LABELS[record.auth_status] ?? record.auth_status}</Tag>
            ) : null}
          </Space>
          <Typography.Text type="secondary">
            授权时间：{formatDateTime(record.authorized_at)}
          </Typography.Text>
          {record.revoked_at ? (
            <Typography.Text type="secondary">
              撤回时间：{formatDateTime(record.revoked_at)}
            </Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '凭据（脱敏）',
      key: 'credential',
      width: 210,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Typography.Text data-testid={`account-credential-masked-${record.id}`}>
            令牌引用：••••••（已脱敏）
          </Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            服务端仅存储引用，接口不返回引用值或明文凭证
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 190,
      render: (_, record) => (
        <Space wrap>
          <Button
            size="small"
            data-testid={`account-edit-${record.id}`}
            disabled={externalDisabled}
            title={externalDisabled ? 'channel.external 关闭时为只读展示' : undefined}
            onClick={() => openModal({ kind: 'edit', record })}
          >
            编辑
          </Button>
          <Button
            size="small"
            danger
            data-testid={`account-revoke-${record.id}`}
            disabled={externalDisabled || record.status === 'revoked'}
            title={externalDisabled ? 'channel.external 关闭时为只读展示' : undefined}
            onClick={() => openModal({ kind: 'revoke', record })}
          >
            撤回授权
          </Button>
        </Space>
      ),
    },
  ];

  const channelOptions = channels.map((channel) => ({
    value: channel.code,
    label: `${channel.name}（${channel.code}）${channel.is_external ? ' · 外部渠道' : ' · 内部渠道'}`,
  }));

  return (
    <Card
      title="渠道账号矩阵"
      extra={
        <Space>
          <Button
            type="primary"
            data-testid="account-create-button"
            disabled={externalDisabled}
            title={externalDisabled ? 'channel.external 关闭时为只读展示' : undefined}
            onClick={() => openModal({ kind: 'create' })}
          >
            登记渠道账号
          </Button>
          <Button onClick={() => void accountsQuery.refetch()}>刷新</Button>
        </Space>
      }
      data-testid="channel-accounts-panel"
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Alert
          type="info"
          showIcon
          message="渠道账号与绑定状态"
          description="仅登记渠道侧账号标识与令牌引用（如密钥库路径/环境变量名），禁止填写 access_token、secret、password 等明文凭证。渠道 DTO 不返回凭据引用或明文，列表仅展示脱敏占位；提供访问令牌引用后账号状态变为生效 / 已授权。"
        />

        {externalDisabled ? (
          <Alert
            data-testid="channel-accounts-readonly-notice"
            type="warning"
            showIcon
            message="渠道账号矩阵只读展示（channel.external=false）"
            description="外部渠道分发开关 channel.external 当前关闭：渠道账号仅可查看，登记、编辑与撤回授权入口已禁用。请在“功能开关”开启 channel.external 后恢复操作。"
          />
        ) : null}

        <Space wrap size="middle">
          <Select
            aria-label="账号归属类型筛选"
            style={{ width: 220 }}
            allowClear
            placeholder="全部归属类型"
            value={ownerTypeFilter}
            options={OWNER_TYPE_OPTIONS}
            onChange={(value) => {
              setOwnerTypeFilter(value);
              setPage(1);
            }}
          />
          <Input
            aria-label="账号归属 ID 筛选"
            style={{ width: 240 }}
            placeholder="归属 ID（按需填写）"
            value={ownerIdFilter}
            onChange={(event) => {
              setOwnerIdFilter(event.target.value);
              setPage(1);
            }}
          />
        </Space>

        <CapabilityNotice
          error={accountsQuery.error}
          onRetry={() => void accountsQuery.refetch()}
          notImplementedTitle="渠道账号接口尚未接入"
          notImplementedDescription="GET /v1/channel-accounts 未就绪时仅展示空表与提示，不编造账号或凭据信息。"
        />

        <Table<AdminChannelAccount>
          rowKey="id"
          data-testid="channel-accounts-table"
          loading={accountsQuery.isLoading}
          columns={columns}
          dataSource={accountsQuery.data?.items ?? []}
          locale={{ emptyText: '暂无渠道账号，请先登记并完成授权' }}
          pagination={{
            current: accountsQuery.data?.page ?? page,
            pageSize: accountsQuery.data?.page_size ?? pageSize,
            total: accountsQuery.data?.total ?? 0,
            showSizeChanger: true,
            showTotal: (total) => `共 ${total} 条`,
            onChange: (nextPage, nextPageSize) => {
              setPage(nextPageSize === pageSize ? nextPage : 1);
              setPageSize(nextPageSize);
            },
          }}
        />
      </Space>

      {modal?.kind === 'create' || modal?.kind === 'edit' ? (
        <Modal
          open
          title={modal.kind === 'create' ? '登记渠道账号' : `编辑渠道账号 · ${modal.record.id}`}
          okText={modal.kind === 'create' ? '确认登记' : '保存修改'}
          cancelText="取消"
          confirmLoading={submitting}
          destroyOnHidden
          onOk={() => void handleSubmit().catch(() => undefined)}
          onCancel={closeModal}
        >
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Alert
              type="warning"
              showIcon
              message="禁止填写明文凭证"
              description="令牌字段仅接受密钥库路径、环境变量名等引用（如 vault://channel/douyin/merchant-1/access）；服务端会拒绝 access_token、secret、password 等明文字段，接口响应也不会回传引用值。"
            />
            {modalError ? <CapabilityNotice error={modalError} /> : null}
            <Form<AccountFormValues> form={form} layout="vertical" name="channelAccountForm">
              {modal.kind === 'create' ? (
                <>
                  <Form.Item
                    label="渠道"
                    name="channel_code"
                    rules={[{ required: true, message: '请选择渠道' }]}
                  >
                    <Select
                      placeholder="选择渠道"
                      disabled={externalDisabled}
                      options={channelOptions}
                    />
                  </Form.Item>
                  <Form.Item
                    label="归属类型"
                    name="owner_type"
                    rules={[{ required: true, message: '请选择归属类型' }]}
                  >
                    <Select options={OWNER_TYPE_OPTIONS} />
                  </Form.Item>
                  <Form.Item noStyle shouldUpdate>
                    {({ getFieldValue }) => {
                      const ownerType = getFieldValue('owner_type') as string | undefined;
                      const platformOwner = ownerType === 'platform';
                      return (
                        <Form.Item
                          label="归属 ID"
                          name="owner_id"
                          extra={
                            platformOwner
                              ? '平台账号无需填写，服务端使用当前平台标识'
                              : ownerType === 'merchant'
                                ? '填写商户 ID'
                                : '填写城市 ID'
                          }
                          rules={
                            platformOwner
                              ? []
                              : [{ required: true, message: '请填写归属 ID' }]
                          }
                        >
                          <Input
                            disabled={platformOwner}
                            placeholder={platformOwner ? '平台账号无需填写' : '归属实体 ID'}
                          />
                        </Form.Item>
                      );
                    }}
                  </Form.Item>
                  <Form.Item
                    label="账号显示名"
                    name="display_name"
                    rules={[
                      { required: true, message: '请填写账号显示名' },
                      { max: 100, message: '最多 100 个字符' },
                    ]}
                  >
                    <Input placeholder="例如：夜宵共创抖音官方号" />
                  </Form.Item>
                </>
              ) : (
                <Form.Item
                  label="账号显示名"
                  name="display_name"
                  rules={[
                    { required: true, message: '请填写账号显示名' },
                    { max: 100, message: '最多 100 个字符' },
                  ]}
                >
                  <Input placeholder="账号显示名" />
                </Form.Item>
              )}

              <Form.Item
                label="渠道侧账号 ID（external_account_id，可选）"
                name="external_account_id"
                rules={[{ max: 128, message: '最多 128 个字符' }]}
              >
                <Input placeholder="渠道方账号标识（非凭证）" />
              </Form.Item>

              <Form.Item
                label="访问令牌引用（access_token_ref，仅引用）"
                name="access_token_ref"
                extra={
                  modal.kind === 'edit'
                    ? '留空表示不修改；填写新的令牌引用后账号将更新为生效 / 已授权'
                    : '仅保存引用，禁止填写明文令牌'
                }
                rules={[{ max: 512, message: '最多 512 个字符' }]}
              >
                <Input placeholder="vault://channel/douyin/merchant-id/access" autoComplete="off" />
              </Form.Item>

              <Form.Item
                label="刷新令牌引用（refresh_token_ref，仅引用）"
                name="refresh_token_ref"
                rules={[{ max: 512, message: '最多 512 个字符' }]}
              >
                <Input placeholder="vault://channel/douyin/merchant-id/refresh" autoComplete="off" />
              </Form.Item>

              <Form.Item label="令牌过期时间（expires_at，可选）" name="expires_at">
                <Input type="datetime-local" />
              </Form.Item>
            </Form>
          </Space>
        </Modal>
      ) : null}

      {modal?.kind === 'revoke' ? (
        <Modal
          open
          title={`撤回渠道账号授权 · ${modal.record.id}`}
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
            <Typography.Text>
              撤回后账号状态变为“已撤回”，授权状态变为 revoked；已撤回账号不可用于新的分发任务。撤回操作幂等，可安全重试。
            </Typography.Text>
            <Typography.Text type="secondary">
              账号：{modal.record.display_name || modal.record.id} · 渠道：
              {channelLabel(modal.record.channel_code)}
            </Typography.Text>
          </Space>
        </Modal>
      ) : null}
    </Card>
  );
}
