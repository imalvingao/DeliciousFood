import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  AI_DEGRADED_NOTICE,
  AI_TASK_OPTIONS,
  BUSINESS_TASK_OPTIONS,
  MATERIAL_TASK_OPTIONS,
  buildAdviceConstraints,
  findTaskOption,
  formatAdviceText,
  isAssistantEnabled,
  isStatusDegraded,
  readAdviceEvidence,
  taskLabel,
  type AiAdviceLike,
} from './ai-assistant.ts';

test('任务清单：素材助手 4 个任务、经营助手 3 个任务，约束字段与契约一致', () => {
  assert.deepEqual(
    MATERIAL_TASK_OPTIONS.map((item) => item.value),
    [
      'material.copywriting',
      'material.poster_copy',
      'material.short_video_script',
      'material.live_outline',
    ],
  );
  assert.deepEqual(
    BUSINESS_TASK_OPTIONS.map((item) => item.value),
    ['business.prep_forecast', 'business.publish_timing', 'business.trial_suggestion'],
  );
  assert.equal(AI_TASK_OPTIONS.material.length, 4);
  assert.equal(AI_TASK_OPTIONS.business.length, 3);
  assert.equal(findTaskOption('material', 'material.copywriting')?.constraintKey, 'tone');
  assert.equal(findTaskOption('material', 'material.copywriting')?.inputLabel, '文案风格（可选）');
  assert.equal(findTaskOption('material', 'material.poster_copy')?.constraintKey, 'topic');
  assert.equal(findTaskOption('business', 'business.trial_suggestion')?.constraintKey, 'topic');
  assert.equal(taskLabel('material', 'material.short_video_script'), '短视频脚本');
  assert.equal(taskLabel('business', 'business.prep_forecast'), '备菜预测');
  assert.equal(taskLabel('business', 'unknown.task'), 'unknown.task');
  assert.equal(findTaskOption('material', 'business.prep_forecast'), undefined);
});

test('buildAdviceConstraints：按任务映射 tone/topic，空白输入返回 undefined', () => {
  assert.deepEqual(
    buildAdviceConstraints({ constraintKey: 'tone' }, '  热情  '),
    { tone: '热情' },
  );
  assert.deepEqual(
    buildAdviceConstraints({ constraintKey: 'topic' }, '周末套餐'),
    { topic: '周末套餐' },
  );
  assert.equal(buildAdviceConstraints({ constraintKey: 'topic' }, '   '), undefined);
  assert.equal(buildAdviceConstraints({}, '任意内容'), undefined);
});

test('状态判定：仅 assistants.<key> === true 时启用；降级标记兼容 degraded/status', () => {
  const status = {
    status: 'ok',
    degraded: false,
    assistants: { material: true, business: false, city: true },
  };
  assert.equal(isAssistantEnabled(status, 'material'), true);
  assert.equal(isAssistantEnabled(status, 'business'), false);
  assert.equal(isAssistantEnabled(null, 'material'), false);
  assert.equal(isAssistantEnabled({}, 'material'), false);
  assert.equal(isStatusDegraded(status), false);
  assert.equal(isStatusDegraded({ status: 'degraded', degraded: true }), true);
  assert.equal(isStatusDegraded({ status: 'degraded' }), true);
  assert.equal(isStatusDegraded({ status: 'ok', degraded: true }), true);
  assert.equal(isStatusDegraded(null), false);
});

test('readAdviceEvidence：解析证据窗口、样本量、不确定性说明与降级提示', () => {
  const advice: AiAdviceLike = {
    evidence_window: { window_start: '2026-12-01', window_end: '2026-12-15' },
    sample_size: 12,
    uncertainty_note: '样本有限，请结合现场判断',
    content_json: {
      evidence: { sample_size: 12 },
      degraded: false,
      uncertainty_note: '样本有限，请结合现场判断',
    },
    provider: 'mock',
  };
  const evidence = readAdviceEvidence(advice);
  assert.equal(evidence.windowText, '2026-12-01 ~ 2026-12-15');
  assert.equal(evidence.sampleSizeText, '12 条');
  assert.equal(evidence.uncertaintyText, '样本有限，请结合现场判断');
  assert.equal(evidence.degraded, false);
  assert.equal(evidence.notice, undefined);

  const degraded = readAdviceEvidence({
    provider: 'degraded',
    content_json: {
      evidence: { window_start: '2026-12-01', window_end: '2026-12-15', sample_size: 0 },
      degraded: true,
      notice: AI_DEGRADED_NOTICE,
      degraded_reason: 'provider_not_configured',
    },
  });
  assert.equal(degraded.degraded, true);
  assert.equal(degraded.notice, AI_DEGRADED_NOTICE);
  assert.equal(degraded.degradedReason, 'provider_not_configured');
  assert.equal(degraded.sampleSizeText, '0 条');

  const fallback = readAdviceEvidence({ degraded: true, content_json: {} });
  assert.equal(fallback.windowText, '未提供证据窗口');
  assert.equal(fallback.sampleSizeText, '未提供');
  assert.equal(fallback.uncertaintyText, '未提供不确定性说明');
  assert.equal(fallback.notice, AI_DEGRADED_NOTICE);
});

