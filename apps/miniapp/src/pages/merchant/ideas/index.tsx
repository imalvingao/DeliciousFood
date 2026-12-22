import { useCallback, useEffect, useState } from 'react';
import { View, Text } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import { IDEA_STATUS_LABELS, formatDateTime, formatYuan, statusLabel } from '../../../config/merchant';
import { getRoute } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isFeatureUnavailableError,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  acceptIdea,
  launchIdea,
  listMerchantIdeas,
  rejectIdea,
  replyIdea,
  trialIdea,
  type CoCreationIdea,
} from '../../../services/merchant-content';
import { listDishes, type Dish } from '../../../services/merchant-trade';
import './index.css';

const route = getRoute('pages/merchant/ideas/index');

function IdeasContent() {
  const auth = useAuth();
  const [ideas, setIdeas] = useState<CoCreationIdea[]>([]);
  const [dishes, setDishes] = useState<Dish[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [successMessage, setSuccessMessage] = useState('');
  const [replyInputs, setReplyInputs] = useState<Record<string, string>>({});
  const [noteInputs, setNoteInputs] = useState<Record<string, string>>({});
  const [dishInputs, setDishInputs] = useState<Record<string, string>>({});
  const [consentInputs, setConsentInputs] = useState<Record<string, string>>({});

  const handleFailure = useCallback(
    (caught: unknown) => {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      setError(describeApiError(caught));
    },
    [auth],
  );

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [ideaPage, dishPage] = await Promise.all([
        listMerchantIdeas({ page: 1, page_size: 30 }),
        listDishes({ page: 1, page_size: 50 }).catch(() => ({ items: [] as Dish[] })),
      ]);
      setIdeas(Array.isArray(ideaPage.items) ? ideaPage.items : []);
      setDishes(Array.isArray(dishPage.items) ? dishPage.items : []);
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setLoading(false);
    }
  }, [handleFailure]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  async function perform(actionKey: string, fn: () => Promise<void>) {
    if (busyAction) {
      return;
    }
    setBusyAction(actionKey);
    setError(null);
    setSuccessMessage('');
    try {
      await fn();
    } catch (caught) {
      if (isFeatureUnavailableError(caught) && !isSessionExpiredError(caught)) {
        const display = describeApiError(caught);
        setError({
          ...display,
          message: display.code === 'FEATURE_DISABLED' ? `共创功能未开启：${display.message}` : display.message,
        });
        return;
      }
      handleFailure(caught);
    } finally {
      setBusyAction(null);
    }
  }

  function updateIdea(updated: CoCreationIdea) {
    setIdeas((prev) => prev.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)));
  }

  const handleReply = (idea: CoCreationIdea) =>
    perform(`reply-${idea.id}`, async () => {
      const content = (replyInputs[idea.id] ?? '').trim();
      if (!content) {
        setError({ code: 'VALIDATION_FAILED', message: '请填写回复内容', fieldErrors: [] });
        return;
      }
      const updated = await replyIdea(idea.id, content);
      updateIdea(updated);
      setReplyInputs((prev) => ({ ...prev, [idea.id]: '' }));
      setSuccessMessage(`已回复提议：${updated.title}`);
    });

  const handleTransition = (idea: CoCreationIdea, action: 'accept' | 'reject' | 'trial') =>
    perform(`${action}-${idea.id}`, async () => {
      const note = (noteInputs[idea.id] ?? '').trim();
      const updated =
        action === 'accept'
          ? await acceptIdea(idea.id, note || undefined)
          : action === 'reject'
            ? await rejectIdea(idea.id, note || undefined)
            : await trialIdea(idea.id, note || undefined);
      updateIdea(updated);
      setSuccessMessage(`提议状态已更新：${statusLabel(IDEA_STATUS_LABELS, updated.status)}`);
    });

  const handleLaunch = (idea: CoCreationIdea) =>
    perform(`launch-${idea.id}`, async () => {
      const dishId = (dishInputs[idea.id] ?? '').trim();
      const consent = (consentInputs[idea.id] ?? '').trim();
      if (!dishId) {
        setError({ code: 'VALIDATION_FAILED', message: '请填写上架关联的菜品 ID', fieldErrors: [] });
        return;
      }
      if (!consent) {
        setError({ code: 'VALIDATION_FAILED', message: '请填写命名/授权同意记录', fieldErrors: [] });
        return;
      }
      const updated = await launchIdea(idea.id, {
        dish_id: dishId,
        consent_record: consent,
        note: (noteInputs[idea.id] ?? '').trim() || undefined,
      });
      updateIdea(updated);
      setSuccessMessage(`提议已上架并关联菜品 ${updated.launched_dish_id ?? dishId}`);
    });

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-ideas-page"
      description="处理顾客共创提议：回复、采纳、拒绝、标记试做、上架并关联菜品（需填写命名授权/同意记录）。"
    >
      {loading ? (
        <Text className="merchant-status" data-testid="ideas-loading">
          加载中…
        </Text>
      ) : null}
      {error ? (
        <Notice variant="error" title="操作未完成" message={error.message} code={error.code} testId="ideas-error" />
      ) : null}
      {successMessage ? (
        <Notice variant="success" title="操作成功" message={successMessage} testId="ideas-success" />
      ) : null}

      <View className="merchant-card" data-testid="ideas-dishes-card">
        <Text className="merchant-card__title">菜品库参考（上架关联用）</Text>
        {dishes.length === 0 ? (
          <Text className="merchant-status" data-testid="ideas-dishes-empty">
            暂无菜品，请先到场次编辑页新增菜品
          </Text>
        ) : (
          dishes.map((dish) => (
            <Text key={dish.id} className="merchant-row__desc" data-testid={`idea-ref-dish-${dish.id}`}>
              {dish.name} · {formatYuan(dish.price_fen)} · ID：{dish.id}
            </Text>
          ))
        )}
      </View>

      <View className="merchant-card" data-testid="ideas-list-card">
        <View className="merchant-actions">
          <Text className="merchant-card__title">共创提议列表</Text>
          <AppButton
            label="刷新"
            variant="secondary"
            testId="ideas-refresh"
            disabled={Boolean(busyAction)}
            onClick={() => void loadData()}
          />
        </View>
        {ideas.length === 0 && !loading ? (
          <Text className="merchant-status" data-testid="ideas-empty">
            暂无顾客共创提议
          </Text>
        ) : (
          ideas.map((idea) => (
            <View key={idea.id} className="merchant-row" data-testid={`idea-${idea.id}`}>
              <Text className="merchant-row__title">
                {idea.title} · {statusLabel(IDEA_STATUS_LABELS, idea.status)}
              </Text>
              {idea.description ? <Text className="merchant-row__desc">{idea.description}</Text> : null}
              <Text className="merchant-row__desc">
                票数 {idea.vote_count ?? 0} · 评论 {idea.comment_count ?? 0}
                {idea.created_at ? ` · 提交时间 ${formatDateTime(idea.created_at)}` : ''}
                {idea.launched_dish_id ? ` · 已关联菜品 ${idea.launched_dish_id}` : ''}
              </Text>
              {idea.merchant_reply ? (
                <Text className="merchant-row__desc">商户回复：{idea.merchant_reply}</Text>
              ) : null}
              <FieldInput
                label={`回复内容 ${idea.title}`}
                value={replyInputs[idea.id] ?? ''}
                onChange={(value) => setReplyInputs((prev) => ({ ...prev, [idea.id]: value }))}
                placeholder="回复顾客提议"
                testId={`idea-reply-input-${idea.id}`}
              />
              <AppButton
                label="回复提议"
                variant="secondary"
                testId={`idea-reply-${idea.id}`}
                disabled={Boolean(busyAction)}
                onClick={() => void handleReply(idea)}
              />
              <FieldInput
                label={`处理备注 ${idea.title}`}
                value={noteInputs[idea.id] ?? ''}
                onChange={(value) => setNoteInputs((prev) => ({ ...prev, [idea.id]: value }))}
                placeholder="选填备注"
                testId={`idea-note-${idea.id}`}
              />
              <View className="merchant-actions">
                <AppButton
                  label="采纳"
                  testId={`idea-accept-${idea.id}`}
                  disabled={Boolean(busyAction)}
                  onClick={() => void handleTransition(idea, 'accept')}
                />
                <AppButton
                  label="拒绝"
                  variant="danger"
                  testId={`idea-reject-${idea.id}`}
                  disabled={Boolean(busyAction)}
                  onClick={() => void handleTransition(idea, 'reject')}
                />
                <AppButton
                  label="标记试做"
                  variant="secondary"
                  testId={`idea-trial-${idea.id}`}
                  disabled={Boolean(busyAction)}
                  onClick={() => void handleTransition(idea, 'trial')}
                />
              </View>
              <FieldInput
                label={`关联菜品 ID ${idea.title}`}
                value={dishInputs[idea.id] ?? idea.launched_dish_id ?? ''}
                onChange={(value) => setDishInputs((prev) => ({ ...prev, [idea.id]: value }))}
                placeholder="填写菜品 ID"
                testId={`idea-dish-${idea.id}`}
              />
              <FieldInput
                label={`授权同意记录 ${idea.title}`}
                value={consentInputs[idea.id] ?? ''}
                onChange={(value) => setConsentInputs((prev) => ({ ...prev, [idea.id]: value }))}
                placeholder="填写命名/授权同意记录"
                testId={`idea-consent-${idea.id}`}
              />
              <AppButton
                label="上架并关联菜品"
                testId={`idea-launch-${idea.id}`}
                disabled={Boolean(busyAction)}
                onClick={() => void handleLaunch(idea)}
              />
            </View>
          ))
        )}
      </View>
    </MerchantPageShell>
  );
}

/**
 * 提议管理（T13，商户老板专属）：回复 / 采纳 / 拒绝 / 试做 / 上架并关联菜品（需授权同意记录）。
 */
export default function MerchantIdeasPage() {
  return (
    <RouteGuard route={route}>
      <IdeasContent />
    </RouteGuard>
  );
}
