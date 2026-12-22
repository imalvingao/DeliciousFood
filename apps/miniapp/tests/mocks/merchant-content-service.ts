import { vi } from 'vitest';
import { ApiError } from 'api-client';
import type {
  CoCreationIdea,
  ContentPost,
  ContentUpsertRequest,
  IdeaLaunchRequest,
  MediaAsset,
  MediaUploadUrlResponse,
  PageOfCoCreationIdea,
  PageOfContentPost,
  PageOfReview,
  Review,
  ShareCard,
  ShareCardRequest,
  UploadMediaInput,
} from '../../src/services/merchant-content';
import { merchantState, nextMerchantId, resetMerchantState } from './merchant-state';

function nowIso(): string {
  return new Date().toISOString();
}

function notFound(message: string): ApiError {
  return new ApiError({ code: 'NOT_FOUND', status: 404, message });
}

async function defaultRequestMediaUploadUrl(): Promise<MediaUploadUrlResponse> {
  const mediaId = nextMerchantId('media');
  return {
    media_id: mediaId,
    upload_url: `https://example.test/upload/${mediaId}`,
    method: 'PUT',
    headers: { 'Content-Type': 'image/jpeg' },
    expires_at: new Date(Date.now() + 15 * 60 * 1000).toISOString(),
  };
}

async function defaultCompleteMedia(id: string): Promise<MediaAsset> {
  const existing = merchantState.mediaAssets.find((item) => item.id === id);
  if (existing) {
    return existing;
  }
  const asset: MediaAsset = {
    id,
    media_type: 'image',
    url: `https://example.test/media/${id}`,
    status: 'ready',
  };
  merchantState.mediaAssets = [asset, ...merchantState.mediaAssets];
  return asset;
}

async function defaultSha256Hex(): Promise<string> {
  return '0'.repeat(64);
}

async function defaultUploadMediaAsset(input: UploadMediaInput): Promise<MediaAsset> {
  if (input.bytes.byteLength === 0) {
    throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '素材文件不能为空' });
  }
  const asset: MediaAsset = {
    id: nextMerchantId('media'),
    merchant_id: merchantState.merchantId,
    media_type: input.mediaType,
    url: `https://example.test/media/${input.filename}`,
    mime_type: input.mimeType,
    size_bytes: input.bytes.byteLength,
    status: 'ready',
  };
  merchantState.mediaAssets = [asset, ...merchantState.mediaAssets];
  return asset;
}

async function defaultReadLocalFileBytes(): Promise<Uint8Array> {
  return Uint8Array.from([1, 2, 3]);
}

function defaultGuessMimeType(filename: string, fallback: 'image' | 'video'): string {
  const lower = filename.toLowerCase();
  if (/\.(jpe?g)$/.test(lower)) return 'image/jpeg';
  if (/\.png$/.test(lower)) return 'image/png';
  if (/\.webp$/.test(lower)) return 'image/webp';
  if (/\.gif$/.test(lower)) return 'image/gif';
  if (/\.mp4$/.test(lower)) return 'video/mp4';
  if (/\.mov$/.test(lower)) return 'video/quicktime';
  if (/\.webm$/.test(lower)) return 'video/webm';
  return fallback === 'video' ? 'video/mp4' : 'image/jpeg';
}

async function defaultListMerchantContents(query?: {
  page?: number;
  page_size?: number;
}): Promise<PageOfContentPost> {
  const page = query?.page ?? 1;
  const pageSize = query?.page_size ?? 20;
  return {
    items: [...merchantState.contents],
    page,
    page_size: pageSize,
    total: merchantState.contents.length,
  };
}

async function defaultCreateContent(body: ContentUpsertRequest): Promise<ContentPost> {
  const now = nowIso();
  const post: ContentPost = {
    id: nextMerchantId('content'),
    merchant_id: merchantState.merchantId,
    author_user_id: 'user-1',
    type: body.type,
    title: body.title,
    body: body.body,
    media_urls: body.media_urls,
    tags: body.tags,
    review_status: 'pending',
    created_at: now,
    updated_at: now,
  };
  merchantState.contents = [post, ...merchantState.contents];
  return post;
}

async function defaultDeleteContent(id: string): Promise<void> {
  merchantState.contents = merchantState.contents.filter((item) => item.id !== id);
}

async function defaultCreateShareCard(body: ShareCardRequest): Promise<ShareCard> {
  if (!body.merchant_id) {
    throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: 'merchant_id 不能为空' });
  }
  const token = nextMerchantId('share-card');
  const card: ShareCard = {
    token,
    merchant_id: body.merchant_id,
    session_id: body.session_id,
    image_url: `https://example.test/share/cards/${token}.png`,
    landing_url: `https://example.test/share/${token}`,
    expires_at: new Date(Date.now() + 7 * 24 * 60 * 60 * 1000).toISOString(),
  };
  merchantState.shareCards = [card, ...merchantState.shareCards];
  return card;
}

async function defaultListMerchantIdeas(query?: {
  page?: number;
  page_size?: number;
  status?: string;
}): Promise<PageOfCoCreationIdea> {
  const page = query?.page ?? 1;
  const pageSize = query?.page_size ?? 20;
  const items = merchantState.ideas.filter((idea) => !query?.status || idea.status === query.status);
  return { items: [...items], page, page_size: pageSize, total: items.length };
}

function updateIdea(id: string, patch: Partial<CoCreationIdea>): CoCreationIdea {
  const index = merchantState.ideas.findIndex((idea) => idea.id === id);
  if (index < 0) {
    throw notFound('提议不存在');
  }
  const updated = { ...merchantState.ideas[index], ...patch, updated_at: nowIso() };
  merchantState.ideas[index] = updated;
  return updated;
}

