// 看板指标展示工具：统一处理金额（分→元）、比例、计数与“分母为 0”场景。
// 架构约定：分母为 0 时接口返回 null + note；界面必须显示“—”并说明原因，禁止出现 NaN/Infinity。

import type { AdminMetricCard } from './api';

export interface MetricLike {
  key?: string;
  label?: string;
  value?: unknown;
  unit?: string;
  delta_bp?: number | null;
  note?: unknown;
}

export interface FormattedMetric {
  key: string;
  label: string;
  valueText: string;
  unitText: string;
  deltaText?: string;
  deltaDirection?: 'up' | 'down' | 'flat';
  explanation?: string;
  isMissing: boolean;
}

export const MISSING_METRIC_TEXT = '—';
export const ZERO_DENOMINATOR_NOTE = '分母为 0，暂无数据';

/** 环比变化（基点 → 百分比文本，带正负号）。 */
export function formatDeltaBp(deltaBp?: number | null): string | undefined {
  if (deltaBp === null || deltaBp === undefined || typeof deltaBp !== 'number' || !Number.isFinite(deltaBp)) {
    return undefined;
  }
  const sign = deltaBp > 0 ? '+' : '';
  return `${sign}${(deltaBp / 100).toFixed(1)}%`;
}

export function deltaDirection(deltaBp?: number | null): FormattedMetric['deltaDirection'] {
  if (deltaBp === null || deltaBp === undefined || !Number.isFinite(deltaBp)) return undefined;
  if (deltaBp > 0) return 'up';
  if (deltaBp < 0) return 'down';
  return 'flat';
}

/** 将任意指标值格式化为可展示文本；空值/非有限数统一显示“—”并附说明。 */
export function formatMetric(metric: MetricLike): FormattedMetric {
  const rawKey = typeof metric.key === 'string' && metric.key.trim() ? metric.key.trim() : 'metric';
  const rawLabel = typeof metric.label === 'string' && metric.label.trim() ? metric.label.trim() : rawKey;
  const raw = metric.value;
  const deltaText = formatDeltaBp(metric.delta_bp);
  const direction = deltaDirection(metric.delta_bp);
  const note = typeof metric.note === 'string' && metric.note.trim() ? metric.note.trim() : undefined;

  const isMissing =
    raw === null ||
    raw === undefined ||
    typeof raw !== 'number' ||
    !Number.isFinite(raw);

  if (isMissing) {
    return {
      key: rawKey,
      label: rawLabel,
      valueText: MISSING_METRIC_TEXT,
      unitText: '',
      deltaText,
      deltaDirection: direction,
      explanation: note ?? ZERO_DENOMINATOR_NOTE,
      isMissing: true,
    };
  }

  const unit = (metric.unit ?? '').trim().toLowerCase();
  let valueText: string;
  let unitText = '';

  if (unit === 'fen') {
    valueText = (raw / 100).toFixed(2);
    unitText = '元';
  } else if (unit === 'ratio') {
    const percent = Math.abs(raw) <= 1 ? raw * 100 : raw;
    valueText = `${percent.toFixed(1)}%`;
  } else if (unit === 'count') {
    valueText = Number.isInteger(raw) ? raw.toLocaleString('zh-CN') : String(raw);
  } else {
    valueText = Number.isInteger(raw) ? raw.toLocaleString('zh-CN') : String(raw);
    if (unit) unitText = unit;
  }

  return {
    key: rawKey,
    label: rawLabel,
    valueText,
    unitText,
    deltaText,
    deltaDirection: direction,
    explanation: note,
    isMissing: false,
  };
}

/** 安全除法：分母为 0 返回 null（供前端派生比例时避免 NaN）。 */
export function safeRatio(numerator: number, denominator: number): number | null {
  if (!Number.isFinite(numerator) || !Number.isFinite(denominator) || denominator === 0) {
    return null;
  }
  return numerator / denominator;
}

/** 将接口指标数组转换为展示模型（缺失值保持“—”）。 */
export function formatMetrics(metrics: readonly AdminMetricCard[] | undefined | null): FormattedMetric[] {
  if (!Array.isArray(metrics)) return [];
  return metrics.map((metric) => formatMetric(metric as MetricLike));
}
