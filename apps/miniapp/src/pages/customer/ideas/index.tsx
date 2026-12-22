import { useCallback, useEffect, useState } from 'react';
import { View, Text, Input, Textarea } from '@tarojs/components';
import { useRouter } from '@tarojs/taro';
import AppButton from '../../../components/AppButton';
import CustomerErrorNotice from '../../../components/CustomerErrorNotice';
import Notice from '../../../components/Notice';
import {
  describeCustomerError,
  hasFieldErrors,
  ideaStatusLabel,
  IDEA_PROGRESS_STEPS,
  validateIdeaForm,
  type CustomerErrorDisplay,
  type FieldErrors,
} from '../../../config/customer-flow';
import { HOME_ROUTE_PATH } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  commentIdea,
  createIdea,
  fetchIdeas,
  unvoteIdea,
  voteIdea,
  type CoCreationIdea,
  type IdeaComment,
} from '../../../services/customer';
import { safeNavigate } from '../../../services/navigation';
import './index.css';

function trimParam(value?: string): string | undefined {
  const trimmed = (value ?? '').trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

function progressIndex(status: string): number {
  if (status === 'launched') return 3;
  if (status === 'trial') return 2;
  if (status === 'accepted') return 1;
  return 0;
}

/**
 * 顾客共创提议页（T12）：
 * 提议列表 / 提交提议 / 投票与取消投票 / 评论 / 商户回复与进度展示。
 */
export default function CustomerIdeas() {
  const router = useRouter<{ merchant_id?: string }>();
  const merchantIdParam = trimParam(router.params?.merchant_id);
  const auth = useAuth();

  const [merchantId, setMerchantId] = useState(merchantIdParam ?? '');
  const [ideas, setIdeas] = useState<CoCreationIdea[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<CustomerErrorDisplay | null>(null);

  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [creating, setCreating] = useState(false);

  const [busyId, setBusyId] = useState<string | null>(null);
  const [actionError, setActionError] = useState<CustomerErrorDisplay | null>(null);
  const [actionSuccess, setActionSuccess] = useState<string | null>(null);
  const [createError, setCreateError] = useState<CustomerErrorDisplay | null>(null);

  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [commentText, setCommentText] = useState('');
  const [commentsById, setCommentsById] = useState<Record<string, IdeaComment[]>>({});
  const [commentError, setCommentError] = useState<CustomerErrorDisplay | null>(null);

  const loadIdeas = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const page = await fetchIdeas({ merchant_id: merchantIdParam, page: 1, page_size: 50 });
      setIdeas(page.items ?? []);
    } catch (caught) {
      setIdeas([]);
      setLoadError(describeCustomerError(caught));
    } finally {
      setLoading(false);
    }
  }, [merchantIdParam]);

  useEffect(() => {
    void loadIdeas();
  }, [loadIdeas]);

  const handleCreate = async () => {
    if (creating) return;
    const errors = validateIdeaForm({ merchantId, title, description });
    setFieldErrors(errors);
    if (hasFieldErrors(errors)) {
      return;
    }
    setCreating(true);
    setCreateError(null);
    setActionSuccess(null);
    try {
      const created = await createIdea({
        merchant_id: merchantId.trim(),
        title: title.trim(),
        description: description.trim(),
      });
      setIdeas((prev) => [created, ...prev.filter((item) => item.id !== created.id)]);
      setTitle('');
      setDescription('');
      setActionSuccess('提议已提交');
    } catch (caught) {
      setCreateError(describeCustomerError(caught));
    } finally {
      setCreating(false);
    }
  };

  const handleVote = async (idea: CoCreationIdea) => {
    if (busyId) return;
    setBusyId(idea.id);
    setActionError(null);
    setActionSuccess(null);
    try {
      if (idea.voted_by_me) {
        await unvoteIdea(idea.id);
        setIdeas((prev) =>
          prev.map((item) =>
            item.id === idea.id
              ? {
                  ...item,
                  voted_by_me: false,
                  vote_count: Math.max((item.vote_count ?? 0) - 1, 0),
                }
              : item,
          ),
        );
        setActionSuccess('已取消投票');
      } else {
        const updated = await voteIdea(idea.id);
        setIdeas((prev) => prev.map((item) => (item.id === idea.id ? { ...item, ...updated } : item)));
        setActionSuccess('投票成功');
      }
    } catch (caught) {
      setActionError(describeCustomerError(caught));
    } finally {
      setBusyId(null);
    }
  };

  const toggleComments = (ideaId: string) => {
    setCommentError(null);
    setExpandedId((prev) => (prev === ideaId ? null : ideaId));
  };

  const handleComment = async (idea: CoCreationIdea) => {
    const text = commentText.trim();
    if (!text) {
      setCommentError({ code: 'VALIDATION_ERROR', message: '请填写评论内容', fieldErrors: [], retryable: false });
      return;
    }
    if (busyId) return;
    setBusyId(idea.id);
    setCommentError(null);
    setActionError(null);
    setActionSuccess(null);
    try {
      const comment = await commentIdea(idea.id, { content: text });
      setCommentsById((prev) => ({
        ...prev,
        [idea.id]: [comment, ...(prev[idea.id] ?? [])],
      }));
      setIdeas((prev) =>
        prev.map((item) =>
          item.id === idea.id ? { ...item, comment_count: (item.comment_count ?? 0) + 1 } : item,
        ),
      );
      setCommentText('');
      setActionSuccess('评论已提交');
    } catch (caught) {
      setCommentError(describeCustomerError(caught));
    } finally {
      setBusyId(null);
    }
  };

  const goLogin = () => {
    const query = merchantId ? `?login=1&merchant_id=${encodeURIComponent(merchantId)}` : '?login=1';
    safeNavigate(`/${HOME_ROUTE_PATH}${query}`);
  };

  return (
    <View className="ideas" data-testid="customer-ideas">
      <View className="ideas__header">
        <Text className="ideas__title">共创提议</Text>
        <AppButton label="刷新" variant="secondary" testId="refresh-ideas" onClick={() => void loadIdeas()} />
      </View>

      {auth.status !== 'authenticated' && auth.status !== 'checking' ? (
        <View className="ideas__card" data-testid="ideas-login-guidance">
          <Notice
            variant="info"
            message="当前可浏览公开提议；登录后可提交提议、投票与评论。"
          />
          <AppButton label="去登录" testId="ideas-login-entry" onClick={goLogin} />
        </View>
      ) : null}

      {actionError ? <CustomerErrorNotice display={actionError} title="操作失败" /> : null}
      {actionSuccess ? <Notice variant="success" message={actionSuccess} testId="idea-action-success" /> : null}

      <View className="ideas__card" data-testid="idea-create-form">
        <Text className="ideas__section-title">提交新提议</Text>
        {!merchantIdParam ? (
          <View className="ideas__field">
            <Text className="ideas__label">商户 ID</Text>
            <Input
              className="ideas__input"
              name="merchant_id"
              value={merchantId}
              placeholder="请输入商户 ID"
              nativeProps={{ 'aria-label': '商户 ID', 'data-testid': 'idea-merchant-id-input' }}
              onInput={(event) => {
                setMerchantId(event.detail.value);
                setFieldErrors((prev) => {
                  const next = { ...prev };
                  delete next.merchant_id;
                  return next;
                });
              }}
            />
            {fieldErrors.merchant_id ? (
              <Text className="ideas__field-error" data-testid="field-error-merchant_id">
                {fieldErrors.merchant_id}
              </Text>
            ) : null}
          </View>
        ) : (
          <Text className="ideas__meta">所属商户：{merchantIdParam}</Text>
        )}
        <View className="ideas__field">
          <Text className="ideas__label">提议标题</Text>
          <Input
            className="ideas__input"
            name="title"
            value={title}
            placeholder="例如：增加低辣锅底"
            maxlength={200}
            nativeProps={{ 'aria-label': '提议标题', 'data-testid': 'idea-title-input' }}
            onInput={(event) => {
              setTitle(event.detail.value);
              setFieldErrors((prev) => {
                const next = { ...prev };
                delete next.title;
                return next;
              });
            }}
          />
          {fieldErrors.title ? (
            <Text className="ideas__field-error" data-testid="field-error-title">
              {fieldErrors.title}
            </Text>
          ) : null}
        </View>
        <View className="ideas__field">
          <Text className="ideas__label">提议说明</Text>
          <Textarea
            className="ideas__textarea"
            value={description}
            placeholder="说明你的想法与建议"
            maxlength={2000}
            nativeProps={{ 'aria-label': '提议说明', 'data-testid': 'idea-description-input' }}
            onInput={(event) => {
              setDescription(event.detail.value);
              setFieldErrors((prev) => {
                const next = { ...prev };
                delete next.description;
                return next;
              });
            }}
          />
          {fieldErrors.description ? (
            <Text className="ideas__field-error" data-testid="field-error-description">
              {fieldErrors.description}
            </Text>
          ) : null}
        </View>
        {createError ? <CustomerErrorNotice display={createError} title="提交提议失败" /> : null}
        <AppButton
          label={creating ? '提交中…' : '提交提议'}
          testId="idea-submit"
          disabled={creating}
          onClick={() => void handleCreate()}
        />
      </View>

      {loading ? (
        <View className="ideas__card" data-testid="ideas-loading">
          <Text className="ideas__status">正在加载共创提议…</Text>
        </View>
      ) : null}
      {loadError ? (
        <CustomerErrorNotice display={loadError} title="提议列表加载失败" onRetry={() => void loadIdeas()} />
      ) : null}
      {!loading && !loadError && ideas.length === 0 ? (
        <View className="ideas__card" data-testid="ideas-empty">
          <Text className="ideas__status">暂无共创提议，欢迎提交第一个想法。</Text>
        </View>
      ) : null}

      {ideas.map((idea) => {
        const comments = commentsById[idea.id] ?? [];
        const expanded = expandedId === idea.id;
        const currentStep = progressIndex(idea.status);
        return (
          <View key={idea.id} className="ideas__card" data-testid="idea-item">
            <View className="ideas__row">
              <Text className="ideas__idea-title">{idea.title}</Text>
              <Text className="ideas__status-tag" data-testid="idea-status">
                {ideaStatusLabel(idea.status)}
              </Text>
            </View>
            {idea.description ? <Text className="ideas__meta">{idea.description}</Text> : null}
            <Text className="ideas__meta" data-testid="idea-counts">
              票数：{idea.vote_count ?? 0}；评论：{idea.comment_count ?? 0}
            </Text>
            {idea.merchant_reply ? (
              <View className="ideas__reply" data-testid="idea-merchant-reply">
                <Text className="ideas__meta">商户回复：{idea.merchant_reply}</Text>
              </View>
            ) : null}
            <View className="ideas__progress" data-testid="idea-progress">
              {IDEA_PROGRESS_STEPS.map((step, index) => (
                <Text
                  key={step}
                  className={`ideas__progress-step ${
                    index <= currentStep && idea.status !== 'rejected' && idea.status !== 'archived'
                      ? 'ideas__progress-step--done'
                      : ''
                  }`}
                >
                  {ideaStatusLabel(step)}
                </Text>
              ))}
            </View>
            <View className="ideas__actions">
              <AppButton
                label={idea.voted_by_me ? '已投票（点击取消）' : '投票支持'}
                variant={idea.voted_by_me ? 'secondary' : 'primary'}
                testId="idea-vote"
                disabled={busyId === idea.id}
                onClick={() => void handleVote(idea)}
              />
              <AppButton
                label={expanded ? '收起评论' : `评论（${idea.comment_count ?? 0}）`}
                variant="secondary"
                testId="idea-comments-toggle"
                onClick={() => toggleComments(idea.id)}
              />
            </View>
            {expanded ? (
              <View className="ideas__comments" data-testid="idea-comment-panel">
                <Text className="ideas__section-title">发表评论</Text>
                <Textarea
                  className="ideas__textarea"
                  value={commentText}
                  placeholder="写下你的评论"
                  maxlength={1000}
                  nativeProps={{ 'aria-label': '评论内容', 'data-testid': 'idea-comment-input' }}
                  onInput={(event) => setCommentText(event.detail.value)}
                />
                {commentError ? <CustomerErrorNotice display={commentError} title="评论失败" /> : null}
                <AppButton
                  label={busyId === idea.id ? '提交中…' : '提交评论'}
                  testId="idea-comment-submit"
                  disabled={busyId === idea.id}
                  onClick={() => void handleComment(idea)}
                />
                {comments.length > 0 ? (
                  <View className="ideas__comment-list" data-testid="idea-my-comments">
                    {comments.map((comment) => (
                      <Text key={comment.id} className="ideas__meta" data-testid="idea-my-comment">
                        我的评论：{comment.content}
                      </Text>
                    ))}
                  </View>
                ) : null}
              </View>
            ) : null}
          </View>
        );
      })}
    </View>
  );
}
