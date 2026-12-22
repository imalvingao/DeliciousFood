import { describe, expect, it } from 'vitest';
import {
  BILL_STATUS_LABELS,
  FEE_TYPE_LABELS,
  formatFenYuan,
  INSPECTION_RESULT_LABELS,
  INSPECTION_STATUS_LABELS,
  LEAD_CONVERTIBLE_STAGES,
  LEAD_STAGE_NEXT,
  LEAD_STAGE_ORDER,
  LEDGER_SOURCE_TYPE_LABELS,
  LEDGER_STATUS_LABELS,
  TARIFF_STATUS_LABELS,
  TEMPLATE_CATEGORY_LABELS,
  TEMPLATE_SCOPE_LABELS,
  TEMPLATE_STATUS_LABELS,
  TICKET_PRIORITY_LABELS,
  TICKET_STATUS_LABELS,
  TICKET_STATUS_NEXT,
  TICKET_TYPE_LABELS,
  TRAINING_STATUS_LABELS,
  TRAINING_STATUS_NEXT,
  yuanToFen,
} from './format';

describe('T16 金额与业务枚举格式化', () => {
  it('分→元展示：660 分显示为 6.60 元，负数与空值正确', () => {
    expect(formatFenYuan(660)).toBe('6.60 元');
    expect(formatFenYuan(0)).toBe('0.00 元');
    expect(formatFenYuan(-100)).toBe('-1.00 元');
    expect(formatFenYuan(66)).toBe('0.66 元');
    expect(formatFenYuan(undefined)).toBe('-');
    expect(formatFenYuan(null)).toBe('-');
  });

  it('元→分换算：6.6 元 = 660 分，支持负数与两位小数', () => {
    expect(yuanToFen(6.6)).toBe(660);
    expect(yuanToFen('6.60')).toBe(660);
    expect(yuanToFen(6.66)).toBe(666);
    expect(yuanToFen(-0.5)).toBe(-50);
    expect(yuanToFen(0)).toBe(0);
    expect(yuanToFen('')).toBeUndefined();
    expect(yuanToFen(null)).toBeUndefined();
    expect(yuanToFen('abc')).toBeUndefined();
  });

  it('SaaS 日费与账单状态文案符合规范', () => {
    expect(FEE_TYPE_LABELS.saas_day_fee).toBe('SaaS 营业日服务费');
    expect(BILL_STATUS_LABELS).toMatchObject({
      pending: '待确认',
      confirmed: '已确认',
      paid: '已支付',
      waived: '已豁免',
      disputed: '争议中',
    });
    expect(TARIFF_STATUS_LABELS).toMatchObject({ draft: '草稿', active: '生效中', retired: '已退役' });
  });

  it('线索阶段顺序、推进与转化约束与后端一致', () => {
    expect(LEAD_STAGE_ORDER).toEqual([
      'lead',
      'contacted',
      'visited',
      'onboarding',
      'contract_signed',
      'active',
      'lost',
    ]);
    expect(LEAD_STAGE_NEXT.lead).toEqual(['contacted', 'lost']);
    expect(LEAD_STAGE_NEXT.onboarding).toEqual(['contract_signed', 'lost']);
    expect(LEAD_STAGE_NEXT.active).toEqual([]);
    expect(LEAD_CONVERTIBLE_STAGES).toEqual(['onboarding', 'contract_signed', 'active']);
  });

  it('运营模板/培训/巡检/工单/账本枚举标签完整', () => {
    expect(Object.keys(TEMPLATE_CATEGORY_LABELS).sort()).toEqual(
      ['co_creation', 'deposit', 'menu_publish', 'prep', 'pricing', 'retention'].sort(),
    );
    expect(TEMPLATE_STATUS_LABELS).toMatchObject({
      draft: '草稿',
      pending_review: '待审核',
      published: '已发布',
      archived: '已归档',
    });
    expect(TEMPLATE_SCOPE_LABELS).toMatchObject({ platform: '平台通用', city: '城市', merchant: '商户' });
    expect(TRAINING_STATUS_LABELS).toMatchObject({
      pending: '待开始',
      in_progress: '进行中',
      completed: '已完成',
      overdue: '已逾期',
      cancelled: '已取消',
    });
    expect(INSPECTION_RESULT_LABELS).toMatchObject({ pass: '通过', rectify: '待整改', fail: '不通过' });
    expect(INSPECTION_STATUS_LABELS).toMatchObject({ submitted: '已提交', rectifying: '整改中', closed: '已关闭' });
    expect(TICKET_TYPE_LABELS).toMatchObject({
      complaint: '投诉',
      support: '支持',
      exception_order: '异常订单',
      inspection_followup: '巡检跟进',
    });
    expect(TICKET_PRIORITY_LABELS).toMatchObject({ low: '低', normal: '普通', high: '高', urgent: '紧急' });
    expect(TICKET_STATUS_LABELS).toMatchObject({
      open: '待受理',
      assigned: '已指派',
      in_progress: '处理中',
      resolved: '已解决',
      closed: '已关闭',
    });
    expect(LEDGER_SOURCE_TYPE_LABELS).toMatchObject({
      saas_fee_share: 'SaaS 日费分成',
      manual_adjustment: '人工调整',
      settlement: '结算申请',
    });
    expect(LEDGER_STATUS_LABELS).toMatchObject({
      pending: '待确认',
      confirmed: '已确认',
      settled: '已结算',
      void: '已作废',
    });
  });

  it('状态流转表与后端状态机一致', () => {
    expect(TRAINING_STATUS_NEXT).toMatchObject({
      pending: ['in_progress', 'completed', 'cancelled'],
      in_progress: ['completed', 'cancelled'],
      overdue: ['completed', 'cancelled'],
      completed: [],
      cancelled: [],
    });
    expect(TICKET_STATUS_NEXT).toMatchObject({
      open: ['assigned', 'in_progress', 'closed'],
      assigned: ['in_progress', 'closed'],
      in_progress: ['resolved', 'closed'],
      resolved: ['closed'],
      closed: [],
    });
  });
});
