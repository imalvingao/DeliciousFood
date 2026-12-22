// 用户管理：检索 / 冻结（立即吊销会话）/ 解冻 / 授予角色（敏感操作确认与原因）。

import { useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Form,
  Input,
  Modal,
  Space,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import GrantRoleModal from '@/components/GrantRoleModal';
import { freezeUser, listUsers, unfreezeUser, type AdminUserSummary } from '@/lib/api';
import { formatDateTime } from '@/lib/format';

type UserAction =
  | { type: 'freeze'; user: AdminUserSummary }
  | { type: 'unfreeze'; user: AdminUserSummary }
  | { type: 'grant'; user: AdminUserSummary };

export default function UsersPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [searchForm] = Form.useForm<{ q?: string }>();
  const [freezeForm] = Form.useForm<{ reason: string }>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [q, setQ] = useState<string | undefined>(undefined);
  const [action, setAction] = useState<UserAction | null>(null);
  const [actionError, setActionError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const query = useQuery({
    queryKey: ['admin', 'users', page, pageSize, q],
    queryFn: () => listUsers({ page, pageSize, q }),
  });

  const closeAction = () => {
    if (submitting) return;
    setAction(null);
    setActionError(undefined);
  };

  useEffect(() => {
    if (action?.type === 'freeze') freezeForm.resetFields();
  }, [action, freezeForm]);

  const handleAction = async () => {
    if (!action || action.type === 'grant') return;
    let freezeReason = '';
    if (action.type === 'freeze') {
      try {
        const values = await freezeForm.validateFields();
        freezeReason = values.reason.trim();
      } catch {
        return;
      }
    }
    setSubmitting(true);
    setActionError(undefined);
    try {
      if (action.type === 'freeze') {
        await freezeUser(action.user.id, freezeReason);
        message.success('用户已冻结，其会话已立即失效');
      } else {
        await unfreezeUser(action.user.id);
        message.success('用户已解冻；原会话不会恢复，需重新登录');
      }
      setSubmitting(false);
      setAction(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'users'] });
    } catch (error) {
      setSubmitting(false);
      setActionError(error);
    }
  };

  const openAction = (next: UserAction) => {
    setActionError(undefined);
    setAction(next);
  };

  const columns: TableProps<AdminUserSummary>['columns'] = [
    { title: '用户 ID', dataIndex: 'id', key: 'id', render: (value: string) => <Typography.Text code>{value}</Typography.Text> },
    { title: '昵称', dataIndex: 'nickname', key: 'nickname', render: (value?: string) => value || '-' },
    { title: '手机号（脱敏）', dataIndex: 'phone_masked', key: 'phone_masked', render: (value?: string) => value || '-' },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (status: string) => (
        <Tag color={status === 'active' ? 'green' : 'red'}>{status === 'active' ? '正常' : '已冻结'}</Tag>
      ),
    },
    { title: '创建时间', dataIndex: 'created_at', key: 'created_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '操作',
      key: 'actions',
      render: (_, user) => (
        <Space size="small" wrap>
          <Button size="small" onClick={() => openAction({ type: 'grant', user })}>
            授予角色
          </Button>
          {user.status === 'active' ? (
            <Button danger size="small" onClick={() => openAction({ type: 'freeze', user })}>
              冻结
            </Button>
          ) : (
            <Button size="small" onClick={() => openAction({ type: 'unfreeze', user })}>
              解冻
            </Button>
          )}
        </Space>
      ),
    },
  ];

  const actionTitle =
    action?.type === 'freeze'
      ? '确认冻结用户'
      : action?.type === 'unfreeze'
        ? '确认解冻用户'
        : '授予角色';

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card title="用户管理">
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Form<{ q?: string }>
            name="userFilter"
            form={searchForm}
            layout="inline"
            onFinish={(values) => {
              setPage(1);
              setQ(values.q?.trim() || undefined);
            }}
          >
            <Form.Item name="q" label="关键词">
              <Input placeholder="用户 ID / 昵称 / 手机号" allowClear style={{ width: 260 }} />
            </Form.Item>
            <Form.Item>
              <Space>
                <Button type="primary" htmlType="submit">
                  搜索
                </Button>
                <Button
                  onClick={() => {
                    searchForm.resetFields();
                    setPage(1);
                    setQ(undefined);
                  }}
                >
                  重置
                </Button>
              </Space>
            </Form.Item>
          </Form>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Table<AdminUserSummary>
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
        open={action !== null && action.type !== 'grant'}
        title={actionTitle}
        okText={action?.type === 'freeze' ? '确认冻结' : '确认解冻'}
        okButtonProps={action?.type === 'freeze' ? { danger: true } : undefined}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void handleAction().catch(() => undefined)}
        onCancel={closeAction}
        destroyOnHidden
      >
        {action && action.type !== 'grant' ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text>
              {action.type === 'freeze'
                ? '冻结后该用户所有登录会话将立即失效，且无法再登录，直到解冻。'
                : '解冻后用户恢复为正常状态，但已吊销的会话不会恢复，需要重新登录。'}
              目标用户：<Typography.Text code>{action.user.id}</Typography.Text>
              {action.user.nickname ? `（${action.user.nickname}）` : ''}
            </Typography.Text>
            {actionError ? <ApiErrorAlert error={actionError} /> : null}
            {action.type === 'freeze' ? (
              <Form form={freezeForm} name="userFreeze" layout="vertical">
                <Form.Item
                  label="冻结原因"
                  name="reason"
                  rules={[{ required: true, message: '请输入冻结原因' }, { max: 255, message: '最多 255 个字符' }]}
                >
                  <Input.TextArea rows={3} placeholder="冻结原因（必填，写入审计）" />
                </Form.Item>
              </Form>
            ) : null}
          </Space>
        ) : null}
      </Modal>

      <GrantRoleModal
        open={action?.type === 'grant'}
        fixedUserId={action?.type === 'grant' ? action.user.id : undefined}
        useUserGrantEndpoint
        onCancel={() => setAction(null)}
        onSuccess={() => setAction(null)}
      />
    </Space>
  );
}
