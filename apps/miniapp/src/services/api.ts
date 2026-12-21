/**
 * 小程序端 API 访问层占位（T01）。
 * 后续任务在此基于 @deliciousfood/api-client（或等价轻量封装）对接 /v1 接口，
 * 契约以 services/api/openapi/openapi.yaml 为准（架构 §8.2：OpenAPI 先行，make gen 生成类型）。
 */
export const API_BASE_URL: string = process.env.TARO_APP_API_BASE_URL ?? 'http://localhost:8080';

export interface HealthStatus {
  status: string;
}

export async function fetchHealth(baseUrl: string = API_BASE_URL): Promise<HealthStatus> {
  const res = await fetch(`${baseUrl}/healthz`);
  if (!res.ok) {
    throw new Error(`healthz failed: ${res.status}`);
  }
  return (await res.json()) as HealthStatus;
}
