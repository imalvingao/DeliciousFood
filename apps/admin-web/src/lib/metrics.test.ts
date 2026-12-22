import { describe, expect, it } from 'vitest';
import {
  MISSING_METRIC_TEXT,
  ZERO_DENOMINATOR_NOTE,
  deltaDirection,
  formatDeltaBp,
  formatMetric,
  formatMetrics,
  safeRatio,
} from './metrics';

describe('metrics 指标格式化（分母为 0 / 空值 / 单位换算）', () => {
  it('金额（分）换算为元并保留两位小数', () => {
    const result = formatMetric({ key: 'gmv', label: '成交额', value: 660, unit: 'fen' });
    expect(result).toMatchObject({
      key: 'gmv',
      label: '成交额',
      valueText: '6.60',
      unitText: '元',
      isMissing: false,
    });
  });

  it('比率兼容小数与百分数两种输入，输出一位小数百分比', () => {
    expect(formatMetric({ key: 'conv', value: 0.1234, unit: 'ratio' }).valueText).toBe('12.3%');
    expect(formatMetric({ key: 'conv2', value: 12.5, unit: 'ratio' }).valueText).toBe('12.5%');
    expect(formatMetric({ key: 'zero', value: 0, unit: 'ratio' }).valueText).toBe('0.0%');
  });

  it('计数与未知单位格式化', () => {
    expect(formatMetric({ key: 'orders', value: 12345, unit: 'count' }).valueText).toBe('12,345');
    expect(formatMetric({ key: 'raw', value: 1.5, unit: '单' })).toMatchObject({
      valueText: '1.5',
      unitText: '单',
    });
  });

  it('null / undefined / NaN / Infinity / 非数字均显示“—”并说明原因，不出现 NaN', () => {
    for (const value of [null, undefined, Number.NaN, Number.POSITIVE_INFINITY, 'abc']) {
      const result = formatMetric({ key: 'rate', label: '核销率', value, unit: 'ratio' });
      expect(result.valueText).toBe(MISSING_METRIC_TEXT);
      expect(result.isMissing).toBe(true);
      expect(result.explanation).toBe(ZERO_DENOMINATOR_NOTE);
      expect(result.valueText).not.toMatch(/NaN|Infinity/);
    }
  });

  it('空值优先使用接口返回的 note 作为说明', () => {
    const result = formatMetric({
      key: 'cancel_rate',
      value: null,
      unit: 'ratio',
      note: '当日无有效订单，取消率不可计算',
    });
    expect(result.valueText).toBe('—');
    expect(result.isMissing).toBe(true);
    expect(result.explanation).toBe('当日无有效订单，取消率不可计算');
  });

  it('delta_bp 基点换算为带符号百分比并给出方向', () => {
    expect(formatDeltaBp(120)).toBe('+1.2%');
    expect(formatDeltaBp(-120)).toBe('-1.2%');
    expect(formatDeltaBp(0)).toBe('0.0%');
    expect(formatDeltaBp(null)).toBeUndefined();
    expect(formatDeltaBp(Number.NaN)).toBeUndefined();
    expect(deltaDirection(10)).toBe('up');
    expect(deltaDirection(-10)).toBe('down');
    expect(deltaDirection(0)).toBe('flat');
    expect(deltaDirection(undefined)).toBeUndefined();
  });

  it('缺失指标仍保留 delta 文本与方向', () => {
    const result = formatMetric({ key: 'k', value: null, delta_bp: -50 });
    expect(result.deltaText).toBe('-0.5%');
    expect(result.deltaDirection).toBe('down');
  });

  it('key / label 缺失时使用兜底文本', () => {
    expect(formatMetric({ value: 1 })).toMatchObject({ key: 'metric', label: 'metric' });
  });

  it('safeRatio 分母为 0 或非法数字返回 null', () => {
    expect(safeRatio(1, 0)).toBeNull();
    expect(safeRatio(0, 0)).toBeNull();
    expect(safeRatio(Number.NaN, 2)).toBeNull();
    expect(safeRatio(1, 4)).toBe(0.25);
  });

  it('formatMetrics 处理空数组 / null / undefined', () => {
    expect(formatMetrics(undefined)).toEqual([]);
    expect(formatMetrics(null)).toEqual([]);
    expect(formatMetrics([])).toEqual([]);
    expect(
      formatMetrics([{ key: 'a', label: 'A', value: 100, unit: 'fen' }])[0]?.valueText,
    ).toBe('1.00');
  });
});
