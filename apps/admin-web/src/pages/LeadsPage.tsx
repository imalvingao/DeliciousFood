// 招募线索看板与入驻转化（T16）：看板分阶段展示、线索新建/编辑、阶段推进与转化商户入驻。

import { useEffect, useMemo, useState } from 'react';
import {
  App,
  Button,
  Card,
  Empty,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import {
  advanceAgentLeadStage,
  convertAgentLead,
  createAgentLead,
  listAgentCities,
  listAgentLeads,
  listAgents,
  updateAgentLead,
  type AdminAgent,
  type AdminLead,
  type ConvertLeadInput,
  type CreateLeadInput,
  type UpdateLeadInput,
} from '@/lib/api';
import { useAuth } from '@/lib/auth-context';
import {
  formatDateTime,
  formatDateTimeLocalInputToIso,
  LEAD_CONVERTIBLE_STAGES,
  LEAD_STAGE_COLORS,
  LEAD_STAGE_LABELS,
  LEAD_STAGE_NEXT,
  LEAD_STAGE_ORDER,
} from '@/lib/format';

interface LeadFormValues {
  merchant_name: string;
  city_id: string;
  contact_name?: string;
  contact_phone?: string;
  address?: string;
  source?: string;
  notes?: string;
  next_action_at?: string;
  agent_id?: string;
}

interface StageFormValues {
  stage: string;
  note?: string;
}

interface ConvertFormValues {
  merchant_name: string;
  owner_phone?: string;
  owner_user_id?: string;
  category?: string;
  description?: string;
  address?: string;
  phone?: string;
}

type ModalState =
  | { type: 'create' }
  | { type: 'edit'; lead: AdminLead }
  | { type: 'stage'; lead: AdminLead }
  | { type: 'convert'; lead: AdminLead };

function buildCreatePayload(values: LeadFormValues): CreateLeadInput {
  const payload: CreateLeadInput = {
    city_id: values.city_id.trim(),
    merchant_name: values.merchant_name.trim(),
  };
  if (values.contact_name?.trim()) payload.contact_name = values.contact_name.trim();
  if (values.contact_phone?.trim()) payload.contact_phone = values.contact_phone.trim();
  if (values.address?.trim()) payload.address = values.address.trim();
  if (values.source?.trim()) payload.source = values.source.trim();
  if (values.notes?.trim()) payload.notes = values.notes.trim();
  if (values.agent_id) payload.agent_id = values.agent_id;
  const nextAction = formatDateTimeLocalInputToIso(values.next_action_at);
  if (nextAction) payload.next_action_at = nextAction;
  return payload;
}

export default function LeadsPage() {
  const { message } = App.useApp();
  const { roles } = useAuth();
  const queryClient = useQueryClient();
  const isPlatformAdmin = roles.includes('platform_admin');
  const [form] = Form.useForm<LeadFormValues>();
  const [stageForm] = Form.useForm<StageFormValues>();
  const [convertForm] = Form.useForm<ConvertFormValues>();
  const [stageFilter, setStageFilter] = useState<string | undefined>(undefined);
  const [modal, setModal] = useState<ModalState | null>(null);
  const [modalError, setModalError] = useState<unknown>(undefined);
  const [submitting, setSubmitting] = useState(false);

  const citiesQuery = useQuery({
    queryKey: ['agent', 'cities', 'options'],
    queryFn: listAgentCities,
  });
  const agentsQuery = useQuery({
    queryKey: ['admin', 'agents', 'options'],
    queryFn: () => listAgents({ page: 1, pageSize: 100 }),
    enabled: isPlatformAdmin,
  });
  const leadsQuery = useQuery({
    queryKey: ['agent', 'leads', { pageSize: 100 }],
    queryFn: () => listAgentLeads({ page: 1, pageSize: 100 }),
  });

  const cityOptions = useMemo(
    () =>
      (citiesQuery.data ?? []).map((city) => ({
        value: city.id,
        label: `${city.name}（${city.code}）`,
      })),
    [citiesQuery.data],
  );
  const agentOptions = useMemo(
    () =>
      (agentsQuery.data?.items ?? []).map((agent: AdminAgent) => ({
        value: agent.id,
        label: `${agent.name}（${agent.status}）`,
      })),
    [agentsQuery.data],
  );

  const leads = useMemo(() => leadsQuery.data?.items ?? [], [leadsQuery.data]);
  const visibleLeads = useMemo(
    () => (stageFilter ? leads.filter((lead) => lead.stage === stageFilter) : leads),
    [leads, stageFilter],
  );

  const closeModal = () => {
    if (submitting) return;
    setModal(null);
    setModalError(undefined);
  };

  useEffect(() => {
    if (!modal) return;
    setModalError(undefined);
    if (modal.type === 'create') {
      form.resetFields();
      if (cityOptions.length === 1) {
        form.setFieldsValue({ city_id: cityOptions[0]?.value });
      }
    } else if (modal.type === 'edit') {
      form.resetFields();
      form.setFieldsValue({
        merchant_name: modal.lead.merchant_name,
        contact_name: modal.lead.contact_name ?? undefined,
        contact_phone: modal.lead.contact_phone ?? undefined,
        address: modal.lead.address ?? undefined,
        source: modal.lead.source ?? undefined,
        notes: modal.lead.notes ?? modal.lead.note ?? undefined,
        next_action_at: undefined,
      });
    } else if (modal.type === 'stage') {
      stageForm.resetFields();
      const nextStages = LEAD_STAGE_NEXT[modal.lead.stage] ?? [];
      if (nextStages.length > 0) {
        stageForm.setFieldsValue({ stage: nextStages[0] });
      }
    } else {
      convertForm.resetFields();
      convertForm.setFieldsValue({
        merchant_name: modal.lead.merchant_name,
        owner_phone: modal.lead.contact_phone ?? undefined,
        address: modal.lead.address ?? undefined,
      });
    }
  }, [modal, form, stageForm, convertForm, cityOptions]);

  const submitModal = async () => {
    if (!modal) return;
    if (modal.type === 'create' || modal.type === 'edit') {
      let values: LeadFormValues;
      try {
        values = await form.validateFields();
      } catch {
        return;
      }
      setSubmitting(true);
      setModalError(undefined);
      try {
        if (modal.type === 'create') {
          await createAgentLead(buildCreatePayload(values));
          message.success('线索已创建');
        } else {
          const payload: UpdateLeadInput = {
            merchant_name: values.merchant_name.trim(),
            contact_name: values.contact_name?.trim() ?? '',
            contact_phone: values.contact_phone?.trim() ?? '',
            address: values.address?.trim() ?? '',
            source: values.source?.trim() ?? '',
            notes: values.notes?.trim() ?? '',
          };
          const nextAction = formatDateTimeLocalInputToIso(values.next_action_at);
          if (nextAction) payload.next_action_at = nextAction;
          await updateAgentLead(modal.lead.id, payload);
          message.success('线索已更新');
        }
        setSubmitting(false);
        setModal(null);
        setModalError(undefined);
        await queryClient.invalidateQueries({ queryKey: ['agent', 'leads'] });
      } catch (error) {
        setSubmitting(false);
        setModalError(error);
      }
      return;
    }
    if (modal.type === 'stage') {
      let values: StageFormValues;
      try {
        values = await stageForm.validateFields();
      } catch {
        return;
      }
      setSubmitting(true);
      setModalError(undefined);
      try {
        await advanceAgentLeadStage(modal.lead.id, {
          stage: values.stage,
          note: values.note?.trim() || undefined,
        });
        message.success(`线索已推进至「${LEAD_STAGE_LABELS[values.stage] ?? values.stage}」`);
        setSubmitting(false);
        setModal(null);
        setModalError(undefined);
        await queryClient.invalidateQueries({ queryKey: ['agent', 'leads'] });
      } catch (error) {
        setSubmitting(false);
        setModalError(error);
      }
      return;
    }
    let values: ConvertFormValues;
    try {
      values = await convertForm.validateFields();
    } catch {
      return;
    }
    setSubmitting(true);
    setModalError(undefined);
    try {
      const payload: ConvertLeadInput = {
        merchant_name: values.merchant_name.trim(),
        owner_phone: values.owner_phone?.trim() || undefined,
        owner_user_id: values.owner_user_id?.trim() || undefined,
        category: values.category?.trim() || undefined,
        description: values.description?.trim() || undefined,
        address: values.address?.trim() || undefined,
        phone: values.phone?.trim() || undefined,
      };
      const converted = await convertAgentLead(modal.lead.id, payload);
      message.success(`线索已转化为商户（${converted.converted_merchant_id ?? '已生成'}）`);
      setSubmitting(false);
      setModal(null);
      setModalError(undefined);
      await queryClient.invalidateQueries({ queryKey: ['agent', 'leads'] });
    } catch (error) {
      setSubmitting(false);
      setModalError(error);
    }
  };

  const openCreate = () => {
    setModalError(undefined);
    setModal({ type: 'create' });
  };

  const openEdit = (lead: AdminLead) => {
    setModalError(undefined);
    setModal({ type: 'edit', lead });
  };

  const openStage = (lead: AdminLead) => {
    setModalError(undefined);
    setModal({ type: 'stage', lead });
  };

  const openConvert = (lead: AdminLead) => {
    setModalError(undefined);
    setModal({ type: 'convert', lead });
  };

  const renderModalTitle = () => {
    if (!modal) return '';
    switch (modal.type) {
      case 'create':
        return '新建线索';
      case 'edit':
        return `编辑线索 · ${modal.lead.merchant_name}`;
      case 'stage':
        return `推进阶段 · ${modal.lead.merchant_name}`;
      default:
        return `线索转化入驻 · ${modal.lead.merchant_name}`;
    }
  };

  const stageNextStages = modal?.type === 'stage' ? (LEAD_STAGE_NEXT[modal.lead.stage] ?? []) : [];

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Card
        title="招募线索看板"
        extra={
          <Space>
            <Select
              allowClear
              placeholder="按阶段筛选"
              style={{ width: 160 }}
              value={stageFilter}
              onChange={(value) => setStageFilter(value)}
              options={LEAD_STAGE_ORDER.map((stage) => ({
                value: stage,
                label: LEAD_STAGE_LABELS[stage] ?? stage,
              }))}
            />
            <Button type="primary" onClick={openCreate}>
              新建线索
            </Button>
          </Space>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            线索阶段：新线索 → 已联系 → 已拜访 → 入驻中 → 已签约 → 已激活；任一非终态可标记流失。入驻中/已签约/已激活可发起转化入驻并生成商户。
          </Typography.Paragraph>
          {leadsQuery.isError ? (
            <ApiErrorAlert error={leadsQuery.error} onRetry={() => void leadsQuery.refetch()} />
          ) : null}
          {citiesQuery.isError ? (
            <ApiErrorAlert error={citiesQuery.error} onRetry={() => void citiesQuery.refetch()} />
          ) : null}
          {leadsQuery.isLoading ? (
            <Card loading bordered={false} />
          ) : leads.length === 0 ? (
            <Empty description="暂无线索，点击“新建线索”开始招募" data-testid="leads-empty">
              <Button type="primary" onClick={openCreate}>
                新建线索
              </Button>
            </Empty>
          ) : visibleLeads.length === 0 ? (
            <Empty description="当前阶段暂无线索" data-testid="leads-filter-empty" />
          ) : (
            <div
              data-testid="leads-kanban"
              style={{ display: 'flex', gap: 12, overflowX: 'auto', paddingBottom: 8 }}
            >
              {LEAD_STAGE_ORDER.map((stage) => {
                const cards = visibleLeads.filter((lead) => lead.stage === stage);
                if (stageFilter && stage !== stageFilter) return null;
                return (
                  <Card
                    key={stage}
                    size="small"
                    style={{ flex: '0 0 280px', minWidth: 280, background: '#fafafa' }}
                    title={
                      <Space>
                        <Tag color={LEAD_STAGE_COLORS[stage] ?? 'default'}>
                          {LEAD_STAGE_LABELS[stage] ?? stage}
                        </Tag>
                        <Typography.Text type="secondary">{cards.length}</Typography.Text>
                      </Space>
                    }
                    data-testid={`lead-column-${stage}`}
                  >
                    <Space direction="vertical" size="small" style={{ width: '100%' }}>
                      {cards.length === 0 ? (
                        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无" />
                      ) : (
                        cards.map((lead) => {
                          const nextStages = LEAD_STAGE_NEXT[lead.stage] ?? [];
                          const convertible =
                            !lead.converted_merchant_id &&
                            LEAD_CONVERTIBLE_STAGES.includes(lead.stage);
                          return (
                            <Card
                              key={lead.id}
                              size="small"
                              data-testid={`lead-card-${lead.id}`}
                              title={lead.merchant_name}
                              extra={
                                <Tag color={LEAD_STAGE_COLORS[lead.stage] ?? 'default'}>
                                  {LEAD_STAGE_LABELS[lead.stage] ?? lead.stage}
                                </Tag>
                              }
                            >
                              <Space direction="vertical" size={2} style={{ width: '100%' }}>
                                {lead.contact_name || lead.contact_phone ? (
                                  <Typography.Text>
                                    {[lead.contact_name, lead.contact_phone].filter(Boolean).join(' · ')}
                                  </Typography.Text>
                                ) : null}
                                {lead.source ? (
                                  <Typography.Text type="secondary">来源：{lead.source}</Typography.Text>
                                ) : null}
                                {lead.next_action_at || lead.next_follow_up_at ? (
                                  <Typography.Text type="secondary">
                                    下次跟进：{formatDateTime(lead.next_action_at ?? lead.next_follow_up_at)}
                                  </Typography.Text>
                                ) : null}
                                {lead.notes || lead.note ? (
                                  <Typography.Paragraph
                                    type="secondary"
                                    ellipsis={{ rows: 2 }}
                                    style={{ marginBottom: 0 }}
                                  >
                                    {lead.notes ?? lead.note}
                                  </Typography.Paragraph>
                                ) : null}
                                {lead.converted_merchant_id ? (
                                  <Tag color="green" data-testid={`lead-converted-${lead.id}`}>
                                    已转化商户：{lead.converted_merchant_id}
                                  </Tag>
                                ) : null}
                                <Space size="small" wrap style={{ marginTop: 4 }}>
                                  <Button size="small" onClick={() => openEdit(lead)}>
                                    编辑
                                  </Button>
                                  {nextStages.length > 0 ? (
                                    <Button
                                      size="small"
                                      onClick={() => openStage(lead)}
                                      disabled={Boolean(lead.converted_merchant_id)}
                                    >
                                      推进阶段
                                    </Button>
                                  ) : null}
                                  {convertible ? (
                                    <Button size="small" type="primary" onClick={() => openConvert(lead)}>
                                      转化入驻
                                    </Button>
                                  ) : null}
                                </Space>
                              </Space>
                            </Card>
                          );
                        })
                      )}
                    </Space>
                  </Card>
                );
              })}
            </div>
          )}
        </Space>
      </Card>

      <Modal
        open={modal !== null}
        title={renderModalTitle()}
        okText={modal?.type === 'stage' ? '确认推进' : modal?.type === 'convert' ? '确认转化' : modal?.type === 'edit' ? '保存' : '创建'}
        cancelText="取消"
        confirmLoading={submitting}
        onCancel={closeModal}
        onOk={() => void submitModal()}
        destroyOnHidden
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {modalError ? <ApiErrorAlert error={modalError} /> : null}

          {modal?.type === 'create' || modal?.type === 'edit' ? (
            <Form<LeadFormValues> form={form} layout="vertical" name="leadForm">
              <Form.Item
                label="商户名称"
                name="merchant_name"
                rules={[
                  { required: true, message: '请输入商户名称' },
                  { max: 128, message: '最多 128 个字符' },
                ]}
              >
                <Input placeholder="如 张三烧烤" />
              </Form.Item>
              {modal.type === 'create' ? (
                <Form.Item
                  label="所属城市"
                  name="city_id"
                  rules={[{ required: true, message: '请选择所属城市' }]}
                >
                  <Select
                    options={cityOptions}
                    loading={citiesQuery.isLoading}
                    placeholder="选择城市"
                  />
                </Form.Item>
              ) : null}
              <Form.Item label="联系人" name="contact_name" rules={[{ max: 64, message: '最多 64 个字符' }]}>
                <Input placeholder="联系人姓名" />
              </Form.Item>
              <Form.Item
                label="联系电话"
                name="contact_phone"
                rules={[{ max: 32, message: '最多 32 个字符' }]}
              >
                <Input placeholder="联系电话" />
              </Form.Item>
              <Form.Item label="地址" name="address" rules={[{ max: 255, message: '最多 255 个字符' }]}>
                <Input placeholder="商户地址" />
              </Form.Item>
              <Form.Item label="来源" name="source" rules={[{ max: 64, message: '最多 64 个字符' }]}>
                <Input placeholder="如 陌拜 / 转介绍 / 线上报名" />
              </Form.Item>
              <Form.Item label="下次跟进时间" name="next_action_at">
                <Input type="datetime-local" />
              </Form.Item>
              {modal.type === 'create' && isPlatformAdmin ? (
                <Form.Item label="归属代理（可选）" name="agent_id">
                  <Select
                    allowClear
                    options={agentOptions}
                    loading={agentsQuery.isLoading}
                    placeholder="不选择则暂不绑定代理"
                  />
                </Form.Item>
              ) : null}
              <Form.Item label="备注" name="notes" rules={[{ max: 1024, message: '最多 1024 个字符' }]}>
                <Input.TextArea rows={3} placeholder="跟进记录与备注" />
              </Form.Item>
            </Form>
          ) : null}

          {modal?.type === 'stage' ? (
            <Form<StageFormValues> form={stageForm} layout="vertical" name="leadStageForm">
              <Form.Item label="当前阶段">
                <Tag color={LEAD_STAGE_COLORS[modal.lead.stage] ?? 'default'}>
                  {LEAD_STAGE_LABELS[modal.lead.stage] ?? modal.lead.stage}
                </Tag>
              </Form.Item>
              <Form.Item
                label="目标阶段"
                name="stage"
                rules={[{ required: true, message: '请选择目标阶段' }]}
              >
                <Select
                  options={stageNextStages.map((stage) => ({
                    value: stage,
                    label: LEAD_STAGE_LABELS[stage] ?? stage,
                  }))}
                />
              </Form.Item>
              <Form.Item label="阶段备注（可选）" name="note" rules={[{ max: 512, message: '最多 512 个字符' }]}>
                <Input.TextArea rows={3} placeholder="备注将追加到线索跟进记录" />
              </Form.Item>
            </Form>
          ) : null}

          {modal?.type === 'convert' ? (
            <Form<ConvertFormValues> form={convertForm} layout="vertical" name="leadConvertForm">
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
                转化后将创建营业中商户，并按负责人手机号开通/绑定商户管理员账号与代理绑定（同一事务）。
              </Typography.Paragraph>
              <Form.Item
                label="商户名称"
                name="merchant_name"
                rules={[
                  { required: true, message: '请输入商户名称' },
                  { max: 128, message: '最多 128 个字符' },
                ]}
              >
                <Input />
              </Form.Item>
              <Form.Item label="负责人手机号" name="owner_phone">
                <Input placeholder="用于开通/查找商户管理员账号" />
              </Form.Item>
              <Form.Item label="负责人用户 ID（可选）" name="owner_user_id">
                <Input placeholder="已有用户可直接填写用户 ID" />
              </Form.Item>
              <Form.Item label="所属品类" name="category">
                <Input placeholder="如 烧烤" />
              </Form.Item>
              <Form.Item label="商户简介" name="description">
                <Input.TextArea rows={2} />
              </Form.Item>
              <Form.Item label="商户地址" name="address">
                <Input />
              </Form.Item>
              <Form.Item label="商户电话" name="phone">
                <Input placeholder="默认使用线索联系电话" />
              </Form.Item>
            </Form>
          ) : null}
        </Space>
      </Modal>
    </Space>
  );
}
