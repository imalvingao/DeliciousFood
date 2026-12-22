import { Card, Descriptions, Tag, Typography } from 'antd';
import type { AdminRoute } from '@/router/routes';

/** 后台业务页面占位（T03 路由骨架；实际功能由后续任务按架构 §8.2 / §11 交付）。 */
export default function PlaceholderPage({ route }: { route: AdminRoute }) {
  return (
    <Card
      title={route.label}
      extra={<Tag>路由骨架 · 待接入业务</Tag>}
      data-route-path={route.path}
    >
      <Typography.Paragraph>{route.description}</Typography.Paragraph>
      <Descriptions
        column={1}
        size="small"
        items={[
          {
            key: 'path',
            label: '路由路径',
            children: <Typography.Text code>{route.path}</Typography.Text>,
          },
          { key: 'group', label: '所属菜单', children: route.group },
          {
            key: 'status',
            label: '交付状态',
            children: '页面占位（T03）；业务功能与 role_grant 权限控制由后续任务交付。',
          },
        ]}
      />
    </Card>
  );
}