async function defaultReplyIdea(id: string, content: string): Promise<CoCreationIdea> {
  if (!content.trim()) {
    throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '回复内容不能为空' });
  }
  return updateIdea(id, { merchant_reply: content.trim(), reply_at: nowIso() });
}

async function defaultAcceptIdea(id: string, note?: string): Promise<CoCreationIdea> {
  return updateIdea(id, {
    status: 'accepted',
    ...(note ? { merchant_reply: note } : {}),
  });
}

async function defaultRejectIdea(id: string, note?: string): Promise<CoCreationIdea> {
  return updateIdea(id, {
    status: 'rejected',
    ...(note ? { merchant_reply: note } : {}),
  });
}

async function defaultTrialIdea(id: string, note?: string): Promise<CoCreationIdea> {
  return updateIdea(id, {
    status: 'trial',
    ...(note ? { merchant_reply: note } : {}),
  });
}

async function defaultLaunchIdea(id: string, body: IdeaLaunchRequest): Promise<CoCreationIdea> {
  if (!body.dish_id.trim()) {
    throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '关联菜品 ID 不能为空' });
  }
  if (!body.consent_record.trim()) {
    throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '授权同意记录不能为空' });
  }
  return updateIdea(id, {
    status: 'launched',
    launched_dish_id: body.dish_id,
    consent_record: body.consent_record,
    ...(body.note ? { merchant_reply: body.note } : {}),
  });
}

async function defaultListMerchantReviews(query?: {
  page?: number;
  page_size?: number;
}): Promise<PageOfReview> {
  const page = query?.page ?? 1;
  const pageSize = query?.page_size ?? 20;
  return { items: [...merchantState.reviews], page, page_size: pageSize, total: merchantState.reviews.length };
}

async function defaultReplyReview(id: string, content: string): Promise<Review> {
  if (!content.trim()) {
    throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '回复内容不能为空' });
  }
  const index = merchantState.reviews.findIndex((review) => review.id === id);
  if (index < 0) {
    throw notFound('评价不存在');
  }
  const updated: Review = {
    ...merchantState.reviews[index],
    reply: content.trim(),
    replied_at: nowIso(),
    updated_at: nowIso(),
  };
  merchantState.reviews[index] = updated;
  return updated;
}

async function defaultReportReview(id: string, reason: string): Promise<unknown> {
  return {
    id: nextMerchantId('moderation'),
    target_type: 'review',
    target_id: id,
    reason,
    status: 'pending',
    created_at: nowIso(),
  };
}

export const requestMediaUploadUrl = vi.fn(defaultRequestMediaUploadUrl);
export const completeMedia = vi.fn(defaultCompleteMedia);
export const sha256Hex = vi.fn(defaultSha256Hex);
export const uploadMediaAsset = vi.fn(defaultUploadMediaAsset);
export const guessMimeType = vi.fn(defaultGuessMimeType);
export const readLocalFileBytes = vi.fn(defaultReadLocalFileBytes);
export const listMerchantContents = vi.fn(defaultListMerchantContents);
export const createContent = vi.fn(defaultCreateContent);
export const deleteContent = vi.fn(defaultDeleteContent);
export const createShareCard = vi.fn(defaultCreateShareCard);
export const listMerchantIdeas = vi.fn(defaultListMerchantIdeas);
export const replyIdea = vi.fn(defaultReplyIdea);
export const acceptIdea = vi.fn(defaultAcceptIdea);
export const rejectIdea = vi.fn(defaultRejectIdea);
export const trialIdea = vi.fn(defaultTrialIdea);
export const launchIdea = vi.fn(defaultLaunchIdea);
export const listMerchantReviews = vi.fn(defaultListMerchantReviews);
export const replyReview = vi.fn(defaultReplyReview);
export const reportReview = vi.fn(defaultReportReview);

/** 重置商户内容 mock 状态与实现。 */
export function resetMerchantContentMock(): void {
  // 状态由 resetMerchantTradeMock 统一重置；此处仅重置内容模块 mock 实现。
  requestMediaUploadUrl.mockReset().mockImplementation(defaultRequestMediaUploadUrl);
  completeMedia.mockReset().mockImplementation(defaultCompleteMedia);
  sha256Hex.mockReset().mockImplementation(defaultSha256Hex);
  uploadMediaAsset.mockReset().mockImplementation(defaultUploadMediaAsset);
  guessMimeType.mockReset().mockImplementation(defaultGuessMimeType);
  readLocalFileBytes.mockReset().mockImplementation(defaultReadLocalFileBytes);
  listMerchantContents.mockReset().mockImplementation(defaultListMerchantContents);
  createContent.mockReset().mockImplementation(defaultCreateContent);
  deleteContent.mockReset().mockImplementation(defaultDeleteContent);
  createShareCard.mockReset().mockImplementation(defaultCreateShareCard);
  listMerchantIdeas.mockReset().mockImplementation(defaultListMerchantIdeas);
  replyIdea.mockReset().mockImplementation(defaultReplyIdea);
  acceptIdea.mockReset().mockImplementation(defaultAcceptIdea);
  rejectIdea.mockReset().mockImplementation(defaultRejectIdea);
  trialIdea.mockReset().mockImplementation(defaultTrialIdea);
  launchIdea.mockReset().mockImplementation(defaultLaunchIdea);
  listMerchantReviews.mockReset().mockImplementation(defaultListMerchantReviews);
  replyReview.mockReset().mockImplementation(defaultReplyReview);
  reportReview.mockReset().mockImplementation(defaultReportReview);
}

export { resetMerchantState };
