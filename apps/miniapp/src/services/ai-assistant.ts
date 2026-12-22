/**
 * AI 助手接口（T21；docs/api.md AI 建议契约）。
 *
 * 全部经 packages/api-client 发出：
 * - GET  /v1/ai/status：助手开关与降级状态；
 * - POST /v1/ai/advice：创建生成任务（202 {job_id,status}，异步由 worker 处理）；
 * - GET  /v1/ai/advice/{id}：按建议 ID 或任务 ID 查询结果/进度；
 * - GET  /v1/ai/advice：当前商户范围内的历史建议；
 * - POST /v1/ai/advice/{id}/feedback：采纳/效果反馈。
 */

import { executeApiCall, type ApiCallResult, type components } from 'api-client';
import { api } from './api';

type Schemas = components['schemas'];

export type AiStatusResponse = Schemas['AiStatusResponse'];
export type AiAdviceRequest = Schemas['AiAdviceRequest'];
export type AcceptedResponse = Schemas['AcceptedResponse'];
export type AiAdvice = Schemas['AiAdvice'];
export type PageOfAiAdvice = Schemas['PageOfAiAdvice'];
export type AiFeedbackRequest = Schemas['AiFeedbackRequest'];

/** 查询 AI 服务状态与助手开关。 */
export function getAiStatus(): Promise<AiStatusResponse> {
  return executeApiCall(
    async () => (await api.GET('/v1/ai/status')) as ApiCallResult<AiStatusResponse>,
  );
}

/** 创建 AI 建议生成任务（202 受理，随后轮询 GET /v1/ai/advice/{job_id}）。 */
export function createAiAdvice(body: AiAdviceRequest): Promise<AcceptedResponse> {
  return executeApiCall(
    async () => (await api.POST('/v1/ai/advice', { body })) as ApiCallResult<AcceptedResponse>,
  );
}

/** 查询 AI 建议详情/生成进度（id 可传建议 ID 或任务 ID）。 */
export function getAiAdvice(id: string): Promise<AiAdvice> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/ai/advice/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<AiAdvice>,
  );
}

/** 查询当前商户范围内的 AI 建议历史。 */
export function listAiAdvice(query: {
  scope_type: string;
  scope_id: string;
  assistant_type: string;
  page?: number;
  page_size?: number;
  status?: string;
}): Promise<PageOfAiAdvice> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/ai/advice', {
        params: { query },
      })) as ApiCallResult<PageOfAiAdvice>,
  );
}

/** 提交采纳/效果反馈（不改变建议审批状态）。 */
export function feedbackAiAdvice(id: string, body: AiFeedbackRequest): Promise<AiAdvice> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/ai/advice/{id}/feedback', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<AiAdvice>,
  );
}
