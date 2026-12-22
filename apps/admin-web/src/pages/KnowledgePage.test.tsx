// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import KnowledgePage from './KnowledgePage';

const apiMocks = vi.hoisted(() => ({
  listAdminKnowledgeEntries: vi.fn(),
  createKnowledgeEntry: vi.fn(),
  reviewKnowledgeEntry: vi.fn(),
  publishKnowledgeEntry: vi.fn(),
  archiveKnowledgeEntry: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const DRAFT = {
  id: 'k-draft',
  category: '经营技巧',
  title: '备货指南草稿',
  content: '草稿正文',
  tags: ['备货'],
  status: 'draft',
  version: 1,
  created_at: '2026-12-20T10:00:00Z',
  updated_at: '2026-12-20T10:00:00Z',
};
const IN_REVIEW = {
  id: 'k-review',
  category: '平台规则',
  title: 'AI 建议审核规范',
  content: '待审核正文',
  tags: ['AI', '审核'],
  status: 'in_review',
  version: 1,
  reviewed_by: 'u-admin',
  created_at: '2026-12-20T10:00:00Z',
  updated_at: '2026-12-21T10:00:00Z',
};
const PUBLISHED = {
  id: 'k-pub',
  category: '经营技巧',
  title: '发布时机指南',
  content: '已发布正文',
  status: 'published',
  version: 2,
  published_at: '2026-12-21T10:00:00Z',
  created_at: '2026-12-20T10:00:00Z',
  updated_at: '2026-12-21T10:00:00Z',
};
const ARCHIVED = {
  id: 'k-arch',
  category: '归档分类',
  title: '历史条目',
  content: '归档正文',
  status: 'archived',
  version: 1,
  created_at: '2026-12-01T10:00:00Z',
  updated_at: '2026-12-02T10:00:00Z',
};

function pageOf<T>(items: T[]) {
  return { items, page: 1, page_size: 10, total: items.length };
}

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <KnowledgePage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('KnowledgePage 知识条目管理（草稿→审核→发布→归档）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.listAdminKnowledgeEntries.mockResolvedValue(
      pageOf([DRAFT, IN_REVIEW, PUBLISHED, ARCHIVED]),
    );
    apiMocks.createKnowledgeEntry.mockResolvedValue({
      ...DRAFT,
      id: 'k-new',
      title: '新建条目',
    });
    apiMocks.reviewKnowledgeEntry.mockImplementation(async (id: string, input: { resolution: string }) => ({
      ...(id === 'k-draft' ? DRAFT : IN_REVIEW),
      status: input.resolution === 'approve' ? 'in_review' : 'draft',
    }));
    apiMocks.publishKnowledgeEntry.mockResolvedValue({ ...IN_REVIEW, status: 'published', version: 2 });
    apiMocks.archiveKnowledgeEntry.mockResolvedValue({ ...PUBLISHED, status: 'archived' });
  });

  afterEach(() => {
    cleanup();
  });

  it('展示生命周期说明、列表、状态标签与当前状态可用操作', async () => {
    renderPage();
    expect(await screen.findByTestId('knowledge-page')).toBeTruthy();
    expect(await screen.findByText('备货指南草稿')).toBeTruthy();
    expect(screen.getByText('生命周期：草稿 → 审核 → 发布 → 归档')).toBeTruthy();
    expect(screen.getByTestId('knowledge-status-k-draft').textContent).toBe('草稿');
    expect(screen.getByTestId('knowledge-status-k-review').textContent).toBe('待审核');
    expect(screen.getByTestId('knowledge-status-k-pub').textContent).toBe('已发布');
    expect(screen.getByTestId('knowledge-status-k-arch').textContent).toBe('已归档');

    // 草稿：提交审核 + 归档；待审核：发布 + 驳回 + 归档；已发布：归档；已归档：无操作
    expect(screen.getByTestId('knowledge-submit-k-draft')).toBeTruthy();
    expect(screen.getByTestId('knowledge-archive-k-draft')).toBeTruthy();
    expect(screen.getByTestId('knowledge-publish-k-review')).toBeTruthy();
    expect(screen.getByTestId('knowledge-reject-k-review')).toBeTruthy();
    expect(screen.getByTestId('knowledge-archive-k-pub')).toBeTruthy();
    expect(screen.queryByTestId('knowledge-publish-k-pub')).toBeNull();
    expect(screen.queryByTestId('knowledge-archive-k-arch')).toBeNull();
    expect(apiMocks.listAdminKnowledgeEntries).toHaveBeenCalledWith({
      page: 1,
      pageSize: 10,
      status: undefined,
    });
  });

  it('新建知识条目：表单校验、标签解析提交并刷新列表', async () => {
    renderPage();
    await screen.findByText('备货指南草稿');
    fireEvent.click(screen.getByTestId('knowledge-create-open'));
    expect(await screen.findByLabelText('标题')).toBeTruthy();

    // 必填校验
    fireEvent.click(screen.getByRole('button', { name: '创建条目' }));
    expect(await screen.findByText('请填写分类')).toBeTruthy();
    expect(await screen.findByText('请填写标题')).toBeTruthy();
    expect(await screen.findByText('请填写内容')).toBeTruthy();
    expect(apiMocks.createKnowledgeEntry).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('分类'), { target: { value: ' 经营技巧 ' } });
    fireEvent.change(screen.getByLabelText('标题'), { target: { value: ' 夜宵备货清单 ' } });
    fireEvent.change(screen.getByLabelText('内容'), { target: { value: ' 正文内容 ' } });
    fireEvent.change(screen.getByLabelText('标签（可选，逗号分隔）'), {
      target: { value: '备货, 发布时机，备货' },
    });
    fireEvent.click(screen.getByRole('button', { name: '创建条目' }));

    await waitFor(() =>
      expect(apiMocks.createKnowledgeEntry).toHaveBeenCalledWith({
        category: '经营技巧',
        title: '夜宵备货清单',
        content: '正文内容',
        tags: ['备货', '发布时机'],
      }),
    );
    await waitFor(() => expect(apiMocks.listAdminKnowledgeEntries).toHaveBeenCalledTimes(2));
  });

  it('标签校验失败（单个标签超长）不发请求', async () => {
    renderPage();
    await screen.findByText('备货指南草稿');
    fireEvent.click(screen.getByTestId('knowledge-create-open'));
    await screen.findByLabelText('标题');
    fireEvent.change(screen.getByLabelText('分类'), { target: { value: '分类' } });
    fireEvent.change(screen.getByLabelText('标题'), { target: { value: '标题' } });
    fireEvent.change(screen.getByLabelText('内容'), { target: { value: '内容' } });
    fireEvent.change(screen.getByLabelText('标签（可选，逗号分隔）'), {
      target: { value: 'a'.repeat(33) },
    });
    fireEvent.click(screen.getByRole('button', { name: '创建条目' }));
    await waitFor(() => expect(screen.getByText('单个标签长度不能超过 32')).toBeTruthy(), {
      timeout: 5000,
      interval: 50,
    });
    expect(apiMocks.createKnowledgeEntry).not.toHaveBeenCalled();
  });

  it('草稿提交审核：可选审核说明，调用 reviewKnowledgeEntry(approve)', async () => {
    renderPage();
    await screen.findByText('备货指南草稿');
    fireEvent.click(screen.getByTestId('knowledge-submit-k-draft'));
    expect(await screen.findByText('提交审核 · 备货指南草稿')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('审核说明（可选）'), {
      target: { value: '内容完整，进入发布审核' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认提交审核' }));
    await waitFor(() =>
      expect(apiMocks.reviewKnowledgeEntry).toHaveBeenCalledWith('k-draft', {
        resolution: 'approve',
        note: '内容完整，进入发布审核',
      }),
    );
  });

  it('待审核驳回：驳回原因必填，提交后调用 reviewKnowledgeEntry(reject)', async () => {
    renderPage();
    await screen.findByText('AI 建议审核规范');
    fireEvent.click(screen.getByTestId('knowledge-reject-k-review'));
    expect(await screen.findByText('驳回退回草稿 · AI 建议审核规范')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    // AntD Form 的校验在点击后异步执行，全量并发运行时留出更宽的等待时间，避免时序抖动。
    await waitFor(() => expect(screen.getByText('请填写驳回原因')).toBeTruthy(), {
      timeout: 5000,
      interval: 50,
    });
    expect(apiMocks.reviewKnowledgeEntry).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('驳回原因'), { target: { value: '缺少证据口径说明' } });
    await waitFor(() => expect(screen.queryByText('请填写驳回原因')).toBeNull(), {
      timeout: 5000,
      interval: 50,
    });
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    await waitFor(() =>
      expect(apiMocks.reviewKnowledgeEntry).toHaveBeenCalledWith('k-review', {
        resolution: 'reject',
        note: '缺少证据口径说明',
      }),
    );
  });

  it('待审核发布：确认后调用 publishKnowledgeEntry', async () => {
    renderPage();
    await screen.findByText('AI 建议审核规范');
    fireEvent.click(screen.getByTestId('knowledge-publish-k-review'));
    expect(await screen.findByText('发布知识条目 · AI 建议审核规范')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认发布' }));
    await waitFor(() => expect(apiMocks.publishKnowledgeEntry).toHaveBeenCalledWith('k-review'));
  });

  it('已发布归档：确认后调用 archiveKnowledgeEntry', async () => {
    renderPage();
    await screen.findByText('发布时机指南');
    fireEvent.click(screen.getByTestId('knowledge-archive-k-pub'));
    expect(await screen.findByText('归档知识条目 · 发布时机指南')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认归档' }));
    await waitFor(() => expect(apiMocks.archiveKnowledgeEntry).toHaveBeenCalledWith('k-pub'));
  });

  it('操作失败时在弹窗内展示错误码与提示，且不关闭弹窗', async () => {
    apiMocks.publishKnowledgeEntry.mockRejectedValue(
      new ApiError({
        code: 'INVALID_STATE_TRANSITION',
        status: 409,
        message: '当前状态不可发布',
      }),
    );
    renderPage();
    await screen.findByText('AI 建议审核规范');
    fireEvent.click(screen.getByTestId('knowledge-publish-k-review'));
    fireEvent.click(await screen.findByRole('button', { name: '确认发布' }));
    expect(await screen.findByTestId('api-error-alert')).toBeTruthy();
    expect(screen.getByText('INVALID_STATE_TRANSITION')).toBeTruthy();
    expect(screen.getByText('发布知识条目 · AI 建议审核规范')).toBeTruthy();
  });

  it('接口未接入（NOT_IMPLEMENTED）时展示能力提示且不崩溃', async () => {
    apiMocks.listAdminKnowledgeEntries.mockRejectedValue(
      new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 }),
    );
    renderPage();
    expect(await screen.findByText('知识条目接口尚未接入')).toBeTruthy();
    expect(screen.getByTestId('knowledge-create-open')).toBeTruthy();
  });

  it('功能开关关闭（FEATURE_DISABLED）时展示开关提示', async () => {
    apiMocks.listAdminKnowledgeEntries.mockRejectedValue(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        details: { feature_key: 'content.knowledge' },
      }),
    );
    renderPage();
    expect(await screen.findByTestId('capability-feature-disabled')).toBeTruthy();
    expect(screen.getByText('功能开关：content.knowledge')).toBeTruthy();
  });
});
