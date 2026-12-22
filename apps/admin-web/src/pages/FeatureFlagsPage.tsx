// 功能开关：列表、按作用域编辑、切换（确认 + 原因）、killed 紧急关闭、版本历史与回滚、试点白名单。
// 所有写操作均为敏感操作：二次确认、原因必填（回滚/关闭/切换），并展示统一错误码提示与结果反馈。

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
import ApiErrorAlert from '@/components/ApiErrorAlert';
import { JsonInline } from '@/components/JsonBlock';
import {
  addPilotWhitelist,
  killFeatureFlag,
  listCities,
  listFeatureFlagHistory,
  listFeatureFlags,
  listMerchants,
  listPilotWhitelist,
  putFeatureFlag,
  removePilotWhitelist,
  rollbackFeatureFlag,
  type AdminFeatureFlag,
  type AdminPilotWhitelistEntry,
  type FeatureFlagHistory,
} from '@/lib/api';
import { FLAG_ACTION_COLORS, FLAG_ACTION_LABELS, flagScopeText, formatDateTime, formatDateTimeLocalInputToIso, formatJson } from '@/lib/format';
import { FLAG_SCOPE_OPTIONS, FEATURE_FLAGS, FEATURE_KEYS, PILOT_SCOPE_OPTIONS, featureFlagLabel } from '@/lib/featureFlags';

interface ScopeFilterValues {
  scope_type?: string;
  scope_id?: string;
}

interface UpsertFlagValues {
  feature_key: string;
  scope_type: 'global' | 'city' | 'merchant';
  scope_id?: string;
  enabled: boolean;
  value_json?: string;
  reason?: string;
}

interface ReasonValues {
  reason: string;
}

interface WhitelistValues {
  scope_type: 'city' | 'merchant' | 'user';
  scope_id: string;
  note?: string;
  expires_at?: string;
}

type FlagModal =
  | { type: 'toggle'; flag: AdminFeatureFlag }
  | { type: 'edit'; flag?: AdminFeatureFlag }
  | { type: 'kill'; flag: AdminFeatureFlag }
  | { type: 'rollback'; entry: FeatureFlagHistory };

function isGlobalScope(scopeType?: string): boolean {
  return scopeType === 'global' || scopeType === 'platform';
}

function flagSuffix(flag: AdminFeatureFlag): string {
  if (isGlobalScope(flag.scope_type)) return flag.feature_key;
  return `${flag.feature_key}-${flag.scope_type}-${flag.scope_id ?? ''}`;
}

function parseValueJson(raw?: string): Record<string, unknown> | undefined {
  const text = (raw ?? '').trim();
  if (!text) return undefined;
  const parsed: unknown = JSON.parse(text);
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
    throw new Error('扩展配置必须是 JSON 对象（如 {"limit":10}）');
  }
  return parsed as Record<string, unknown>;
}

