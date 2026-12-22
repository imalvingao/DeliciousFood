import { useCallback, useEffect, useState } from 'react';
import Taro from '@tarojs/taro';
import { View, Text, Textarea } from '@tarojs/components';
import AppButton from './AppButton';
import FieldInput from './FieldInput';
import MerchantPageShell from './MerchantPageShell';
import Notice from './Notice';
import { formatDateTime } from '../config/merchant';
import {
  AI_DEGRADED_NOTICE,
  AI_NO_AUTO_PUBLISH_NOTE,
  AI_TASK_OPTIONS,
  buildAdviceConstraints,
  findTaskOption,
  formatAdviceText,
  isAssistantEnabled,
  isStatusDegraded,
  readAdviceEvidence,
  taskLabel,
  type AiAssistantKey,
} from '../config/ai-assistant';
import { useAuth } from '../services/auth-context';
import {
  createAiAdvice,
  feedbackAiAdvice,
  getAiAdvice,
  getAiStatus,
  listAiAdvice,
  type AiAdvice,
  type AiFeedbackRequest,
  type AiStatusResponse,
} from '../services/ai-assistant';
import {
  describeApiError,
  formatRateLimitedMessage,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../services/errors';
import './AiAssistantWorkspace.css';

const POLL_INTERVAL_MS = 250;
const POLL_MAX_ATTEMPTS = 40;

const ADVICE_STATUS_LABELS: Record<string, string> = {
  queued: '生成中',
  running: '生成中',
  succeeded: '已生成',
  failed: '生成失败',
};

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, ms);
  });
}

function toErrorDisplay(caught: unknown): ApiErrorDisplay {
  const display = describeApiError(caught);
  return { ...display, message: formatRateLimitedMessage(display) };
}

async function pollAiAdvice(jobId: string): Promise<AiAdvice> {
  for (let attempt = 0; attempt < POLL_MAX_ATTEMPTS; attempt += 1) {
    const detail = await getAiAdvice(jobId);
    if (detail.status === 'succeeded' || detail.status === 'failed') {
      return detail;
    }
    await sleep(POLL_INTERVAL_MS);
  }
  throw new Error('AI 建议生成超时，请稍后在历史记录中查看');
}

function feedbackDoneFrom(advice: AiAdvice | null): 'adopted' | 'not_adopted' | null {
  const adopted = advice?.feedback?.adopted;
  if (adopted === true) return 'adopted';
  if (adopted === false) return 'not_adopted';
  return null;
}

interface AiAssistantWorkspaceProps {
  assistant: AiAssistantKey;
  title: string;
  testId: string;
  description: string;
}

type StatusPhase = 'loading' | 'ready' | 'error';

/**
 * 商户工作台 AI 助手工作区（T21）：
 * - 素材助手：群文案 / 海报文案 / 短视频脚本 / 直播提纲；
 * - 经营助手：备菜预测 / 发布时机 / 试做建议；
 * - 展示证据窗口、样本量、不确定性说明与降级提示（AI 模型未配置时固定提示）；
 * - 生成结果可编辑、可复制，明确不自动发布；支持采纳/未采纳反馈与历史建议查看。
 */
