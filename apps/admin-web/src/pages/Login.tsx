import { useState } from 'react';
import { Alert, Button, Card, Form, Input, Typography } from 'antd';
import { useLocation, useNavigate } from 'react-router-dom';
import { setAdminToken } from '@/lib/auth';
import { resolveProductName } from '@/lib/product';
import { DEFAULT_AUTHENTICATED_PATH, LOGIN_PATH } from '@/router/routes';

const { Title, Paragraph, Text } = Typography;

interface LoginFormValues {
  username?: string;
  password?: string;
}

interface LoginLocationState {
  from?: string;
}

/** 占位登录令牌（非真实凭据；真实登录由 T06 认证接口接入后替换）。 */
const PLACEHOLDER_ADMIN_TOKEN = 'placeholder-admin-token';

function resolveRedirectTarget(state: LoginLocationState | null): string {
  const from = state?.from;
  if (typeof from === 'string' && from.startsWith('/') && from !== LOGIN_PATH) {
    return from;
  }
  return DEFAULT_AUTHENTICATED_PATH;
}

/**
 * 管理后台登录页占位（T03）。
 * 不发起真实认证请求：提交后写入占位令牌并跳转到目标页面；
 * 真实账号密码登录（POST /v1/auth/login provider=password）由 T06 接入。
 */
export default function LoginPage() {
  const navigate = useNavigate();
  const location = useLocation();
  const productName = resolveProductName(import.meta.env.VITE_PRODUCT_NAME);
  const [submitting, setSubmitting] = useState(false);

  const handleFinish = (_values: LoginFormValues) => {
    setSubmitting(true);
    setAdminToken(PLACEHOLDER_ADMIN_TOKEN);
    setSubmitting(false);
    navigate(resolveRedirectTarget(location.state as LoginLocationState | null), { replace: true });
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
      <Card style={{ width: 400, maxWidth: '100%' }}>
        <Title level={3} style={{ marginTop: 0 }}>
          {productName} · 运营后台
        </Title>
        <Paragraph type="secondary">登录页占位（T03 骨架），真实认证由后续任务接入。</Paragraph>
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 16 }}
          message="占位登录"
          description="点击“进入运营后台”将写入占位令牌并进入受保护布局，不会校验账号密码。"
        />
        <Form<LoginFormValues>
          layout="vertical"
          onFinish={handleFinish}
          initialValues={{ username: 'admin' }}
          requiredMark={false}
        >
          <Form.Item label="账号" name="username">
            <Input autoComplete="username" placeholder="平台管理员账号" />
          </Form.Item>
          <Form.Item label="密码" name="password">
            <Input.Password autoComplete="current-password" placeholder="占位阶段无需填写" />
          </Form.Item>
          <Button type="primary" htmlType="submit" block loading={submitting}>
            进入运营后台
          </Button>
        </Form>
        <Paragraph type="secondary" style={{ marginTop: 16, marginBottom: 0 }}>
          <Text type="secondary">真实登录接口：POST /v1/auth/login（provider=password），令牌经 api-client 自动附加 Authorization。</Text>
        </Paragraph>
      </Card>
    </main>
  );
}
