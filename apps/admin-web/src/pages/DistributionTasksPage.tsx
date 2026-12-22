// 渠道与分发运营入口（T19）：在既有 /distribution-tasks 路由下以标签页承载
// 分发任务、渠道能力矩阵、渠道账号矩阵、内容池与授权，保持架构 §8.2 的 20 个固定管理路由不变。

import { useState } from 'react';
import { Card, Tabs } from 'antd';
import TaskBoardPanel from './distribution/TaskBoardPanel';
import ChannelMatrixPanel from './distribution/ChannelMatrixPanel';
import ChannelAccountsPanel from './distribution/ChannelAccountsPanel';
import ContentPoolPanel from './distribution/ContentPoolPanel';

type TabKey = 'tasks' | 'channels' | 'accounts' | 'content';

export default function DistributionTasksPage() {
  const [activeKey, setActiveKey] = useState<TabKey>('tasks');
  const [visited, setVisited] = useState<Set<TabKey>>(new Set<TabKey>(['tasks']));

  const handleChange = (key: string) => {
    const next = key as TabKey;
    setActiveKey(next);
    setVisited((prev) => {
      if (prev.has(next)) return prev;
      const updated = new Set(prev);
      updated.add(next);
      return updated;
    });
  };

  return (
    <Card title="渠道与分发运营" data-testid="distribution-tasks-page">
      <Tabs
        activeKey={activeKey}
        onChange={handleChange}
        items={[
          {
            key: 'tasks',
            label: '分发任务',
            children: visited.has('tasks') ? <TaskBoardPanel /> : null,
          },
          {
            key: 'channels',
            label: '渠道能力矩阵',
            children: visited.has('channels') ? <ChannelMatrixPanel /> : null,
          },
          {
            key: 'accounts',
            label: '渠道账号矩阵',
            children: visited.has('accounts') ? <ChannelAccountsPanel /> : null,
          },
          {
            key: 'content',
            label: '内容池与授权',
            children: visited.has('content') ? <ContentPoolPanel /> : null,
          },
        ]}
      />
    </Card>
  );
}