export default function AiAssistantWorkspace({
  assistant,
  title,
  testId,
  description,
}: AiAssistantWorkspaceProps) {
  const auth = useAuth();
  const merchantId = auth.merchantAccess.merchantId;
  const clearSession = auth.clearSession;
  const taskOptions = AI_TASK_OPTIONS[assistant];

  const [statusPhase, setStatusPhase] = useState<StatusPhase>('loading');
  const [aiStatus, setAiStatus] = useState<AiStatusResponse | null>(null);
  const [statusError, setStatusError] = useState<ApiErrorDisplay | null>(null);

  const [taskType, setTaskType] = useState(taskOptions[0]?.value ?? '');
  const [inputValue, setInputValue] = useState('');
  const [generating, setGenerating] = useState(false);
  const [pendingNote, setPendingNote] = useState('');
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [successMessage, setSuccessMessage] = useState('');

  const [result, setResult] = useState<AiAdvice | null>(null);
  const [editedText, setEditedText] = useState('');
  const [feedbackNote, setFeedbackNote] = useState('');
  const [feedbackBusy, setFeedbackBusy] = useState(false);
  const [feedbackDone, setFeedbackDone] = useState<'adopted' | 'not_adopted' | null>(null);

  const [history, setHistory] = useState<AiAdvice[]>([]);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState<ApiErrorDisplay | null>(null);

  const loadStatus = useCallback(async () => {
    setStatusPhase('loading');
    setStatusError(null);
    try {
      const data = await getAiStatus();
      setAiStatus(data);
      setStatusPhase('ready');
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      setStatusError(toErrorDisplay(caught));
      setStatusPhase('error');
    }
  }, [clearSession]);

  useEffect(() => {
    void loadStatus();
  }, [loadStatus]);

  const enabled = statusPhase === 'ready' && isAssistantEnabled(aiStatus, assistant);

  const loadHistory = useCallback(async () => {
    if (!merchantId) {
      setHistory([]);
      return;
    }
    setHistoryLoading(true);
    setHistoryError(null);
    try {
      const page = await listAiAdvice({
        scope_type: 'merchant',
        scope_id: merchantId,
        assistant_type: assistant,
        page: 1,
        page_size: 10,
      });
      setHistory(Array.isArray(page.items) ? page.items : []);
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      setHistoryError(toErrorDisplay(caught));
    } finally {
      setHistoryLoading(false);
    }
  }, [assistant, clearSession, merchantId]);

  useEffect(() => {
    if (enabled) {
      void loadHistory();
    }
  }, [enabled, loadHistory]);

  const handleFailure = useCallback(
    (caught: unknown) => {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      setError(toErrorDisplay(caught));
    },
    [clearSession],
  );

  const handleSelectTask = (value: string) => {
    if (generating || value === taskType) {
      return;
    }
    setTaskType(value);
    setInputValue('');
  };

  async function handleGenerate() {
    if (generating) {
      return;
    }
    if (!merchantId) {
      setError({ code: 'VALIDATION_FAILED', message: '缺少商户上下文，无法生成建议', fieldErrors: [] });
      return;
    }
    const option = findTaskOption(assistant, taskType);
    const constraints = option ? buildAdviceConstraints(option, inputValue) : undefined;

    setGenerating(true);
    setError(null);
    setSuccessMessage('');
    setPendingNote('已提交生成任务，正在生成…');
    setResult(null);
    setEditedText('');
    setFeedbackNote('');
    setFeedbackDone(null);
    try {
      const accepted = await createAiAdvice({
        assistant_type: assistant,
        task_type: taskType,
        scope_type: 'merchant',
        scope_id: merchantId,
        ...(constraints ? { constraints } : {}),
      });
      const detail = await pollAiAdvice(accepted.job_id);
      if (detail.status === 'failed') {
        throw new Error(detail.summary || 'AI 建议生成失败，请稍后重试');
      }
      setResult(detail);
      setEditedText(formatAdviceText(detail));
      setPendingNote('');
      setSuccessMessage('AI 建议已生成，可编辑后复制使用（不会自动发布）');
      await loadHistory();
    } catch (caught) {
      setPendingNote('');
      handleFailure(caught);
    } finally {
      setGenerating(false);
    }
  }

  async function handleCopy() {
    setError(null);
    setSuccessMessage('');
    if (!editedText.trim()) {
      setError({ code: 'VALIDATION_FAILED', message: '生成结果为空，无法复制', fieldErrors: [] });
      return;
    }
    try {
      await Taro.setClipboardData({ data: editedText });
      setSuccessMessage('已复制到剪贴板，请自行粘贴发布');
    } catch (caught) {
      handleFailure(caught);
    }
  }

  async function handleFeedback(adopted: boolean) {
    if (!result || feedbackBusy) {
      return;
    }
    setFeedbackBusy(true);
    setError(null);
    setSuccessMessage('');
    try {
      const payload: AiFeedbackRequest = { adopted };
      const note = feedbackNote.trim();
      if (note) {
        payload.effect_note = note;
      }
      const updated = await feedbackAiAdvice(result.id, payload);
      setResult((prev) => (prev && prev.id === result.id ? { ...prev, ...updated } : prev));
      setHistory((prev) =>
        prev.map((item) => (item.id === result.id ? { ...item, ...updated } : item)),
      );
      setFeedbackDone(adopted ? 'adopted' : 'not_adopted');
      setFeedbackNote('');
      setSuccessMessage('反馈已提交，感谢你的评价');
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setFeedbackBusy(false);
    }
  }

  function handleViewHistory(item: AiAdvice) {
    if (item.status !== 'succeeded') {
      return;
    }
    setError(null);
    setResult(item);
    setEditedText(formatAdviceText(item));
    setFeedbackNote('');
    setFeedbackDone(feedbackDoneFrom(item));
    setSuccessMessage('已载入历史建议');
  }

  const currentOption = findTaskOption(assistant, taskType) ?? taskOptions[0];
  const evidence = result ? readAdviceEvidence(result) : null;
  const statusDegraded = isStatusDegraded(aiStatus);

  return (
    <MerchantPageShell title={title} testId={testId} description={description}>
      {statusPhase === 'loading' ? (
        <Text className="merchant-status" data-testid="ai-status-loading">
          AI 服务状态加载中…
        </Text>
      ) : null}

      {statusPhase === 'error' && statusError ? (
        <View data-testid="ai-status-error-box">
          <Notice
            variant="error"
            title="AI 服务状态加载失败"
            message={statusError.message}
            code={statusError.code}
            testId="ai-status-error"
          />
          <AppButton
            label="重试"
            variant="secondary"
            testId="ai-status-retry"
            onClick={() => void loadStatus()}
          />
        </View>
      ) : null}

      {statusPhase === 'ready' && statusDegraded ? (
        <Notice
          variant="warning"
          title="AI 服务降级"
          message={AI_DEGRADED_NOTICE}
          testId="ai-degraded-banner"
        />
      ) : null}

      {statusPhase === 'ready' && !enabled ? (
        <Notice
          variant="info"
          title="AI 助手暂未开启"
          message={aiStatus?.message?.trim() || '该助手功能开关已关闭，暂时无法使用。'}
          testId="ai-assistant-disabled"
        />
      ) : null}

      {statusPhase === 'ready' && enabled ? (
        <>
          {error ? (
            <Notice
              variant="error"
              title="操作未完成"
              message={error.message}
              code={error.code}
              testId="ai-error"
            />
          ) : null}
          {successMessage ? (
            <Notice
              variant="success"
              title="操作成功"
              message={successMessage}
              testId="ai-success"
            />
          ) : null}

          <View className="merchant-card" data-testid="ai-form-card">
            <Text className="merchant-card__title">选择生成任务</Text>
            <View className="merchant-actions">
              {taskOptions.map((option) => (
                <AppButton
                  key={option.value}
                  label={option.label}
                  variant={taskType === option.value ? 'primary' : 'secondary'}
                  testId={`ai-task-${option.value}`}
                  disabled={generating}
                  onClick={() => handleSelectTask(option.value)}
                />
              ))}
            </View>
            {currentOption ? (
              <FieldInput
                label={currentOption.inputLabel}
                value={inputValue}
                onChange={setInputValue}
                placeholder={currentOption.inputPlaceholder}
                testId="ai-input"
              />
            ) : null}
            <Text className="merchant-card__hint">
              输入可选的风格或主题说明，AI 将结合真实经营数据生成可编辑建议；{AI_NO_AUTO_PUBLISH_NOTE}
            </Text>
            <View className="merchant-actions">
              <AppButton
                label={generating ? '生成中…' : '生成建议'}
                testId="ai-generate"
                disabled={generating}
                onClick={() => void handleGenerate()}
              />
            </View>
            {generating ? (
              <Text className="merchant-status" data-testid="ai-generating">
                AI 生成中，请稍候…
              </Text>
            ) : null}
            {pendingNote ? (
              <Text className="merchant-status" data-testid="ai-pending">
                {pendingNote}
              </Text>
            ) : null}
          </View>

          {result && evidence ? (
            <View className="merchant-card" data-testid="ai-result">
              <View className="merchant-actions">
                <Text className="merchant-card__title">
                  生成结果 · {taskLabel(assistant, result.task_type)}
                </Text>
                {evidence.degraded ? (
                  <Text
                    className="merchant-badge merchant-badge--warn"
                    data-testid="ai-result-degraded-badge"
                  >
                    降级输出
                  </Text>
                ) : null}
              </View>
              {evidence.degraded ? (
                <Notice
                  variant="warning"
                  title="降级输出"
                  message={evidence.notice ?? AI_DEGRADED_NOTICE}
                  testId="ai-result-degraded"
                />
              ) : null}
              <View data-testid="ai-result-evidence">
                <Text className="merchant-row__desc" data-testid="ai-result-window">
                  证据窗口：{evidence.windowText}
                </Text>
                <Text className="merchant-row__desc" data-testid="ai-result-sample">
                  样本量：{evidence.sampleSizeText}
                </Text>
                <Text className="merchant-row__desc" data-testid="ai-result-uncertainty">
                  不确定性说明：{evidence.uncertaintyText}
                </Text>
                {evidence.degradedReason ? (
                  <Text className="merchant-row__desc" data-testid="ai-result-degraded-reason">
                    降级原因：{evidence.degradedReason}
                  </Text>
                ) : null}
                {result.confidence ? (
                  <Text className="merchant-row__desc" data-testid="ai-result-confidence">
                    置信度：{result.confidence}
                  </Text>
                ) : null}
              </View>
              <Text className="merchant-card__hint" data-testid="ai-result-no-auto-publish">
                {AI_NO_AUTO_PUBLISH_NOTE}
              </Text>
              <View className="merchant-field">
                <Text className="merchant-field__label">可编辑生成结果</Text>
                <Textarea
                  className="merchant-input ai-result-textarea"
                  value={editedText}
                  placeholder="生成结果将在此显示"
                  maxlength={5000}
                  nativeProps={{
                    'aria-label': '可编辑生成结果',
                    'data-testid': 'ai-result-editor',
                  }}
                  onInput={(event) => setEditedText(event.detail.value)}
                />
              </View>
              <View className="merchant-actions">
                <AppButton label="复制结果" testId="ai-copy" onClick={() => void handleCopy()} />
                <AppButton
                  label="恢复原文"
                  variant="secondary"
                  testId="ai-reset-text"
                  onClick={() => setEditedText(formatAdviceText(result))}
                />
              </View>
              <FieldInput
                label="效果说明（可选）"
                value={feedbackNote}
                onChange={setFeedbackNote}
                placeholder="如：已用于今晚群发，咨询增加"
                testId="ai-feedback-note"
              />
              <View className="merchant-actions">
                <AppButton
                  label="已采纳"
                  testId="ai-feedback-adopt"
                  disabled={feedbackBusy}
                  onClick={() => void handleFeedback(true)}
                />
                <AppButton
                  label="未采纳"
                  variant="secondary"
                  testId="ai-feedback-not-adopt"
                  disabled={feedbackBusy}
                  onClick={() => void handleFeedback(false)}
                />
              </View>
              {feedbackDone ? (
                <Text
                  className="merchant-badge merchant-badge--success"
                  data-testid="ai-feedback-result"
                >
                  已反馈：{feedbackDone === 'adopted' ? '已采纳' : '未采纳'}
                </Text>
              ) : null}
            </View>
          ) : null}

          <View className="merchant-card" data-testid="ai-history-card">
            <View className="merchant-actions">
              <Text className="merchant-card__title">历史建议</Text>
              <AppButton
                label="刷新"
                variant="secondary"
                testId="ai-history-refresh"
                disabled={historyLoading}
                onClick={() => void loadHistory()}
              />
            </View>
            {historyError ? (
              <Notice
                variant="error"
                title="历史建议加载失败"
                message={historyError.message}
                code={historyError.code}
                testId="ai-history-error"
              />
            ) : null}
            {historyLoading && history.length === 0 ? (
              <Text className="merchant-status" data-testid="ai-history-loading">
                历史建议加载中…
              </Text>
            ) : null}
            {!historyLoading && history.length === 0 ? (
              <Text className="merchant-status" data-testid="ai-history-empty">
                暂无历史建议
              </Text>
            ) : null}
            {history.map((item) => {
              const itemEvidence = readAdviceEvidence(item);
              return (
                <View key={item.id} className="merchant-row" data-testid={`ai-history-${item.id}`}>
                  <Text className="merchant-row__title">
                    {taskLabel(assistant, item.task_type)} ·{' '}
                    {ADVICE_STATUS_LABELS[item.status] ?? item.status}
                  </Text>
                  {itemEvidence.degraded ? (
                    <Text className="merchant-badge merchant-badge--warn">降级输出</Text>
                  ) : null}
                  <Text className="merchant-row__desc">
                    生成时间：{formatDateTime(item.created_at)}
                  </Text>
                  <Text className="merchant-row__desc">
                    证据窗口：{itemEvidence.windowText} · 样本量：{itemEvidence.sampleSizeText}
                  </Text>
                  {item.status === 'succeeded' ? (
                    <View className="merchant-actions">
                      <AppButton
                        label="查看"
                        variant="secondary"
                        testId={`ai-history-view-${item.id}`}
                        onClick={() => handleViewHistory(item)}
                      />
                    </View>
                  ) : null}
                </View>
              );
            })}
          </View>
        </>
      ) : null}
    </MerchantPageShell>
  );
}
