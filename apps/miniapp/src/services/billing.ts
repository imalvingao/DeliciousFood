/**
 * 营业日账单接口（T08 仅做入口与计费标准展示；明细由 T13/T15 接入）。
 * GET /v1/merchant/bills 当前后端返回 501 NOT_IMPLEMENTED，页面按降级态处理。
 */

import { executeApiCall, type ApiCallResult, type components } from 'api-client';
import { api } from './api';

type Schemas = components['schemas'];

export type ServiceDayBill = Schemas['ServiceDayBill'];
export type PageOfServiceDayBill = Schemas['PageOfServiceDayBill'];

export interface MerchantBillsQuery {
  page?: number;
  page_size?: number;
  from?: string;
  to?: string;
}

export function fetchMerchantBills(query?: MerchantBillsQuery): Promise<PageOfServiceDayBill> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/bills', {
        params: { query: query ?? {} },
      })) as ApiCallResult<PageOfServiceDayBill>,
  );
}
