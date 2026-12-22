import { useCallback, useEffect, useState } from 'react';
import { View, Text, Textarea } from '@tarojs/components';
import { useRouter } from '@tarojs/taro';
import AppButton from '../../../components/AppButton';
import CustomerErrorNotice from '../../../components/CustomerErrorNotice';
import Notice from '../../../components/Notice';
import {
  bookingStatusLabel,
  canReviewBooking,
  describeCustomerError,
  formatDateTime,
  hasFieldErrors,
  parseImageUrls,
  validateReviewForm,
  type CustomerErrorDisplay,
  type FieldErrors,
} from '../../../config/customer-flow';
import { fetchBookingDetail, submitBookingReview, type BookingDetail, type Review } from '../../../services/customer';
import { safeNavigate } from '../../../services/navigation';
import './index.css';

function trimParam(value?: string): string | undefined {
  const trimmed = (value ?? '').trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

/**
 * 订单评价页（T12）：
 * - 仅本人已核销（redeemed）订单可评价，未核销展示不可评价提示；
 * - 评分 1-5 星、文字内容（≤2000）、图片 URL（每行一个，最多 9 张，http/https）；
 * - 已评价订单展示已有评价，重复提交映射 DUPLICATE_REVIEW。
 */
export default function CustomerReview() {
  const router = useRouter<{ booking_id?: string }>();
  const bookingId = trimParam(router.params?.booking_id);

  const [detail, setDetail] = useState<BookingDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<CustomerErrorDisplay | null>(null);

  const [rating, setRating] = useState(0);
  const [content, setContent] = useState('');
  const [imagesText, setImagesText] = useState('');
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});

  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<CustomerErrorDisplay | null>(null);
  const [submittedReview, setSubmittedReview] = useState<Review | null>(null);

  const loadDetail = useCallback(async () => {
    if (!bookingId) {
      setLoadError({ code: 'BOOKING_REQUIRED', message: '缺少订单信息，请从订单详情进入评价', fieldErrors: [], retryable: false });
      setLoading(false);
      return;
    }
    setLoading(true);
    setLoadError(null);
    try {
      const data = await fetchBookingDetail(bookingId);
      setDetail(data);
      if (data.review) {
        setSubmittedReview(data.review);
      }
    } catch (caught) {
      setDetail(null);
      setLoadError(describeCustomerError(caught));
    } finally {
      setLoading(false);
    }
  }, [bookingId]);

  useEffect(() => {
    void loadDetail();
  }, [loadDetail]);

  const booking = detail?.booking ?? null;
  const existingReview = detail?.review ?? submittedReview ?? null;
  const eligible = Boolean(booking && canReviewBooking(booking.status));

  const handleSubmit = async () => {
    if (!bookingId || submitting) return;
    const errors = validateReviewForm({ rating, content, imagesText });
    setFieldErrors(errors);
    if (hasFieldErrors(errors)) {
      return;
    }
    setSubmitting(true);
    setSubmitError(null);
    try {
      const images = parseImageUrls(imagesText);
      const review = await submitBookingReview(bookingId, {
        rating,
        ...(content.trim() ? { content: content.trim() } : {}),
        ...(images.length > 0 ? { images } : {}),
      });
      setSubmittedReview(review);
      setDetail((prev) => (prev ? { ...prev, review } : prev));
    } catch (caught) {
      const display = describeCustomerError(caught);
      setSubmitError(display);
      if (display.code === 'DUPLICATE_REVIEW') {
        void loadDetail();
      }
    } finally {
      setSubmitting(false);
    }
  };

  const backToOrder = () => {
    if (bookingId) {
      safeNavigate(`/pages/customer/bookings/index?booking_id=${encodeURIComponent(bookingId)}`);
    } else {
      safeNavigate('/pages/customer/bookings/index');
    }
  };

  if (loading) {
    return (
      <View className="review" data-testid="review-page">
        <View className="review__card" data-testid="review-loading">
          <Text className="review__status">正在加载订单信息…</Text>
        </View>
      </View>
    );
  }

  if (loadError) {
    return (
      <View className="review" data-testid="review-page">
        <CustomerErrorNotice display={loadError} title="评价信息加载失败" onRetry={() => void loadDetail()} />
        <AppButton label="返回我的预约" variant="secondary" testId="review-back" onClick={backToOrder} />
      </View>
    );
  }

  return (
    <View className="review" data-testid="review-page">
      <View className="review__card" data-testid="review-order">
        <Text className="review__title">订单评价</Text>
        {booking ? (
          <>
            <Text className="review__meta">订单号：{booking.booking_no}</Text>
            <Text className="review__meta">订单状态：{bookingStatusLabel(booking.status)}</Text>
            <Text className="review__meta">下单时间：{formatDateTime(booking.created_at)}</Text>
          </>
        ) : null}
      </View>

      {!eligible ? (
        <View className="review__card" data-testid="review-not-eligible">
          <Notice
            variant="warning"
            title="暂不可评价"
            message={`仅已核销订单可评价，当前订单状态：${bookingStatusLabel(booking?.status)}`}
            code="RULE_VIOLATION"
          />
          <Text className="review__hint">到店核销完成后即可回到订单详情提交评价。</Text>
        </View>
      ) : null}

      {existingReview ? (
        <View className="review__card" data-testid="review-success">
          <Notice variant="success" message="评价提交成功" testId="review-submitted-notice" />
          <View data-testid="review-exists">
            <Text className="review__section-title">我的评价</Text>
            <Text className="review__meta" data-testid="review-rating-display">
              评分：{existingReview.rating} 星
            </Text>
            {existingReview.content ? (
              <Text className="review__meta" data-testid="review-content-display">
                内容：{existingReview.content}
              </Text>
            ) : null}
            {(existingReview.images ?? []).length > 0 ? (
              <Text className="review__meta">图片：{(existingReview.images ?? []).join('、')}</Text>
            ) : null}
            {existingReview.reply ? <Text className="review__meta">商户回复：{existingReview.reply}</Text> : null}
          </View>
          <AppButton label="返回订单详情" testId="review-back-order" onClick={backToOrder} />
        </View>
      ) : null}

      {existingReview && submitError ? (
        <CustomerErrorNotice display={submitError} title="评价提交失败" />
      ) : null}
      {eligible && !existingReview ? (
        <View className="review__card" data-testid="review-form">
          <Text className="review__section-title">评分</Text>
          <View className="review__rating" data-testid="review-rating-options">
            {[1, 2, 3, 4, 5].map((star) => (
              <View
                key={star}
                className={`review__star ${rating === star ? 'review__star--selected' : ''}`}
                role="button"
                aria-label={`${star} 星`}
                aria-pressed={rating === star}
                data-testid={`rating-${star}`}
                data-selected={rating === star ? 'true' : 'false'}
                onClick={() => {
                  setRating(star);
                  setFieldErrors((prev) => {
                    const next = { ...prev };
                    delete next.rating;
                    return next;
                  });
                }}
              >
                <Text>{star} 星</Text>
              </View>
            ))}
          </View>
          {fieldErrors.rating ? (
            <Text className="review__field-error" data-testid="field-error-rating">
              {fieldErrors.rating}
            </Text>
          ) : null}

          <Text className="review__section-title">评价内容</Text>
          <Textarea
            className="review__textarea"
            value={content}
            placeholder="分享本次用餐体验（选填，最多 2000 字）"
            maxlength={2000}
            nativeProps={{ 'aria-label': '评价内容', 'data-testid': 'review-content-input' }}
            onInput={(event) => {
              setContent(event.detail.value);
              setFieldErrors((prev) => {
                const next = { ...prev };
                delete next.content;
                return next;
              });
            }}
          />
          {fieldErrors.content ? (
            <Text className="review__field-error" data-testid="field-error-content">
              {fieldErrors.content}
            </Text>
          ) : null}

          <Text className="review__section-title">图片链接（选填）</Text>
          <Textarea
            className="review__textarea"
            value={imagesText}
            placeholder="每行一个图片地址（http/https，最多 9 张）"
            maxlength={4000}
            nativeProps={{ 'aria-label': '图片链接', 'data-testid': 'review-images-input' }}
            onInput={(event) => {
              setImagesText(event.detail.value);
              setFieldErrors((prev) => {
                const next = { ...prev };
                delete next.images;
                return next;
              });
            }}
          />
          {fieldErrors.images ? (
            <Text className="review__field-error" data-testid="field-error-images">
              {fieldErrors.images}
            </Text>
          ) : null}

          {submitError ? <CustomerErrorNotice display={submitError} title="评价提交失败" /> : null}

          <View className="review__actions">
            <AppButton
              label={submitting ? '提交中…' : '提交评价'}
              testId="review-submit"
              disabled={submitting}
              onClick={() => void handleSubmit()}
            />
            <AppButton label="返回订单详情" variant="secondary" testId="review-back" onClick={backToOrder} />
          </View>
        </View>
      ) : null}
    </View>
  );
}
