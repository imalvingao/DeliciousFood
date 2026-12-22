// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import LeadsPage from './LeadsPage';
import TemplatesPage from './TemplatesPage';
import TrainingPage from './TrainingPage';
import InspectionsPage from './InspectionsPage';
import TicketsPage from './TicketsPage';
import { expectValidationText } from '@/test/expectValidationText';

const authState = vi.hoisted(() => ({ roles: ['city_agent'] as string[] }));

vi.mock('@/lib/auth-context', () => ({
  useAuth: () => ({ roles: authState.roles }),
}));

const apiMocks = vi.hoisted(() => ({
  listAgentCities: vi.fn(),
  listAgentMerchants: vi.fn(),
  listAgents: vi.fn(),
  listAgentLeads: vi.fn(),
  createAgentLead: vi.fn(),
  updateAgentLead: vi.fn(),
  advanceAgentLeadStage: vi.fn(),
  convertAgentLead: vi.fn(),
  listOperatingTemplates: vi.fn(),
  createOperatingTemplate: vi.fn(),
  publishOperatingTemplate: vi.fn(),
  archiveOperatingTemplate: vi.fn(),
  listAgentTrainingTasks: vi.fn(),
  createAgentTrainingTask: vi.fn(),
  patchAgentTrainingTask: vi.fn(),
  listAgentInspections: vi.fn(),
  createAgentInspection: vi.fn(),
  listAgentServiceTickets: vi.fn(),
  createAgentServiceTicket: vi.fn(),
  patchAgentServiceTicket: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const CITY = {
  id: 'c-1',
  code: 'C001',
  name: '示例城市',
  timezone: 'Asia/Shanghai',
  status: 'active',
};
const MERCHANT = {
  id: 'm-1',
  city_id: 'c-1',
  name: '示例商户',
  category: '烧烤',
  status: 'active',
};
const AGENT = {
  id: 'a-1',
  name: '示例代理',
  status: 'active',
  city_ids: ['c-1'],
};
const LEAD = {
  id: 'lead-1',
  city_id: 'c-1',
  agent_id: 'a-1',
  merchant_name: '入驻中商户',
  contact_name: '张三',
  contact_phone: '13800001111',
  address: '人民路 1 号',
  source: '陌拜',
  notes: '待签约',
  stage: 'onboarding',
  created_at: '2026-12-20T04:00:00Z',
};
const CONVERTED_LEAD = {
  id: 'lead-2',
  city_id: 'c-1',
  agent_id: 'a-1',
  merchant_name: '已转化商户',
  stage: 'contract_signed',
  converted_merchant_id: 'm-9',
  created_at: '2026-12-20T05:00:00Z',
};
const TEMPLATE = {
  id: 'tpl-1',
  scope_type: 'platform',
  title: '晚市菜单 SOP',
  category: 'menu_publish',
  content: '# 晚市菜单\n按步骤执行',
  body_md: '# 晚市菜单\n按步骤执行',
  status: 'draft',
  version: 1,
  created_at: '2026-12-20T04:00:00Z',
};
const TRAINING = {
  id: 'task-1',
  owner_type: 'merchant',
  owner_id: 'm-1',
  city_id: 'c-1',
  title: 'SOP 培训',
  description: '培训说明',
  status: 'pending',
  created_at: '2026-12-20T04:00:00Z',
};
const INSPECTION = {
  id: 'insp-1',
  city_id: 'c-1',
  merchant_id: 'm-1',
  agent_id: 'a-1',
  inspected_at: '2026-12-20T04:00:00Z',
  score: 95,
  result: 'pass',
  status: 'submitted',
  findings: [
    { item: '证照公示', passed: true },
    { item: '明码标价', passed: false, note: '未更新价签' },
  ],
  note: '现场检查',
  media_urls: ['https://example.com/inspection.jpg'],
};
const TICKET = {
  id: 'st-1',
  city_id: 'c-1',
  merchant_id: 'm-1',
  agent_id: 'a-1',
  ticket_no: 'ST-001',
  type: 'complaint',
  priority: 'high',
  title: '上菜慢',
  description: '等待过久',
  status: 'open',
  created_at: '2026-12-20T04:00:00Z',
};

function pageOf<T>(items: T[]) {
  return { items, page: 1, page_size: 100, total: items.length };
}

function renderWithProviders(node: JSX.Element) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>{node}</QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('城市运营页面交互（T16）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    authState.roles = ['city_agent'];
    apiMocks.listAgentCities.mockResolvedValue([CITY]);
    apiMocks.listAgentMerchants.mockResolvedValue(pageOf([MERCHANT]));
    apiMocks.listAgents.mockResolvedValue(pageOf([AGENT]));
    apiMocks.listAgentLeads.mockResolvedValue(pageOf([LEAD, CONVERTED_LEAD]));
    apiMocks.createAgentLead.mockResolvedValue({ ...LEAD, id: 'lead-3', merchant_name: '新线索', stage: 'lead' });
    apiMocks.updateAgentLead.mockResolvedValue({ ...LEAD, merchant_name: '改名线索' });
    apiMocks.advanceAgentLeadStage.mockResolvedValue({ ...LEAD, stage: 'contract_signed' });
    apiMocks.convertAgentLead.mockResolvedValue({ ...LEAD, converted_merchant_id: 'm-10' });
    apiMocks.listOperatingTemplates.mockResolvedValue(pageOf([TEMPLATE]));
    apiMocks.createOperatingTemplate.mockResolvedValue({ ...TEMPLATE, id: 'tpl-2', title: '新模板' });
    apiMocks.publishOperatingTemplate.mockResolvedValue({ ...TEMPLATE, status: 'published' });
    apiMocks.archiveOperatingTemplate.mockResolvedValue({ ...TEMPLATE, status: 'archived' });
    apiMocks.listAgentTrainingTasks.mockResolvedValue(pageOf([TRAINING]));
    apiMocks.createAgentTrainingTask.mockResolvedValue({ ...TRAINING, id: 'task-2', title: '新培训' });
    apiMocks.patchAgentTrainingTask.mockResolvedValue({ ...TRAINING, status: 'completed' });
    apiMocks.listAgentInspections.mockResolvedValue(pageOf([INSPECTION]));
    apiMocks.createAgentInspection.mockResolvedValue({ ...INSPECTION, id: 'insp-2', score: 88 });
    apiMocks.listAgentServiceTickets.mockResolvedValue(pageOf([TICKET]));
    apiMocks.createAgentServiceTicket.mockResolvedValue({ ...TICKET, id: 'st-2', ticket_no: 'ST-002' });
    apiMocks.patchAgentServiceTicket.mockResolvedValue({ ...TICKET, status: 'in_progress' });
  });

  afterEach(() => {
    cleanup();
  });

  it('线索看板：渲染阶段看板与已转化标记，推进阶段并转化入驻', async () => {
    renderWithProviders(<LeadsPage />);
    expect(await screen.findByTestId('leads-kanban')).toBeTruthy();
    expect(screen.getByTestId('lead-column-lead')).toBeTruthy();
    expect(screen.getByTestId('lead-column-onboarding')).toBeTruthy();
    expect(screen.getByTestId('lead-column-lost')).toBeTruthy();
    const card = screen.getByTestId('lead-card-lead-1');
    expect(within(card).getByText('入驻中商户')).toBeTruthy();
    expect(within(card).getByText('张三 · 13800001111')).toBeTruthy();
    expect(screen.getByTestId('lead-converted-lead-2').textContent).toContain('m-9');

    fireEvent.click(within(card).getByRole('button', { name: '推进阶段' }));
    expect(await screen.findByText('推进阶段 · 入驻中商户')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认推进' }));
    await waitFor(() =>
      expect(apiMocks.advanceAgentLeadStage).toHaveBeenCalledWith('lead-1', {
        stage: 'contract_signed',
        note: undefined,
      }),
    );

    await waitFor(() => expect(screen.queryByText('推进阶段 · 入驻中商户')).toBeNull());
    const refreshedCard = await screen.findByTestId('lead-card-lead-1');
    fireEvent.click(within(refreshedCard).getByRole('button', { name: '转化入驻' }));
    expect(await screen.findByText('线索转化入驻 · 入驻中商户')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认转化' }));
    await waitFor(() =>
      expect(apiMocks.convertAgentLead).toHaveBeenCalledWith(
        'lead-1',
        expect.objectContaining({
          merchant_name: '入驻中商户',
          owner_phone: '13800001111',
          address: '人民路 1 号',
        }),
      ),
    );
  });

  it('线索新建：必填校验后提交 city_id 与商户名称', async () => {
    renderWithProviders(<LeadsPage />);
    await screen.findByTestId('leads-kanban');
    await waitFor(() => expect(apiMocks.listAgentCities).toHaveBeenCalled());
    fireEvent.click(screen.getByRole('button', { name: '新建线索' }));
    // 等待弹窗挂载及 effect 在单城市场景下自动回填 city_id
    await waitFor(() => expect(screen.getByLabelText('商户名称')).toBeTruthy());
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await expectValidationText('请输入商户名称');
    expect(apiMocks.createAgentLead).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('商户名称'), { target: { value: '新线索商户' } });
    fireEvent.change(screen.getByLabelText('联系人'), { target: { value: '李四' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() =>
      expect(apiMocks.createAgentLead).toHaveBeenCalledWith(
        expect.objectContaining({
          city_id: 'c-1',
          merchant_name: '新线索商户',
          contact_name: '李四',
        }),
      ),
    );
  });

  it('运营模板：列表展示、查看详情与确认发布', async () => {
    renderWithProviders(<TemplatesPage />);
    expect(await screen.findByText('晚市菜单 SOP')).toBeTruthy();
    expect(screen.getAllByText('菜单发布').length).toBeGreaterThan(0);
    expect(screen.getAllByText('平台通用').length).toBeGreaterThan(0);
    expect(screen.getAllByText('v1').length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole('button', { name: '查看' }));
    expect(await screen.findByText('模板详情 · 晚市菜单 SOP')).toBeTruthy();
    expect(screen.getByTestId('template-content')).toBeTruthy();
    expect(screen.getByTestId('template-content').textContent).toContain('按步骤执行');
    fireEvent.click(document.querySelector('.ant-drawer-close')!);

    fireEvent.click(screen.getByRole('button', { name: '发布' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认发布' }));
    await waitFor(() => expect(apiMocks.publishOperatingTemplate).toHaveBeenCalledWith('tpl-1'));
  });

  it('运营模板新建：通过表单创建平台草稿模板', async () => {
    renderWithProviders(<TemplatesPage />);
    await screen.findByText('晚市菜单 SOP');
    fireEvent.click(screen.getByRole('button', { name: '新建模板' }));
    expect(await screen.findByText('新建运营模板')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('模板标题'), { target: { value: '新模板' } });
    fireEvent.change(screen.getByLabelText('模板内容（Markdown）'), { target: { value: '模板正文' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() =>
      expect(apiMocks.createOperatingTemplate).toHaveBeenCalledWith(
        expect.objectContaining({
          title: '新模板',
          category: 'menu_publish',
          scope_type: 'platform',
          status: 'draft',
          content: '模板正文',
        }),
      ),
    );
  });

  it('培训任务：列表展示、更新完成反馈', async () => {
    renderWithProviders(<TrainingPage />);
    expect(await screen.findByText('SOP 培训')).toBeTruthy();
    expect(screen.getAllByText('待开始').length).toBeGreaterThan(0);
    expect(screen.getAllByText('示例商户').length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole('button', { name: '更新/反馈' }));
    expect(await screen.findByText('更新培训任务 · SOP 培训')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('完成反馈'), { target: { value: '已完成培训' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.patchAgentTrainingTask).toHaveBeenCalledWith('task-1', {
        feedback: { note: '已完成培训' },
      }),
    );
  });

  it('培训任务：下发时填写标题并选择归属商户', async () => {
    renderWithProviders(<TrainingPage />);
    await screen.findByText('SOP 培训');
    fireEvent.click(screen.getByRole('button', { name: '下发培训任务' }));
    await waitFor(() => expect(screen.getByLabelText('任务标题')).toBeTruthy());
    expect(screen.getByLabelText('归属商户')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('任务标题'), { target: { value: '新培训任务' } });
    const ownerSelect = screen.getByLabelText('归属商户');
    fireEvent.mouseDown(ownerSelect);
    const options = await screen.findAllByText('示例商户');
    fireEvent.click(options[options.length - 1]!);
    fireEvent.click(screen.getByRole('button', { name: '下发' }));
    await waitFor(() =>
      expect(apiMocks.createAgentTrainingTask).toHaveBeenCalledWith(
        expect.objectContaining({
          title: '新培训任务',
          owner_type: 'merchant',
          owner_id: 'm-1',
        }),
      ),
    );
  });

  it('巡检记录：列表与详情展示检查项，提交巡检调用创建接口', async () => {
    renderWithProviders(<InspectionsPage />);
    expect(await screen.findByText('示例商户')).toBeTruthy();
    expect(screen.getByText('95')).toBeTruthy();
    expect(screen.getByText('通过')).toBeTruthy();
    expect(screen.getByText('已提交')).toBeTruthy();
    expect(screen.getByText('2 项（1 项未通过）')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '查看' }));
    expect(await screen.findByText('巡检详情 · 示例商户')).toBeTruthy();
    expect(screen.getByText('证照公示')).toBeTruthy();
    expect(screen.getByText(/未更新价签/)).toBeTruthy();
    expect(screen.getByText('https://example.com/inspection.jpg')).toBeTruthy();
    fireEvent.click(document.querySelector('.ant-drawer-close')!);

    fireEvent.click(screen.getByRole('button', { name: '提交巡检' }));
    expect(await screen.findByText('提交巡检记录')).toBeTruthy();
    const merchantSelect = screen.getByLabelText('商户');
    fireEvent.mouseDown(merchantSelect);
    fireEvent.click(await screen.findByText('示例商户（m-1）'));
    fireEvent.change(screen.getByLabelText('巡检得分'), { target: { value: '88' } });
    fireEvent.change(screen.getByLabelText('巡检备注'), { target: { value: '门头整洁' } });
    fireEvent.click(screen.getByRole('button', { name: '提交' }));
    await waitFor(() =>
      expect(apiMocks.createAgentInspection).toHaveBeenCalledWith(
        expect.objectContaining({
          merchant_id: 'm-1',
          score: 88,
          note: '门头整洁',
          status: 'submitted',
        }),
      ),
    );
  });

  it('服务工单：列表展示、新建与处理状态流转', async () => {
    renderWithProviders(<TicketsPage />);
    expect(await screen.findByText('ST-001')).toBeTruthy();
    expect(screen.getByText('上菜慢')).toBeTruthy();
    expect(screen.getAllByText('投诉').length).toBeGreaterThan(0);
    expect(screen.getAllByText('高').length).toBeGreaterThan(0);
    expect(screen.getAllByText('待受理').length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole('button', { name: '新建工单' }));
    expect(await screen.findByText('新建服务工单')).toBeTruthy();
    const merchantSelect = screen.getByLabelText('商户');
    fireEvent.mouseDown(merchantSelect);
    fireEvent.click(await screen.findByText('示例商户（m-1）'));
    fireEvent.change(screen.getByLabelText('标题'), { target: { value: '新服务工单' } });
    fireEvent.change(screen.getByLabelText('详细描述'), { target: { value: '需要支持' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() =>
      expect(apiMocks.createAgentServiceTicket).toHaveBeenCalledWith(
        expect.objectContaining({
          merchant_id: 'm-1',
          type: 'complaint',
          priority: 'normal',
          title: '新服务工单',
          description: '需要支持',
        }),
      ),
    );

    await waitFor(() => expect(screen.queryByText('新建服务工单')).toBeNull());
    fireEvent.click(await screen.findByRole('button', { name: '处理' }));
    expect(await screen.findByText('处理工单 · ST-001')).toBeTruthy();
    const statusSelect = screen.getByLabelText('状态');
    fireEvent.mouseDown(statusSelect);
    fireEvent.click(await screen.findByText('处理中'));
    fireEvent.change(screen.getByLabelText('处理结果'), { target: { value: '已安排跟进' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.patchAgentServiceTicket).toHaveBeenCalledWith('st-1', {
        priority: 'high',
        status: 'in_progress',
        resolution: '已安排跟进',
      }),
    );
  });
});
