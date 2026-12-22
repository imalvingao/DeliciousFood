/**
 * 商户工作台内容、素材、分享卡、共创与评价接口（T11 契约）。
 * 媒体上传：先申请预签名地址 → 直传字节 → complete 校验（sha256）；
 * 业务请求全部经 packages/api-client 发出。
 */

import { ApiError, executeApiCall, type ApiCallResult, type components } from 'api-client';
import { api } from './api';
import { fetchLocalBytes, putPresignedBytes } from './miniapp-api';

type Schemas = components['schemas'];

export type MediaAsset = Schemas['MediaAsset'];
export type MediaUploadUrlRequest = Schemas['MediaUploadUrlRequest'];
export type MediaUploadUrlResponse = Schemas['MediaUploadUrlResponse'];
export type ContentPost = Schemas['ContentPost'];
export type PageOfContentPost = Schemas['PageOfContentPost'];
export type ContentUpsertRequest = Schemas['ContentUpsertRequest'];
export type ShareCardRequest = Schemas['ShareCardRequest'];
export type ShareCard = Schemas['ShareCard'];
export type CoCreationIdea = Schemas['CoCreationIdea'];
export type PageOfCoCreationIdea = Schemas['PageOfCoCreationIdea'];
export type IdeaLaunchRequest = Schemas['IdeaLaunchRequest'];
export type Review = Schemas['Review'];
export type PageOfReview = Schemas['PageOfReview'];

// ---- 素材上传 ----

export function requestMediaUploadUrl(body: MediaUploadUrlRequest): Promise<MediaUploadUrlResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/media/upload-url', { body })) as ApiCallResult<MediaUploadUrlResponse>,
  );
}

export function completeMedia(id: string, sha256?: string): Promise<MediaAsset> {
  // 服务端 handler 同时支持 query `sha256` 与 JSON body `{sha256}`；
  // 当前 OpenAPI 生成产物未声明该参数，这里按运行时契约透传并做类型收窄。
  const params = { path: { id }, ...(sha256 ? { query: { sha256 } } : {}) };
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/media/{id}/complete', {
        params: params as never,
      })) as ApiCallResult<MediaAsset>,
  );
}

/** 计算 SHA-256 十六进制摘要（用于 complete 校验）。 */
export async function sha256Hex(bytes: ArrayBuffer | Uint8Array): Promise<string> {
  const view = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
  const digest =
    typeof globalThis.crypto !== 'undefined' && globalThis.crypto.subtle
      ? await globalThis.crypto.subtle.digest('SHA-256', view as unknown as BufferSource)
      : null;
  if (!digest) {
    throw new ApiError({ code: 'UPLOAD_FAILED', status: 0, message: '当前环境不支持 SHA-256 校验' });
  }
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('');
}

export interface UploadMediaInput {
  bytes: Uint8Array;
  mimeType: string;
  filename: string;
  mediaType: 'image' | 'video';
}

/**
 * 完整上传流程：申请预签名地址（T11）→ 直传对象存储 → complete 校验。
 * 返回 ready 状态的媒体资产（含可访问 url）。
 */
export async function uploadMediaAsset(input: UploadMediaInput): Promise<MediaAsset> {
  const presign = await requestMediaUploadUrl({
    media_type: input.mediaType,
    mime_type: input.mimeType,
    size_bytes: input.bytes.byteLength,
    filename: input.filename,
  });
  await putPresignedBytes(presign.upload_url, presign.method, presign.headers ?? {}, input.bytes);
  const digest = await sha256Hex(input.bytes);
  return completeMedia(presign.media_id, digest);
}

/** 把字节编码为 data URL 时按扩展名推断 MIME（供选择文件后使用）。 */
export function guessMimeType(filename: string, fallback: 'image' | 'video'): string {
  const lower = filename.toLowerCase();
  if (/\.(jpe?g)$/.test(lower)) return 'image/jpeg';
  if (/\.png$/.test(lower)) return 'image/png';
  if (/\.webp$/.test(lower)) return 'image/webp';
  if (/\.gif$/.test(lower)) return 'image/gif';
  if (/\.heic$/.test(lower)) return 'image/heic';
  if (/\.heif$/.test(lower)) return 'image/heif';
  if (/\.mp4$/.test(lower)) return 'video/mp4';
  if (/\.mov$/.test(lower)) return 'video/quicktime';
  if (/\.webm$/.test(lower)) return 'video/webm';
  return fallback === 'video' ? 'video/mp4' : 'image/jpeg';
}

/** 读取 H5 本地选择文件的字节（tempFilePath 可为 blob/data URL）。 */
export async function readLocalFileBytes(path: string): Promise<Uint8Array> {
  return fetchLocalBytes(path);
}

// ---- 内容 ----

export function listMerchantContents(query?: {
  page?: number;
  page_size?: number;
  type?: string;
  review_status?: string;
}): Promise<PageOfContentPost> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/contents', {
        params: { query: query ?? {} },
      })) as ApiCallResult<PageOfContentPost>,
  );
}

export function createContent(body: ContentUpsertRequest): Promise<ContentPost> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/contents', { body })) as ApiCallResult<ContentPost>,
  );
}

export function deleteContent(id: string): Promise<void> {
  return executeApiCall(
    async () =>
      (await api.DELETE('/v1/merchant/contents/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<void>,
  );
}

// ---- 分享卡 ----

export function createShareCard(body: ShareCardRequest): Promise<ShareCard> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/share-cards', { body })) as ApiCallResult<ShareCard>,
  );
}

// ---- 共创提议 ----

export function listMerchantIdeas(query?: {
  page?: number;
  page_size?: number;
  status?: string;
}): Promise<PageOfCoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/ideas', {
        params: { query: query ?? {} },
      })) as ApiCallResult<PageOfCoCreationIdea>,
  );
}

export function replyIdea(id: string, content: string): Promise<CoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/ideas/{id}/reply', {
        params: { path: { id } },
        body: { content },
      })) as ApiCallResult<CoCreationIdea>,
  );
}

export function acceptIdea(id: string, note?: string): Promise<CoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/ideas/{id}/accept', {
        params: { path: { id } },
        body: note ? { note } : {},
      })) as ApiCallResult<CoCreationIdea>,
  );
}

export function rejectIdea(id: string, note?: string): Promise<CoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/ideas/{id}/reject', {
        params: { path: { id } },
        body: note ? { note } : {},
      })) as ApiCallResult<CoCreationIdea>,
  );
}

export function trialIdea(id: string, note?: string): Promise<CoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/ideas/{id}/trial', {
        params: { path: { id } },
        body: note ? { note } : {},
      })) as ApiCallResult<CoCreationIdea>,
  );
}

export function launchIdea(id: string, body: IdeaLaunchRequest): Promise<CoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/ideas/{id}/launch', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<CoCreationIdea>,
  );
}

// ---- 评价 ----

export function listMerchantReviews(query?: {
  page?: number;
  page_size?: number;
}): Promise<PageOfReview> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/reviews', {
        params: { query: query ?? {} },
      })) as ApiCallResult<PageOfReview>,
  );
}

export function replyReview(id: string, content: string): Promise<Review> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/reviews/{id}/reply', {
        params: { path: { id } },
        body: { content },
      })) as ApiCallResult<Review>,
  );
}

export function reportReview(id: string, reason: string): Promise<unknown> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/reviews/{id}/report', {
        params: { path: { id } },
        body: { reason, target_type: 'review', target_id: id },
      })) as ApiCallResult<unknown>,
  );
}
