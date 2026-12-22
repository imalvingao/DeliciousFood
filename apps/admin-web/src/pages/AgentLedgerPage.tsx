// 代理收益账本（T15/T16）：按代理/状态查询账本，支持待确认→已确认→已结算流转。

import { useMemo, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Empty,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import {
  confirmAdminAgentLedgerEntry,
  listAdminAgentLedger,
  listAgents,
  settleAdminAgentLedgerEntry,
  type AdminAgentLedgerEntry,
} from '@/lib/api';
import {
  formatDateTime,
  formatFenYuan,
  LEDGER_SOURCE_TYPE_LABELS,
  LEDGER_STATUS_COLORS,
  LEDGER_STATUS_LABELS,
} from '@/lib/format';

export default function AgentLedgerPage() {
  const { message, modal } = App.useApp();
  const queryClient = useQueryClient();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [agentId, setAgentId] = useState<string | undefined>(undefined);
  const [status, setStatus] = useState<string | undefined>(undefined);
  const [actingId, setActingId] = useState<string | null>(null);
  const [actionError, setActionError] = useState<unknown>(undefined);

  const agentsQuery = useQuery({
    queryKey: ['admin', 'agents', 'options'],
    queryFn: () => listAgents({ page: 1, pageSize: 100 }),
  });
  const query = useQuery({
    queryKey: ['admin', 'agent-ledger', page, pageSize, agentId, status],
    queryFn: () => listAdminAgentLedger({ page, pageSize, agentId, status }),
  });

  const agentOptions = useMemo(
    () =>
      (agentsQuery.data?.items ?? []).map((agent) => ({
        value: agent.id,
        label: `${agent.name}${agent.city_ids && agent.city_ids.length > 0 ? `（${agent.city_ids.join(', ')}）` : ''}`,
      })),
    [agentsQuery.data],
  );
  const agentName = (id: string) => {
    const agent = (agentsQuery.data?.items ?? []).find((item) => item.id === id);
    return agent ? agent.name : id;
  };

  const runAction = async (
    entry: AdminAgentLedgerEntry,
    label: string,
    action: () => Promise<AdminAgentLedgerEntry>,
  ) => {
    setActingId(entry.id);
    setActionError(undefined);
    try {
      await action();
      message.success(`${label}成功`);
      setActingId(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'agent-ledger'] });
    } catch (error) {
      setActingId(null);
      setActionError(error);
    }
  };

  const handleConfirm = (entry: AdminAgentLedgerEntry) => {
    modal.confirm({
      title: '确认代理收益',
      content: `确认代理 ${agentName(entry.agent_id)} 的收益 ${formatFenYuan(entry.amount_fen)}（${entry.amount_fen} 分）？`,
      okText: '确认收益',
      cancelText: '取消',
      onOk: () => runAction(entry, '确认收益', () => confirmAdminAgentLedgerEntry(entry.id)),
    });
  };

  const handleSettle = (entry: AdminAgentLedgerEntry) => {
    modal.confirm({
      title: '登记结算',
      content: `确认已向代理 ${agentName(entry.agent_id)} 结算 ${formatFenYuan(entry.amount_fen)}（${entry.amount_fen} 分）？`,
      okText: '确认结算',
      cancelText: '取消',
      onOk: () => runAction(entry, '结算登记', () => settleAdminAgentLedgerEntry(entry.id)),
    });
  };

  const columns: TableProps<AdminAgentLedgerEntry>['columns'] = [
    {
      title: '代理',
      dataIndex: 'agent_id',
      key: 'agent_id',
      render: (value: string) => (
        <Space direction="vertical" size={0}>
          <span>{agentName(value)}</span>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            <Typography.Text code>{value}</Typography.Text>
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '来源类型',
      dataIndex: 'source_type',
      key: 'source_type',
      render: (value?: string) => (value ? LEDGER_SOURCE_TYPE_LABELS[value] ?? value : '-'),
    },
    {
      title: '来源单据',
      dataIndex: 'source_id',
      key: 'source_id',
      render: (value?: string) =>
        value ? (
          <Typography.Text code copyable={{ text: value }}>
            {value}
          </Typography.Text>
        ) : (
          '-'
        ),
    },
    {
      title: '营业日',
      dataIndex: 'business_day',
      key: 'business_day',
      render: (value?: string) => value || '-',
    },
    {
      title: '金额',
      dataIndex: 'amount_fen',
      key: 'amount_fen',
      render: (value: number) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong style={{ color: value < 0 ? '#cf1322' : undefined }}>
            {formatFenYuan(value)}
          </Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {value} 分
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      render: (value: string) => (
        <Tag color={LEDGER_STATUS_COLORS[value] ?? 'default'}>{LEDGER_STATUS_LABELS[value] ?? value}</Tag>
      ),
    },
    {
      title: '备注',
      dataIndex: 'note',
      key: 'note',
      render: (value?: string) => value || '-',
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_, record) => {
        const busy = actingId === record.id;
        return (
          <Space wrap size={4}>
            {record.status === 'pending' ? (
              <Button size="small" type="primary" loading={busy} onClick={() => handleConfirm(record)}>
                确认
              </Button>
            ) : null}
            {record.status === 'confirmed' ? (
              <Button size="small" type="primary" loading={busy} onClick={() => handleSettle(record)}>
                结算
              </Button>
            ) : null}
            {record.status !== 'pending' && record.status !== 'confirmed' ? (
              <Typography.Text type="secondary">-</Typography.Text>
            ) : null}
          </Space>
        );
      },
    },
  ];

  const resetFilters = () => {
    setAgentId(undefined);
    setStatus(undefined);
    setPage(1);
  };

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card title="代理收益账本">
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="账本状态流转：待确认 → 已确认 → 已结算；退款冲正等负向调整以负金额记录。"
            description="金额以分存储、按元展示（1 元 = 100 分）。"
          />
          <Space wrap>
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              style={{ width: 240 }}
              placeholder="按代理筛选"
              value={agentId}
              options={agentOptions}
              loading={agentsQuery.isLoading}
              onChange={(value) => {
                setAgentId(value);
                setPage(1);
              }}
            />
            <Select
              allowClear
              style={{ width: 180 }}
              placeholder="按状态筛选"
              value={status}
              options={Object.entries(LEDGER_STATUS_LABELS).map(([value, label]) => ({ value, label }))}
              onChange={(value) => {
                setStatus(value);
                setPage(1);
              }}
            />
            <Button onClick={resetFilters}>重置筛选</Button>
          </Space>
          {query.isError ? <ApiErrorAlert error={query.error} onRetry={() => void query.refetch()} /> : null}
          {actionError ? <ApiErrorAlert error={actionError} /> : null}
          {agentsQuery.isError ? <ApiErrorAlert error={agentsQuery.error} /> : null}
          <Table<AdminAgentLedgerEntry>
            rowKey="id"
            loading={query.isLoading}
            columns={columns}
            dataSource={query.data?.items ?? []}
            scroll={{ x: 1100 }}
            locale={{
              emptyText: (
                <Empty description={agentId || status ? '当前筛选条件下暂无账本记录' : '暂无代理收益账本记录'}>
                  {agentId || status ? (
                    <Button size="small" onClick={resetFilters}>
                      重置筛选
                    </Button>
                  ) : null}
                </Empty>
              ),
            }}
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
    </Space>
  );
}
