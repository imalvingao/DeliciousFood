// 运营后台登录页：账号密码登录（POST /v1/auth/login provider=password），成功后经 /v1/auth/me 恢复角色上下文。

import { useState } from 'react';
import { App, Button, Card, Form, Input, Typography } from 'antd';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import { useAuth } from '@/lib/auth-context';
import { resolveProductName } from '@/lib/product';
import { DEFAULT_AUTHENTICATED_PATH, LOGIN_PATH } from '@/router/routes';

const { Title, Paragraph, Text } = Typography;

interface LoginFormValues {
  username: string;
  password: string;
}

interface LoginLocationState {
  from?: string;
}

function resolveRedirectTarget(state: LoginLocationState | null): string {
  const from = state?.from;
  if (typeof from === 'string' && from.startsWith('/') && from !== LOGIN_PATH) {
    return from;
  }
  return DEFAULT_AUTHENTICATED_PATH;
}

export default function LoginPage() {
  const { message } = App.useApp();
  const { status, login } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const productName = resolveProductName(import.meta.env.VITE_PRODUCT_NAME);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<unknown>(undefined);
  const redirectTarget = resolveRedirectTarget(location.state as LoginLocationState | null);

  if (status === 'authenticated') {
    return <Navigate to={redirectTarget} replace />;
  }

  const handleFinish = async (values: LoginFormValues) => {
    setSubmitting(true);
    setError(undefined);
    try {
      await login(values.username.trim(), values.password);
      message.success('登录成功');
      navigate(redirectTarget, { replace: true });
    } catch (err) {
      setError(err);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 24,
      }}
    >
      <Card style={{ width: 420, maxWidth: '100%' }}>
        <Title level={3} style={{ marginTop: 0 }}>
          {productName} · 运营后台
        </Title>
        <Paragraph type="secondary">请使用平台运营账号或已授权账号登录。</Paragraph>
        <Paragraph type="secondary" style={{ marginBottom: 16 }}>
          首期 SaaS 日费 6.60 元 / 有效营业日（fee_type=saas_day_fee）。
        </Paragraph>
        {error ? <ApiErrorAlert error={error} style={{ marginBottom: 16 }} /> : null}
        <Form<LoginFormValues>
          name="loginForm"
          layout="vertical"
          onFinish={(values) => void handleFinish(values)}
          initialValues={{ username: '' }}
          requiredMark={false}
        >
          <Form.Item
            label="账号"
            name="username"
            rules={[
              { required: true, message: '请输入账号' },
              { whitespace: true, message: '账号不能为空' },
            ]}
          >
            <Input autoComplete="username" placeholder="请输入账号" />
          </Form.Item>
          <Form.Item
            label="密码"
            name="password"
            rules={[{ required: true, message: '请输入密码' }]}
          >
            <Input.Password autoComplete="current-password" placeholder="请输入密码" />
          </Form.Item>
          <Button type="primary" htmlType="submit" block loading={submitting}>
            登录
          </Button>
        </Form>
        <Paragraph type="secondary" style={{ marginTop: 16, marginBottom: 0 }}>
          <Text type="secondary">登录令牌仅用于当前浏览器会话保持，所有请求经 packages/api-client 自动附加 Authorization。</Text>
        </Paragraph>
      </Card>
    </main>
  );
}
