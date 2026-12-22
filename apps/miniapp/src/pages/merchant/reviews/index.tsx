import { useCallback, useEffect, useState } from 'react';
import { View, Text } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import { REVIEW_STATUS_LABELS, formatDateTime, statusLabel } from '../../../config/merchant';
import { getRoute } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isFeatureUnavailableError,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  listMerchantReviews,
  replyReview,
  reportReview,
  type Review,
} from '../../../services/merchant-content';
import './index.css';

const route = getRoute('pages/merchant/reviews/index');

function ReviewsContent() {
  const auth = useAuth();
  const [reviews, setReviews] = useState<Review[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [successMessage, setSuccessMessage] = useState('');
  const [replyInputs, setReplyInputs] = useState<Record<string, string>>({});
  const [reportInputs, setReportInputs] = useState<Record<string, string>>({});
  const [reported, setReported] = useState<Record<string, string>>({});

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

  const loadReviews = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const page = await listMerchantReviews({ page: 1, page_size: 30 });
      setReviews(Array.isArray(page.items) ? page.items : []);
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setLoading(false);
    }
  }, [handleFailure]);

  useEffect(() => {
    void loadReviews();
  }, [loadReviews]);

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
          message:
            display.code === 'FEATURE_DISABLED' ? `评价功能未开启：${display.message}` : display.message,
        });
        return;
      }
      handleFailure(caught);
    } finally {
      setBusyAction(null);
    }
  }

  const handleReply = (review: Review) =>
    perform(`reply-${review.id}`, async () => {
      const content = (replyInputs[review.id] ?? '').trim();
      if (!content) {
        setError({ code: 'VALIDATION_FAILED', message: '请填写评价回复内容', fieldErrors: [] });
        return;
      }
      const updated = await replyReview(review.id, content);
      setReviews((prev) => prev.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)));
      setReplyInputs((prev) => ({ ...prev, [review.id]: '' }));
      setSuccessMessage('评价回复已提交');
    });

  const handleReport = (review: Review) =>
    perform(`report-${review.id}`, async () => {
      const reason = (reportInputs[review.id] ?? '').trim();
      if (!reason) {
        setError({ code: 'VALIDATION_FAILED', message: '请填写举报原因', fieldErrors: [] });
        return;
      }
      await reportReview(review.id, reason);
      setReported((prev) => ({ ...prev, [review.id]: reason }));
      setReportInputs((prev) => ({ ...prev, [review.id]: '' }));
      setSuccessMessage('举报已提交，平台将进行审核');
    });

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-reviews-page"
      description="查看顾客评价并回复；对违规评价可提交举报（进入平台审核）。"
    >
      {loading ? (
        <Text className="merchant-status" data-testid="reviews-loading">
          加载中…
        </Text>
      ) : null}
      {error ? (
        <Notice
          variant="error"
          title="操作未完成"
          message={error.message}
          code={error.code}
          testId="reviews-error"
        />
      ) : null}
      {successMessage ? (
        <Notice variant="success" title="操作成功" message={successMessage} testId="reviews-success" />
      ) : null}

      <View className="merchant-card" data-testid="reviews-list-card">
        <View className="merchant-actions">
          <Text className="merchant-card__title">顾客评价</Text>
          <AppButton
            label="刷新"
            variant="secondary"
            testId="reviews-refresh"
            disabled={Boolean(busyAction)}
            onClick={() => void loadReviews()}
          />
        </View>
        {reviews.length === 0 && !loading ? (
          <Text className="merchant-status" data-testid="reviews-empty">
            暂无顾客评价
          </Text>
        ) : (
          reviews.map((review) => (
            <View key={review.id} className="merchant-row" data-testid={`review-${review.id}`}>
              <Text className="merchant-row__title">
                评分 {review.rating}/5 · {statusLabel(REVIEW_STATUS_LABELS, review.status)}
              </Text>
              <Text className="merchant-row__desc">评价内容：{review.content || '（无文字内容）'}</Text>
              <Text className="merchant-row__desc">
                订单 {review.booking_id}
                {review.created_at ? ` · 评价时间 ${formatDateTime(review.created_at)}` : ''}
              </Text>
              {review.reply ? (
                <Text className="merchant-row__desc" data-testid={`review-reply-display-${review.id}`}>
                  已有回复：{review.reply}
                  {review.replied_at ? `（${formatDateTime(review.replied_at)}）` : ''}
                </Text>
              ) : null}
              <FieldInput
                label={`评价回复 ${review.id}`}
                value={replyInputs[review.id] ?? ''}
                onChange={(value) => setReplyInputs((prev) => ({ ...prev, [review.id]: value }))}
                placeholder="输入回复内容"
                testId={`review-reply-input-${review.id}`}
              />
              <View className="merchant-actions">
                <AppButton
                  label="回复评价"
                  testId={`review-reply-${review.id}`}
                  disabled={Boolean(busyAction)}
                  onClick={() => void handleReply(review)}
                />
              </View>
              <FieldInput
                label={`举报原因 ${review.id}`}
                value={reportInputs[review.id] ?? ''}
                onChange={(value) => setReportInputs((prev) => ({ ...prev, [review.id]: value }))}
                placeholder="如：含违规或虚假内容"
                testId={`review-report-reason-${review.id}`}
              />
              <View className="merchant-actions">
                <AppButton
                  label="举报评价"
                  variant="danger"
                  testId={`review-report-${review.id}`}
                  disabled={Boolean(busyAction)}
                  onClick={() => void handleReport(review)}
                />
              </View>
              {reported[review.id] ? (
                <Text className="merchant-badge merchant-badge--warn" data-testid={`review-reported-${review.id}`}>
                  已举报：{reported[review.id]}
                </Text>
              ) : null}
            </View>
          ))
        )}
      </View>
    </MerchantPageShell>
  );
}

/**
 * 评价回复（T13，需 content.publish 权限）：查看评价、回复评价、举报违规评价。
 */
export default function MerchantReviewsPage() {
  return (
    <RouteGuard route={route}>
      <ReviewsContent />
    </RouteGuard>
  );
}