export default function FeatureFlagsPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [scopeForm] = Form.useForm<ScopeFilterValues>();
  const [upsertForm] = Form.useForm<UpsertFlagValues>();
  const [reasonForm] = Form.useForm<ReasonValues>();
  const [whitelistForm] = Form.useForm<WhitelistValues>();
  const [scopeFilter, setScopeFilter] = useState<ScopeFilterValues>({});
  const [historyKey, setHistoryKey] = useState<string | undefined>(undefined);
  const [historyPage, setHistoryPage] = useState(1);
  const [historyPageSize, setHistoryPageSize] = useState(10);
  const [flagModal, setFlagModal] = useState<FlagModal | null>(null);
  const [flagModalError, setFlagModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);
  const [killNotice, setKillNotice] = useState<string | undefined>(undefined);
  const [whitelistPage, setWhitelistPage] = useState(1);
  const [whitelistPageSize, setWhitelistPageSize] = useState(10);
  const [whitelistScope, setWhitelistScope] = useState<string | undefined>(undefined);
  const [whitelistModalOpen, setWhitelistModalOpen] = useState(false);
  const [whitelistModalError, setWhitelistModalError] = useState<unknown>(undefined);
  const [removing, setRemoving] = useState<AdminPilotWhitelistEntry | null>(null);
  const [removeError, setRemoveError] = useState<unknown>(undefined);

  const upsertScope = Form.useWatch('scope_type', upsertForm);
  const whitelistScopeType = Form.useWatch('scope_type', whitelistForm);

  const citiesQuery = useQuery({
    queryKey: ['admin', 'cities', 'options'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
  });
  const merchantsQuery = useQuery({
    queryKey: ['admin', 'merchants', 'options'],
    queryFn: () => listMerchants({ page: 1, pageSize: 100 }),
  });
  const flagsQuery = useQuery({
    queryKey: ['admin', 'feature-flags', scopeFilter],
    queryFn: () => listFeatureFlags({ scopeType: scopeFilter.scope_type, scopeId: scopeFilter.scope_id }),
  });
  const historyQuery = useQuery({
    queryKey: ['admin', 'feature-flag-history', historyPage, historyPageSize, scopeFilter, historyKey],
    queryFn: () =>
      listFeatureFlagHistory({
        page: historyPage,
        pageSize: historyPageSize,
        scopeType: scopeFilter.scope_type,
        scopeId: scopeFilter.scope_id,
        featureKey: historyKey,
      }),
  });
  const whitelistQuery = useQuery({
    queryKey: ['admin', 'pilot-whitelist', whitelistPage, whitelistPageSize, whitelistScope],
    queryFn: () => listPilotWhitelist({ page: whitelistPage, pageSize: whitelistPageSize, scopeType: whitelistScope }),
  });

  const cityOptions = (citiesQuery.data?.items ?? []).map((city) => ({
    value: city.id,
    label: `${city.name}（${city.code}）`,
  }));
  const merchantOptions = (merchantsQuery.data?.items ?? []).map((merchant) => ({
    value: merchant.id,
    label: `${merchant.name}（${merchant.id}）`,
  }));

  const closeFlagModal = () => {
    if (submitting) return;
    setFlagModal(null);
    setFlagModalError(undefined);
  };

  const handleFlagModalOk = async () => {
    if (!flagModal) return;
    if (flagModal.type === 'toggle') {
      const values = await reasonForm.validateFields();
      setSubmitting(true);
      setFlagModalError(undefined);
      try {
        const flag = flagModal.flag;
        await putFeatureFlag({
          feature_key: flag.feature_key,
          scope_type: flag.scope_type,
          ...(flag.scope_id ? { scope_id: flag.scope_id } : {}),
          enabled: !flag.enabled,
          ...(flag.value_json ? { value_json: flag.value_json } : {}),
          reason: values.reason.trim(),
        });
        message.success(`功能开关「${flag.feature_key}」已${flag.enabled ? '关闭' : '开启'}`);
        setSubmitting(false);
        setFlagModal(null);
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flags'] }),
          queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flag-history'] }),
        ]);
      } catch (error) {
        setSubmitting(false);
        setFlagModalError(error);
      }
      return;
    }
    if (flagModal.type === 'kill') {
      const values = await reasonForm.validateFields();
      setSubmitting(true);
      setFlagModalError(undefined);
      try {
        await killFeatureFlag(flagModal.flag.feature_key, values.reason.trim());
        setKillNotice(`已紧急关闭 ${flagModal.flag.feature_key}（平台级 killed 标记，优先级最高）`);
        message.success(`已进入紧急关闭状态：${flagModal.flag.feature_key}`);
        setSubmitting(false);
        setFlagModal(null);
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flags'] }),
          queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flag-history'] }),
        ]);
      } catch (error) {
        setSubmitting(false);
        setFlagModalError(error);
      }
      return;
    }
    if (flagModal.type === 'rollback') {
      const values = await reasonForm.validateFields();
      setSubmitting(true);
      setFlagModalError(undefined);
      try {
        const flagId = flagModal.entry.feature_flag_id;
        if (!flagId) throw new Error('该历史记录缺少功能开关 ID，无法回滚');
        const updated = await rollbackFeatureFlag(flagId, flagModal.entry.version, values.reason.trim());
        message.success(`已回滚功能开关「${updated.feature_key}」，生成新版本 v${updated.version}`);
        setSubmitting(false);
        setFlagModal(null);
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flags'] }),
          queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flag-history'] }),
        ]);
      } catch (error) {
        setSubmitting(false);
        setFlagModalError(error);
      }
      return;
    }
    // edit / create
    const values = await upsertForm.validateFields();
    setSubmitting(true);
    setFlagModalError(undefined);
    try {
      let valueJson: Record<string, unknown> | undefined;
      try {
        valueJson = parseValueJson(values.value_json);
      } catch (parseError) {
        const parseMessage = parseError instanceof Error ? parseError.message : '扩展配置不是合法 JSON';
        upsertForm.setFields([{ name: 'value_json', errors: [parseMessage] }]);
        setSubmitting(false);
        return;
      }
      const scopeType = values.scope_type;
      const scopeId = scopeType === 'global' ? '' : (values.scope_id ?? '').trim();
      const saved = await putFeatureFlag({
        feature_key: values.feature_key as AdminFeatureFlag['feature_key'],
        scope_type: scopeType,
        ...(scopeId ? { scope_id: scopeId } : {}),
        enabled: values.enabled,
        ...(valueJson ? { value_json: valueJson } : {}),
        ...(values.reason?.trim() ? { reason: values.reason.trim() } : {}),
      });
      message.success(`功能开关已保存（v${saved.version}）`);
      setSubmitting(false);
      setFlagModal(null);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flags'] }),
        queryClient.invalidateQueries({ queryKey: ['admin', 'feature-flag-history'] }),
      ]);
    } catch (error) {
      setSubmitting(false);
      setFlagModalError(error);
    }
  };

  useEffect(() => {
    if (!flagModal) return;
    if (flagModal.type === 'edit') {
      upsertForm.resetFields();
      if (flagModal.flag) {
        const flag = flagModal.flag;
        upsertForm.setFieldsValue({
          feature_key: flag.feature_key,
          scope_type: isGlobalScope(flag.scope_type) ? 'global' : (flag.scope_type as 'city' | 'merchant'),
          scope_id: flag.scope_id ?? undefined,
          enabled: flag.enabled,
          value_json: flag.value_json ? formatJson(flag.value_json) : undefined,
          reason: undefined,
        });
      } else {
        upsertForm.setFieldsValue({ feature_key: FEATURE_KEYS[0], scope_type: 'global', enabled: true });
      }
    } else {
      reasonForm.resetFields();
    }
  }, [flagModal, upsertForm, reasonForm]);

  useEffect(() => {
    if (!whitelistModalOpen) return;
    whitelistForm.resetFields();
    whitelistForm.setFieldsValue({ scope_type: 'merchant' });
  }, [whitelistModalOpen, whitelistForm]);

  const openCreateFlag = () => {
    setFlagModalError(undefined);
    setFlagModal({ type: 'edit' });
  };

  const openEditFlag = (flag: AdminFeatureFlag) => {
    setFlagModalError(undefined);
    setFlagModal({ type: 'edit', flag });
  };

  const openSimpleModal = (next: Exclude<FlagModal, { type: 'edit' }>) => {
    setFlagModalError(undefined);
    setFlagModal(next);
  };

  const openWhitelistModal = () => {
    setWhitelistModalError(undefined);
    setWhitelistModalOpen(true);
  };

  const handleAddWhitelist = async () => {
    const values = await whitelistForm.validateFields();
    setSubmitting(true);
    setWhitelistModalError(undefined);
    try {
      await addPilotWhitelist({
        scope_type: values.scope_type,
        scope_id: values.scope_id.trim(),
        ...(values.note?.trim() ? { note: values.note.trim() } : {}),
        ...(formatDateTimeLocalInputToIso(values.expires_at)
          ? { expires_at: formatDateTimeLocalInputToIso(values.expires_at) }
          : {}),
      });
      message.success('白名单条目已保存');
      setSubmitting(false);
      setWhitelistModalOpen(false);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'pilot-whitelist'] });
    } catch (error) {
      setSubmitting(false);
      setWhitelistModalError(error);
    }
  };

  const handleRemoveWhitelist = async () => {
    if (!removing) return;
    setSubmitting(true);
    setRemoveError(undefined);
    try {
      await removePilotWhitelist(removing.scope_type, removing.scope_id);
      message.success('白名单条目已移除');
      setSubmitting(false);
      setRemoving(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'pilot-whitelist'] });
    } catch (error) {
      setSubmitting(false);
      setRemoveError(error);
    }
  };

  const flagColumns: TableProps<AdminFeatureFlag>['columns'] = [
    {
      title: '开关键',
      dataIndex: 'feature_key',
      key: 'feature_key',
      render: (key: string, flag) => (
        <Space direction="vertical" size={0}>
          <span data-testid={`flag-row-${flagSuffix(flag)}`}>
            <Typography.Text code>{key}</Typography.Text>
          </span>
          <Typography.Text type="secondary">{featureFlagLabel(key)}</Typography.Text>
        </Space>
      ),
    },
    {
      title: '作用域',
      key: 'scope',
      render: (_, flag) => flagScopeText(flag.scope_type, flag.scope_id),
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      key: 'enabled',
      render: (enabled: boolean) => <Tag color={enabled ? 'green' : 'default'}>{enabled ? '已开启' : '已关闭'}</Tag>,
    },
    {
      title: '版本',
      dataIndex: 'version',
      key: 'version',
      render: (version: number) => <Tag>v{version}</Tag>,
    },
    {
      title: '扩展配置',
      dataIndex: 'value_json',
      key: 'value_json',
      render: (value: unknown) => <JsonInline value={value} />,
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      key: 'updated_at',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '操作',
      key: 'actions',
      width: 300,
      render: (_, flag) => {
        const suffix = flagSuffix(flag);
        return (
          <Space size="small" wrap>
            <Button
              size="small"
              data-testid={`flag-toggle-${suffix}`}
              onClick={() => openSimpleModal({ type: 'toggle', flag })}
            >
              {flag.enabled ? '关闭' : '开启'}
            </Button>
            <Button
              size="small"
              data-testid={`flag-edit-${suffix}`}
              onClick={() => openEditFlag(flag)}
            >
              编辑
            </Button>
            <Button
              danger
              size="small"
              data-testid={`flag-kill-${suffix}`}
              onClick={() => openSimpleModal({ type: 'kill', flag })}
            >
              紧急关闭
            </Button>
          </Space>
        );
      },
    },
  ];

  const historyColumns: TableProps<FeatureFlagHistory>['columns'] = [
    { title: '时间', dataIndex: 'created_at', key: 'created_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '开关键',
      dataIndex: 'feature_key',
      key: 'feature_key',
      render: (value: string) => <Typography.Text code>{value}</Typography.Text>,
    },
    {
      title: '作用域',
      key: 'scope',
      render: (_, entry) => flagScopeText(entry.scope_type, entry.scope_id),
    },
    {
      title: '动作',
      dataIndex: 'action',
      key: 'action',
      render: (action: string) => (
        <Tag color={FLAG_ACTION_COLORS[action] ?? 'default'}>{FLAG_ACTION_LABELS[action] ?? action}</Tag>
      ),
    },
    { title: '版本', dataIndex: 'version', key: 'version', render: (version: number) => `v${version}` },
    { title: '变更前', dataIndex: 'old_value', key: 'old_value', render: (value: unknown) => <JsonInline value={value} /> },
    { title: '变更后', dataIndex: 'new_value', key: 'new_value', render: (value: unknown) => <JsonInline value={value} /> },
    { title: '操作人', dataIndex: 'changed_by', key: 'changed_by', render: (value?: string) => value || '-' },
    { title: '原因', dataIndex: 'reason', key: 'reason', render: (value?: string) => value || '-' },
    {
      title: '操作',
      key: 'actions',
      render: (_, entry) => {
        const canRollback = Boolean(
          entry.feature_flag_id && entry.old_value !== undefined && entry.old_value !== null,
        );
        return (
          <Button
            size="small"
            disabled={!canRollback}
            onClick={() => openSimpleModal({ type: 'rollback', entry })}
          >
            回滚
          </Button>
        );
      },
    },
  ];

  const whitelistColumns: TableProps<AdminPilotWhitelistEntry>['columns'] = [
    {
      title: '范围类型',
      dataIndex: 'scope_type',
      key: 'scope_type',
      render: (value: string) => <Tag color="blue">{value}</Tag>,
    },
    { title: '范围 ID', dataIndex: 'scope_id', key: 'scope_id', render: (value: string) => <Typography.Text code>{value}</Typography.Text> },
    { title: '备注', dataIndex: 'note', key: 'note', render: (value?: string) => value || '-' },
    {
      title: '状态',
      dataIndex: 'enabled',
      key: 'enabled',
      render: (enabled: boolean) => <Tag color={enabled ? 'green' : 'default'}>{enabled ? '启用中' : '已停用'}</Tag>,
    },
    { title: '过期时间', dataIndex: 'expires_at', key: 'expires_at', render: (value?: string) => (value ? formatDateTime(value) : '长期') },
    { title: '添加人', dataIndex: 'added_by', key: 'added_by', render: (value?: string) => value || '-' },
    { title: '创建时间', dataIndex: 'created_at', key: 'created_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '操作',
      key: 'actions',
      render: (_, entry) => (
        <Button
          danger
          size="small"
          onClick={() => {
            setRemoveError(undefined);
            setRemoving(entry);
          }}
        >
          移除
        </Button>
      ),
    },
  ];

  const modalTitles: Record<FlagModal['type'], string> = {
    toggle: '切换功能开关',
    edit: '编辑功能开关',
    kill: '紧急关闭功能开关',
    rollback: '回滚功能开关',
  };
  const modalOkText =
    flagModal?.type === 'toggle'
      ? '确认'
      : flagModal?.type === 'edit'
        ? '确认保存'
        : flagModal?.type === 'kill'
          ? '确认关闭'
          : '确认回滚';

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      {killNotice ? (
        <Alert
          type="warning"
          showIcon
          closable
          onClose={() => setKillNotice(undefined)}
          message={killNotice}
          description="紧急关闭后，受该开关控制的接口将统一返回错误码 FEATURE_DISABLED；可在版本历史中回滚或重新开启恢复。"
          data-testid="flag-kill-result"
        />
      ) : null}

      <Card
        title="功能开关"
        extra={
          <Button type="primary" onClick={openCreateFlag}>
            新增 / 编辑开关
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            开关按“商户 &gt; 城市 &gt; 平台（global）”覆盖解析，killed 紧急关闭优先级最高；每次变更生成新版本并写入历史与审计日志。
          </Typography.Paragraph>
          <Form<ScopeFilterValues>
            name="flagFilter"
            form={scopeForm}
            layout="inline"
            onFinish={(values) => {
              setHistoryPage(1);
              setScopeFilter({
                scope_type: values.scope_type,
                scope_id: values.scope_type && values.scope_type !== 'global' ? values.scope_id?.trim() || undefined : undefined,
              });
            }}
          >
            <Form.Item name="scope_type" label="作用域类型">
              <Select allowClear placeholder="全部作用域" style={{ width: 220 }} options={FLAG_SCOPE_OPTIONS} />
            </Form.Item>
            <Form.Item name="scope_id" label="作用域 ID">
              <Input placeholder="城市/商户 ID（global 留空）" allowClear style={{ width: 240 }} />
            </Form.Item>
            <Form.Item>
              <Space>
                <Button type="primary" htmlType="submit">
                  筛选
                </Button>
                <Button
                  onClick={() => {
                    scopeForm.resetFields();
                    setScopeFilter({});
                    setHistoryPage(1);
                  }}
                >
                  重置
                </Button>
              </Space>
            </Form.Item>
          </Form>
          {flagsQuery.isError ? <ApiErrorAlert error={flagsQuery.error} onRetry={() => void flagsQuery.refetch()} /> : null}
          <Table<AdminFeatureFlag>
            rowKey="id"
            loading={flagsQuery.isLoading}
            columns={flagColumns}
            dataSource={flagsQuery.data ?? []}
            pagination={false}
            locale={{ emptyText: '暂无功能开关配置，可新增或通过生产种子初始化首期开关' }}
          />
        </Space>
      </Card>

      <Card title="版本历史与回滚" data-testid="flag-version-history">
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Space wrap>
            <Select
              allowClear
              placeholder="按开关键筛选历史"
              style={{ width: 280 }}
              value={historyKey}
              onChange={(value?: string) => {
                setHistoryKey(value);
                setHistoryPage(1);
              }}
              options={FEATURE_FLAGS.map((item) => ({ value: item.key, label: `${item.key}（${item.label}）` }))}
            />
          </Space>
          {historyQuery.isError ? <ApiErrorAlert error={historyQuery.error} onRetry={() => void historyQuery.refetch()} /> : null}
          <Table<FeatureFlagHistory>
            rowKey="id"
            loading={historyQuery.isLoading}
            columns={historyColumns}
            dataSource={historyQuery.data?.items ?? []}
            pagination={{
              current: historyQuery.data?.page ?? historyPage,
              pageSize: historyQuery.data?.page_size ?? historyPageSize,
              total: historyQuery.data?.total ?? 0,
              showSizeChanger: true,
              showTotal: (total) => `共 ${total} 条`,
              onChange: (nextPage, nextPageSize) => {
                setHistoryPage(nextPageSize === historyPageSize ? nextPage : 1);
                setHistoryPageSize(nextPageSize);
              },
            }}
          />
        </Space>
      </Card>

      <Card
        title="试点白名单（pilot_whitelist）"
        extra={
          <Button type="primary" onClick={openWhitelistModal}>
            添加白名单
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            当 pilot.whitelist_only 开启时，仅白名单范围（城市 / 商户 / 用户）可进入试点；移除后立即失效。
          </Typography.Paragraph>
          <Space>
            <Select
              allowClear
              placeholder="按范围类型筛选"
              style={{ width: 200 }}
              value={whitelistScope}
              onChange={(value?: string) => {
                setWhitelistScope(value);
                setWhitelistPage(1);
              }}
              options={PILOT_SCOPE_OPTIONS}
            />
          </Space>
          {whitelistQuery.isError ? <ApiErrorAlert error={whitelistQuery.error} onRetry={() => void whitelistQuery.refetch()} /> : null}
          <Table<AdminPilotWhitelistEntry>
            rowKey="id"
            loading={whitelistQuery.isLoading}
            columns={whitelistColumns}
            dataSource={whitelistQuery.data?.items ?? []}
            pagination={{
              current: whitelistQuery.data?.page ?? whitelistPage,
              pageSize: whitelistQuery.data?.page_size ?? whitelistPageSize,
              total: whitelistQuery.data?.total ?? 0,
              showSizeChanger: true,
              showTotal: (total) => `共 ${total} 条`,
              onChange: (nextPage, nextPageSize) => {
                setWhitelistPage(nextPageSize === whitelistPageSize ? nextPage : 1);
                setWhitelistPageSize(nextPageSize);
              },
            }}
          />
        </Space>
      </Card>

      {/* 功能开关操作确认 / 编辑弹窗 */}
      <Modal
        open={flagModal !== null}
        title={flagModal ? modalTitles[flagModal.type] : ''}
        okText={modalOkText}
        okButtonProps={flagModal?.type === 'kill' ? { danger: true } : undefined}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void handleFlagModalOk().catch(() => undefined)}
        onCancel={closeFlagModal}
        width={flagModal?.type === 'edit' ? 640 : 520}
        destroyOnHidden
      >
        {flagModal ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            {flagModalError ? <ApiErrorAlert error={flagModalError} /> : null}

            {flagModal.type === 'toggle' ? (
              <>
                <Alert
                  type="info"
                  showIcon
                  message={`将${flagModal.flag.enabled ? '关闭' : '开启'}「${flagModal.flag.feature_key}」（${flagScopeText(flagModal.flag.scope_type, flagModal.flag.scope_id)}，当前 v${flagModal.flag.version}）`}
                />
                <Form form={reasonForm} name="flagReason" layout="vertical">
                  <Form.Item
                    label="原因"
                    name="reason"
                    rules={[{ required: true, message: '请输入变更原因' }, { max: 255, message: '最多 255 个字符' }]}
                  >
                    <Input.TextArea rows={3} placeholder="变更原因（必填，写入历史与审计）" />
                  </Form.Item>
                </Form>
              </>
            ) : null}

            {flagModal.type === 'kill' ? (
              <>
                <Alert
                  type="warning"
                  showIcon
                  message={`紧急关闭将立即对功能「${flagModal.flag.feature_key}」生效（平台级 killed 标记，优先级高于所有作用域配置）。`}
                />
                <Form form={reasonForm} name="flagReason" layout="vertical">
                  <Form.Item
                    label="原因"
                    name="reason"
                    rules={[{ required: true, message: '请输入紧急关闭原因' }, { max: 255, message: '最多 255 个字符' }]}
                  >
                    <Input.TextArea rows={3} placeholder="紧急关闭原因（必填，写入历史与审计）" />
                  </Form.Item>
                </Form>
              </>
            ) : null}

            {flagModal.type === 'rollback' ? (
              <>
                <Alert
                  type="warning"
                  showIcon
                  message={`将把「${flagModal.entry.feature_key}」回滚到版本 v${flagModal.entry.version} 的变更前状态（生成新版本，不修改历史记录）。`}
                />
                <Form form={reasonForm} name="flagReason" layout="vertical">
                  <Form.Item
                    label="原因"
                    name="reason"
                    rules={[{ required: true, message: '请输入回滚原因' }, { max: 255, message: '最多 255 个字符' }]}
                  >
                    <Input.TextArea rows={3} placeholder="回滚原因（必填，写入历史与审计）" />
                  </Form.Item>
                </Form>
              </>
            ) : null}

            {flagModal.type === 'edit' ? (
              <Form<UpsertFlagValues> form={upsertForm} name="flagUpsert" layout="vertical">
                <Form.Item label="开关键" name="feature_key" rules={[{ required: true, message: '请选择开关键' }]}>
                  <Select
                    showSearch
                    optionFilterProp="label"
                    disabled={Boolean(flagModal.flag)}
                    options={FEATURE_FLAGS.map((item) => ({ value: item.key, label: `${item.key} · ${item.label}` }))}
                  />
                </Form.Item>
                <Form.Item label="作用域类型" name="scope_type" rules={[{ required: true, message: '请选择作用域类型' }]}>
                  <Select disabled={Boolean(flagModal.flag)} options={FLAG_SCOPE_OPTIONS} />
                </Form.Item>
                {upsertScope && upsertScope !== 'global' ? (
                  <Form.Item label="作用域 ID" name="scope_id" rules={[{ required: true, message: '请选择作用域对象' }]}>
                    <Select
                      showSearch
                      optionFilterProp="label"
                      disabled={Boolean(flagModal.flag)}
                      placeholder={upsertScope === 'city' ? '请选择城市' : '请选择商户'}
                      options={upsertScope === 'city' ? cityOptions : merchantOptions}
                      loading={upsertScope === 'city' ? citiesQuery.isLoading : merchantsQuery.isLoading}
                    />
                  </Form.Item>
                ) : null}
                <Form.Item label="启用" name="enabled" rules={[{ required: true, message: '请选择启用状态' }]}>
                  <Select
                    options={[
                      { value: true, label: '开启（enabled=true）' },
                      { value: false, label: '关闭（enabled=false）' },
                    ]}
                  />
                </Form.Item>
                <Form.Item label="扩展配置（JSON 对象，可选）" name="value_json">
                  <Input.TextArea rows={3} placeholder='例如 {"limit":10}' />
                </Form.Item>
                <Form.Item label="变更原因" name="reason" rules={[{ max: 255, message: '最多 255 个字符' }]}>
                  <Input.TextArea rows={2} placeholder="变更原因（写入历史与审计）" />
                </Form.Item>
              </Form>
            ) : null}
          </Space>
        ) : null}
      </Modal>

      {/* 添加白名单弹窗 */}
      <Modal
        open={whitelistModalOpen}
        title="添加试点白名单"
        okText="确认添加"
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void handleAddWhitelist().catch(() => undefined)}
        onCancel={() => {
          if (!submitting) setWhitelistModalOpen(false);
        }}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {whitelistModalError ? <ApiErrorAlert error={whitelistModalError} /> : null}
          <Form<WhitelistValues> form={whitelistForm} name="pilotWhitelist" layout="vertical">
            <Form.Item label="范围类型" name="scope_type" rules={[{ required: true, message: '请选择范围类型' }]}>
              <Select options={PILOT_SCOPE_OPTIONS} />
            </Form.Item>
            <Form.Item label="范围 ID" name="scope_id" rules={[{ required: true, message: '请输入范围 ID' }, { max: 26, message: '最多 26 个字符' }]}>
              {whitelistScopeType === 'city' || whitelistScopeType === 'merchant' ? (
                <Select
                  showSearch
                  optionFilterProp="label"
                  placeholder={whitelistScopeType === 'city' ? '请选择城市' : '请选择商户'}
                  options={whitelistScopeType === 'city' ? cityOptions : merchantOptions}
                  loading={whitelistScopeType === 'city' ? citiesQuery.isLoading : merchantsQuery.isLoading}
                />
              ) : (
                <Input placeholder="请输入用户 ID" maxLength={26} />
              )}
            </Form.Item>
            <Form.Item label="备注" name="note" rules={[{ max: 255, message: '最多 255 个字符' }]}>
              <Input.TextArea rows={2} placeholder="备注（可选）" />
            </Form.Item>
            <Form.Item label="过期时间（可选）" name="expires_at">
              <Input type="datetime-local" />
            </Form.Item>
          </Form>
        </Space>
      </Modal>

      {/* 移除白名单确认 */}
      <Modal
        open={removing !== null}
        title="确认移除白名单"
        okText="确认移除"
        okButtonProps={{ danger: true }}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void handleRemoveWhitelist()}
        onCancel={() => {
          if (!submitting) {
            setRemoving(null);
            setRemoveError(undefined);
          }
        }}
        destroyOnHidden
      >
        {removing ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text>
              将移除白名单 <Typography.Text code>{removing.scope_type}:{removing.scope_id}</Typography.Text>，移除后立即生效。
            </Typography.Text>
            {removeError ? <ApiErrorAlert error={removeError} /> : null}
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
