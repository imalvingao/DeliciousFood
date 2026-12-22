// 授予角色弹窗（角色授权页与用户管理页共用）。
// 规则与后端一致：角色与 scope_type 匹配；platform 范围无需 scope_id；city/merchant 范围需 scope_id。

import { useEffect, useState } from 'react';
import { App, Form, Input, Modal, Select, Space, Typography } from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import {
  createRoleGrant,
  grantUserRole,
  listCities,
  listMerchants,
  type AdminRoleGrant,
} from '@/lib/api';
import { ROLE_LABELS } from '@/lib/permissions';

type GrantableRole = 'platform_admin' | 'city_operator' | 'city_agent' | 'merchant_owner' | 'merchant_staff';
type ScopeType = 'platform' | 'city' | 'merchant';

const ROLE_SCOPE: Record<GrantableRole, ScopeType> = {
  platform_admin: 'platform',
  city_operator: 'city',
  city_agent: 'city',
  merchant_owner: 'merchant',
  merchant_staff: 'merchant',
};

const GRANTABLE_ROLES: GrantableRole[] = [
  'platform_admin',
  'city_operator',
  'city_agent',
  'merchant_owner',
  'merchant_staff',
];

interface GrantRoleFormValues {
  user_id?: string;
  role: GrantableRole;
  scope_id?: string;
  reason?: string;
}

export interface GrantRoleModalProps {
  open: boolean;
  /** 指定用户时隐藏/锁定 user_id 输入（用户管理页从某用户行进入）。 */
  fixedUserId?: string;
  /** 指定用户时是否调用 POST /v1/admin/users/{id}/grant（默认 true）；角色授权页使用 POST /v1/admin/role-grants。 */
  useUserGrantEndpoint?: boolean;
  onCancel: () => void;
  onSuccess: (grant: AdminRoleGrant) => void;
}

export default function GrantRoleModal({
  open,
  fixedUserId,
  useUserGrantEndpoint = true,
  onCancel,
  onSuccess,
}: GrantRoleModalProps) {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<GrantRoleFormValues>();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<unknown>(undefined);

  const role = Form.useWatch('role', form);
  const scopeType: ScopeType = role ? ROLE_SCOPE[role] : 'platform';

  const citiesQuery = useQuery({
    queryKey: ['admin', 'cities', 'options'],
    queryFn: () => listCities({ page: 1, pageSize: 100 }),
    enabled: open && scopeType === 'city',
  });
  const merchantsQuery = useQuery({
    queryKey: ['admin', 'merchants', 'options'],
    queryFn: () => listMerchants({ page: 1, pageSize: 100 }),
    enabled: open && scopeType === 'merchant',
  });

  useEffect(() => {
    if (open) {
      setError(undefined);
      form.resetFields();
      form.setFieldsValue({ user_id: fixedUserId, role: 'platform_admin' });
    }
  }, [open, fixedUserId, form]);

  const scopeOptions =
    scopeType === 'city'
      ? (citiesQuery.data?.items ?? []).map((city) => ({ value: city.id, label: `${city.name}（${city.code}）` }))
      : scopeType === 'merchant'
        ? (merchantsQuery.data?.items ?? []).map((merchant) => ({ value: merchant.id, label: `${merchant.name}（${merchant.id}）` }))
        : [];

  const handleSubmit = async () => {
    const values = await form.validateFields();
    setSubmitting(true);
    setError(undefined);
    try {
      const payload = {
        role: values.role,
        scope_type: ROLE_SCOPE[values.role],
        ...(ROLE_SCOPE[values.role] === 'platform' ? {} : { scope_id: values.scope_id }),
        ...(values.reason?.trim() ? { reason: values.reason.trim() } : {}),
      };
      const grant =
        fixedUserId && useUserGrantEndpoint
          ? await grantUserRole(fixedUserId, payload)
          : await createRoleGrant({ user_id: (fixedUserId ?? values.user_id ?? '').trim(), ...payload });
      message.success('角色授权已生效');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'role-grants'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'users'] });
      onSuccess(grant);
      setSubmitting(false);
    } catch (err) {
      setSubmitting(false);
      setError(err);
    }
  };

  return (
    <Modal
      open={open}
      title="授予角色"
      okText="确认授予"
      cancelText="取消"
      confirmLoading={submitting}
      onOk={() => void handleSubmit().catch(() => undefined)}
      onCancel={() => {
        if (!submitting) onCancel();
      }}
      destroyOnHidden
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Typography.Text type="secondary">
          授予角色为敏感操作：将写入审计日志并立即生效，请确认用户与授权范围无误。
        </Typography.Text>
        {error ? <ApiErrorAlert error={error} /> : null}
        <Form<GrantRoleFormValues> form={form} name="grantRoleForm" layout="vertical" initialValues={{ role: 'platform_admin' }}>
          <Form.Item
            label="用户 ID"
            name="user_id"
            rules={fixedUserId ? [] : [{ required: true, message: '请输入用户 ID' }]}
          >
            <Input placeholder="ULID 用户 ID" disabled={Boolean(fixedUserId)} />
          </Form.Item>
          <Form.Item label="角色" name="role" rules={[{ required: true, message: '请选择角色' }]}>
            <Select
              options={GRANTABLE_ROLES.map((value) => ({ value, label: `${ROLE_LABELS[value] ?? value}（${value}）` }))}
              onChange={(value: GrantableRole) => {
                form.setFieldsValue({ scope_id: undefined });
                if (ROLE_SCOPE[value] === 'platform') form.setFieldValue('scope_id', undefined);
              }}
            />
          </Form.Item>
          <Form.Item label="授权范围（scope_type）">
            <Input value={ROLE_SCOPE[role ?? 'platform_admin']} disabled />
          </Form.Item>
          {scopeType !== 'platform' ? (
            <Form.Item
              label={scopeType === 'city' ? '授权城市（scope_id）' : '授权商户（scope_id）'}
              name="scope_id"
              rules={[{ required: true, message: scopeType === 'city' ? '请选择城市' : '请选择商户' }]}
            >
              <Select
                showSearch
                optionFilterProp="label"
                placeholder={scopeType === 'city' ? '请选择城市' : '请选择商户'}
                options={scopeOptions}
                loading={scopeType === 'city' ? citiesQuery.isLoading : merchantsQuery.isLoading}
              />
            </Form.Item>
          ) : (
            <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
              platform 范围覆盖平台下全部城市与商户，无需指定 scope_id。
            </Typography.Paragraph>
          )}
          <Form.Item label="原因" name="reason" rules={[{ max: 255, message: '最多 255 个字符' }]}>
            <Input.TextArea rows={2} placeholder="授权原因（写入审计）" />
          </Form.Item>
        </Form>
      </Space>
    </Modal>
  );
}