test('formatAdviceText：素材助手四种任务输出可编辑多行文本', () => {
  const copywriting = formatAdviceText({
    task_type: 'material.copywriting',
    content_json: {
      text: '主文案',
      variants: ['备选一', '备选二'],
    },
  });
  assert.match(copywriting, /主文案/);
  assert.match(copywriting, /1\. 备选一/);
  assert.match(copywriting, /2\. 备选二/);

  const poster = formatAdviceText({
    task_type: 'material.poster_copy',
    content_json: {
      headline: '夜宵时光 · 今日场次上线',
      subhead: '夜宵时段限定',
      bullets: ['当日新鲜备料', '到店核销'],
      cta: '立即查看今日场次',
    },
  });
  assert.match(poster, /标题：夜宵时光 · 今日场次上线/);
  assert.match(poster, /- 当日新鲜备料/);
  assert.match(poster, /行动号召：立即查看今日场次/);

  const script = formatAdviceText({
    task_type: 'material.short_video_script',
    content_json: {
      title: '深夜食堂：今晚吃什么',
      scenes: [
        { seq: 1, duration_s: 5, visual: '门头全景', narration: '欢迎光临' },
        { seq: 2, duration_s: 12, visual: '菜品特写', narration: '招牌搭配' },
      ],
    },
  });
  assert.match(script, /标题：深夜食堂：今晚吃什么/);
  assert.match(script, /1\.｜约 5 秒｜画面：门头全景｜口播：欢迎光临/);
  assert.match(script, /2\.｜约 12 秒｜画面：菜品特写/);

  const outline = formatAdviceText({
    task_type: 'material.live_outline',
    content_json: {
      title: '夜宵档口直播提纲',
      sections: [
        { heading: '开场暖场', points: ['门店介绍', '菜单说明'], duration_min: 5 },
        { heading: '互动答疑', points: ['回答问题'], duration_min: 10 },
      ],
    },
  });
  assert.match(outline, /直播提纲：夜宵档口直播提纲/);
  assert.match(outline, /1\. 开场暖场（5 分钟）/);
  assert.match(outline, /- 门店介绍/);
  assert.match(outline, /2\. 互动答疑（10 分钟）/);
});

test('formatAdviceText：经营助手三种任务输出备菜/发布时机/试做建议', () => {
  const prep = formatAdviceText({
    task_type: 'business.prep_forecast',
    content_json: {
      items: [
        {
          dish_id: 'dish-1',
          name: '测试烤串',
          suggested_qty: 8,
          range_low: 5,
          range_high: 10,
          confidence: 'medium',
          rationale: '近窗口销量 5 份',
        },
      ],
      assumptions: ['预测基于历史销量', '未考虑突发天气'],
    },
  });
  assert.match(prep, /备菜建议：/);
  assert.match(prep, /- 测试烤串：建议 8 份（区间 5-10），置信度 medium/);
  assert.match(prep, /依据：近窗口销量 5 份/);
  assert.match(prep, /假设与说明：/);
  assert.match(prep, /- 预测基于历史销量/);

  const emptyPrep = formatAdviceText({
    task_type: 'business.prep_forecast',
    content_json: { items: [], assumptions: ['暂无在售菜品'] },
  });
  assert.match(emptyPrep, /当前暂无可预测的菜品数据/);
  assert.match(emptyPrep, /暂无在售菜品/);

  const timing = formatAdviceText({
    task_type: 'business.publish_timing',
    content_json: {
      suggested_times: [
        { time: '16:00', rationale: '提前预热', confidence: 'low' },
        { time: '20:00', rationale: '晚市补推', confidence: 'medium' },
      ],
    },
  });
  assert.match(timing, /- 16:00：提前预热（置信度 low）/);
  assert.match(timing, /- 20:00：晚市补推（置信度 medium）/);

  const trial = formatAdviceText({
    task_type: 'business.trial_suggestion',
    content_json: {
      ideas: [
        {
          title: '时段经营小份试吃组合',
          rationale: '降低首次尝试门槛',
          evidence_refs: ['证据窗口 2026-12-01 ~ 2026-12-15', '样本量 N=0'],
        },
      ],
    },
  });
  assert.match(trial, /1\. 时段经营小份试吃组合/);
  assert.match(trial, /理由：降低首次尝试门槛/);
  assert.match(trial, /证据：证据窗口 2026-12-01 ~ 2026-12-15；样本量 N=0/);

  const fallback = formatAdviceText({
    task_type: 'material.unknown',
    title: '建议标题',
    content_json: { task_type: 'material.unknown' },
  });
  assert.equal(fallback, '建议标题');
  assert.equal(formatAdviceText({ task_type: 'material.unknown', content_json: { foo: 'bar' } }), '{\n  "foo": "bar"\n}');
});
