// 越权访问提示页（直接访问无权限路由时渲染，不发起受保护 API 请求）。

import { Button, Result, Space, Tag, Typography } from 'antd';
import { useNavigate } from 'react-router-dom';
import { DEFAULT_AUTHENTICATED_PATH } from '@/router/routes';

export interface ForbiddenPageProps {
  code?: string;
  message?: string;
  routePath?: string;
}

export default function ForbiddenPage({
  code = 'FORBIDDEN',
  message = '没有操作权限',
  routePath,
}: ForbiddenPageProps) {
  const navigate = useNavigate();
  return (
    <div data-testid="forbidden-page">
      <Result
      status="403"
      title="403 无权访问"
      subTitle={
        <Space direction="vertical" size={4} align="center">
          <Space>
            <Tag color="red" data-testid="forbidden-code">
              {code}
            </Tag>
            <Typography.Text>{message}</Typography.Text>
          </Space>
          {routePath ? (
            <Typography.Text type="secondary">当前账号角色无权访问 {routePath}</Typography.Text>
          ) : (
            <Typography.Text type="secondary">请使用具备相应权限的账号登录。</Typography.Text>
          )}
        </Space>
      }
      extra={
        <Button type="primary" onClick={() => navigate(DEFAULT_AUTHENTICATED_PATH, { replace: true })}>
          返回运营总览
        </Button>
      }
      />
    </div>
  );
}
