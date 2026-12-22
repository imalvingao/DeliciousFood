// 角色授权：列表筛选 / 授予角色（敏感操作确认）/ 撤销授权（需填写原因）。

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
import GrantRoleModal from '@/components/GrantRoleModal';
import { listRoleGrants, revokeRoleGrant, type AdminRoleGrant } from '@/lib/api';
import { formatDateTime, roleLabel } from '@/lib/format';

interface FilterValues {
  user_id?: string;
  scope_type?: string;
}

const SCOPE_TYPE_LABELS: Record<string, string> = {
  platform: '平台（platform）',
  city: '城市（city）',
  merchant: '商户（merchant）',
};

export default function RoleGrantsPage() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [filterForm] = Form.useForm<FilterValues>();
  const [revokeForm] = Form.useForm<{ reason: string }>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [filters, setFilters] = useState<FilterValues>({});
  const [grantOpen, setGrantOpen] = useState(false);
  const [revoking, setRevoking] = useState<AdminRoleGrant | null>(null);
  const [revokeError, setRevokeError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const query = useQuery({
    queryKey: ['admin', 'role-grants', page, pageSize, filters],
    queryFn: () =>
      listRoleGrants({ page, pageSize, userId: filters.user_id, scopeType: filters.scope_type }),
  });

  useEffect(() => {
    if (revoking) revokeForm.resetFields();
  }, [revoking, revokeForm]);

  const closeRevoke = () => {
    if (submitting) return;
    setRevoking(null);
    setRevokeError(undefined);
  };

  const handleRevoke = async () => {
    if (!revoking) return;
    const values = await revokeForm.validateFields();
    setSubmitting(true);
    setRevokeError(undefined);
    try {
      await revokeRoleGrant(revoking.id, values.reason.trim());
      message.success('角色授权已撤销');
      setSubmitting(false);
      setRevoking(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'role-grants'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'users'] });
    } catch (error) {
      setSubmitting(false);
      setRevokeError(error);
    }
  };

  const columns: TableProps<AdminRoleGrant>['columns'] = [
    { title: '授权 ID', dataIndex: 'id', key: 'id', render: (value: string) => <Typography.Text code>{value}</Typography.Text> },
    { title: '用户 ID', dataIndex: 'user_id', key: 'user_id', render: (value: string) => <Typography.Text code>{value}</Typography.Text> },
    {
      title: '角色',
      dataIndex: 'role',
      key: 'role',
      render: (value: string) => <Tag color="blue">{roleLabel(value)}</Tag>,
    },
    {
      title: '范围',
      key: 'scope',
      render: (_, grant) => (
        <Space direction="vertical" size={0}>
          <span>{SCOPE_TYPE_LABELS[grant.scope_type] ?? grant.scope_type}</span>
          {grant.scope_id ? <Typography.Text code>{grant.scope_id}</Typography.Text> : null}
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (status: string) => (
        <Tag color={status === 'active' ? 'green' : 'default'}>{status === 'active' ? '生效中' : '已撤销'}</Tag>
      ),
    },
    { title: '原因', dataIndex: 'reason', key: 'reason', render: (value?: string) => value || '-' },
    { title: '授予时间', dataIndex: 'created_at', key: 'created_at', render: (value?: string) => formatDateTime(value) },
    {
      title: '操作',
      key: 'actions',
      render: (_, grant) =>
        grant.status === 'active' ? (
          <Button
            danger
            size="small"
            onClick={() => {
              setRevokeError(undefined);
              setRevoking(grant);
            }}
          >
            撤销授权
          </Button>
        ) : (
          <Typography.Text type="secondary">
            已于 {formatDateTime(grant.revoked_at)} 撤销
          </Typography.Text>
        ),
    },
  ];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="角色授权"
        extra={
          <Button type="primary" onClick={() => setGrantOpen(true)}>
            授予角色
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            role_grant 是平台唯一授权事实源；授权与撤销均写入审计日志。
          </Typography.Paragraph>
          <Form<FilterValues>
            name="roleGrantFilter"
            form={filterForm}
            layout="inline"
            onFinish={(values) => {
              setPage(1);
              setFilters({ user_id: values.user_id?.trim() || undefined, scope_type: values.scope_type });
            }}
          >
            <Form.Item name="user_id" label="用户 ID">
              <Input placeholder="按用户 ID 筛选" allowClear style={{ width: 240 }} />
            </Form.Item>
            <Form.Item name="scope_type" label="范围类型">
              <Select
                allowClear
                placeholder="全部范围"
                style={{ width: 180 }}
                options={Object.entries(SCOPE_TYPE_LABELS).map(([value, label]) => ({ value, label }))}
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
          <Table<AdminRoleGrant>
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

      <GrantRoleModal
        open={grantOpen}
        useUserGrantEndpoint={false}
        onCancel={() => setGrantOpen(false)}
        onSuccess={() => setGrantOpen(false)}
      />

      <Modal
        open={revoking !== null}
        title="确认撤销角色授权"
        okText="确认撤销"
        okButtonProps={{ danger: true }}
        cancelText="取消"
        confirmLoading={submitting}
        onOk={() => void handleRevoke().catch(() => undefined)}
        onCancel={closeRevoke}
        destroyOnHidden
      >
        {revoking ? (
          <Space direction="vertical" size="middle" style={{ width: '100%' }}>
            <Typography.Text>
              将撤销用户 <Typography.Text code>{revoking.user_id}</Typography.Text> 的
              <Tag color="blue" style={{ marginLeft: 4 }}>
                {roleLabel(revoking.role)}
              </Tag>
              授权（{SCOPE_TYPE_LABELS[revoking.scope_type] ?? revoking.scope_type}
              {revoking.scope_id ? ` · ${revoking.scope_id}` : ''}），撤销后立即生效。
            </Typography.Text>
            {revokeError ? <ApiErrorAlert error={revokeError} /> : null}
            <Form form={revokeForm} name="roleGrantRevoke" layout="vertical">
              <Form.Item
                label="撤销原因"
                name="reason"
                rules={[{ required: true, message: '请输入撤销原因' }, { max: 255, message: '最多 255 个字符' }]}
              >
                <Input.TextArea rows={3} placeholder="撤销原因（必填，写入审计）" />
              </Form.Item>
            </Form>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
