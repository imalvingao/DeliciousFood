/** API baseUrl 解析规则（环境变量优先；H5 默认走 devServer 代理 /api，weapp 默认直连本地 Go API）。 */

export const DEFAULT_WEAPP_API_BASE_URL = 'http://localhost:8080';
export const DEFAULT_H5_API_BASE_URL = '/api';

export interface ApiBaseUrlOptions {
  /** Taro 构建目标（weapp / h5 等），来自 process.env.TARO_ENV */
  platform?: string;
  /** 环境变量 TARO_APP_API_BASE_URL（可为空串） */
  configuredBaseUrl?: string;
}

export function resolveApiBaseUrl(options: ApiBaseUrlOptions = {}): string {
  const configured = (options.configuredBaseUrl ?? '').trim().replace(/\/+$/, '');
  if (configured.length > 0) {
    return configured;
  }
  return options.platform === 'h5' ? DEFAULT_H5_API_BASE_URL : DEFAULT_WEAPP_API_BASE_URL;
}
