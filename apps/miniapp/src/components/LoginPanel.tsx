import { useEffect, useMemo, useState } from 'react';
import { View, Text, Input } from '@tarojs/components';
import AppButton from './AppButton';
import Notice from './Notice';
import {
  CHANNEL_DISABLED_NOTICE,
  CHANNELS_UNAVAILABLE_NOTICE,
  LOGIN_MODES,
  LOGIN_MODE_LABELS,
  buildLoginRequest,
  findLoginChannel,
  hasFieldErrors,
  isChannelLoginDisabled,
  mergeFieldErrors,
  validateLoginForm,
  type FieldErrors,
  type LoginFormValues,
  type LoginMode,
} from '../config/auth-flow';
import type { MiniappSection } from '../config/routes';
import { fetchChannels, type ChannelCapability, type LoginResponse } from '../services/auth';
import { useAuth } from '../services/auth-context';
import {
  describeApiError,
  fieldErrorMap,
  formatRateLimitedMessage,
  isSessionExpiredError,
} from '../services/errors';
import './LoginPanel.css';

interface LoginPanelProps {
  /** 发起登录的入口端：customer（首页登录面板）/ merchant（商户登录页） */
  section: MiniappSection;
  /** 登录成功回调（由页面按 resolvePostLoginDestination 处理跳转/关闭面板） */
  onSuccess?: (result: LoginResponse) => void;
}

const EMPTY_VALUES: LoginFormValues = {
  username: '',
  password: '',
  appId: '',
  code: '',
};

/**
 * 登录/授权面板（T08；对应 T06 POST /v1/auth/login）。
 * - 账号密码：provider=password；
 * - Mock 授权：provider=mock（经 ChannelAdapter mock，联调/测试）；
 * - 微信授权：provider=wechat_miniapp（经 ChannelAdapter wechat）。
 * 渠道能力查询 GET /v1/channels 当前可能 501，按降级提示处理，不阻断授权登录尝试。
 */
export default function LoginPanel({ section, onSuccess }: LoginPanelProps) {
  const auth = useAuth();
  const [mode, setMode] = useState<LoginMode>('password');
  const [values, setValues] = useState<LoginFormValues>(EMPTY_VALUES);
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [submitError, setSubmitError] = useState<{ code: string; message: string } | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [channels, setChannels] = useState<ChannelCapability[] | null>(null);
  const [channelsNotice, setChannelsNotice] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    fetchChannels()
      .then((list) => {
        if (!active) {
          return;
        }
        setChannels(Array.isArray(list) ? list : []);
        setChannelsNotice(null);
      })
      .catch((caught: unknown) => {
        if (!active) {
          return;
        }
        setChannels(null);
        const display = describeApiError(caught);
        setChannelsNotice(
          display.code === 'NOT_IMPLEMENTED'
            ? CHANNELS_UNAVAILABLE_NOTICE
            : `${display.message} ${CHANNELS_UNAVAILABLE_NOTICE}`,
        );
      });
    return () => {
      active = false;
    };
  }, []);

  const channelInfo = useMemo(
    () => (mode === 'password' ? undefined : findLoginChannel(channels, mode)),
    [channels, mode],
  );
  const channelDisabled = mode !== 'password' && isChannelLoginDisabled(channelInfo);

  const updateField = (field: keyof LoginFormValues, value: string) => {
    setValues((prev) => ({ ...prev, [field]: value }));
    setSubmitError(null);
    const errorKey = field === 'appId' ? 'app_id' : field;
    setFieldErrors((prev) => {
      if (!(errorKey in prev)) {
        return prev;
      }
      const next = { ...prev };
      delete next[errorKey];
      return next;
    });
  };

  const selectMode = (nextMode: LoginMode) => {
    if (nextMode === mode) {
      return;
    }
    setMode(nextMode);
    setFieldErrors({});
    setSubmitError(null);
  };

  const handleSubmit = async () => {
    if (submitting) {
      return;
    }
    const localErrors = validateLoginForm(mode, values);
    setFieldErrors(localErrors);
    setSubmitError(null);
    if (hasFieldErrors(localErrors)) {
      return;
    }
    if (channelDisabled) {
      setSubmitError({ code: 'CHANNEL_DISABLED', message: CHANNEL_DISABLED_NOTICE });
      return;
    }
    setSubmitting(true);
    try {
      const request = buildLoginRequest(mode, values);
      const result = await auth.signIn(request);
      onSuccess?.(result);
    } catch (caught) {
      if (isSessionExpiredError(caught) && auth.status === 'authenticated') {
        auth.clearSession();
      }
      const display = describeApiError(caught);
      const serverFieldErrors = fieldErrorMap(display.fieldErrors);
      setFieldErrors(mergeFieldErrors(serverFieldErrors, {}));
      setSubmitError({
        code: display.code,
        message: formatRateLimitedMessage(display),
      });
    } finally {
      setSubmitting(false);
    }
  };

  const fieldErrorText = (key: string): string | undefined => fieldErrors[key];

  return (
    <View className="login-panel" data-testid="login-panel">
      <Text className="login-panel__title">
        {section === 'merchant' ? '商户工作台登录' : '顾客登录'}
      </Text>
      <View className="login-panel__modes" role="tablist">
        {LOGIN_MODES.map((item) => {
          const disabled =
            item !== 'password' && isChannelLoginDisabled(findLoginChannel(channels, item));
          return (
            <View
              key={item}
              className={[
                'login-panel__mode',
                mode === item ? 'login-panel__mode--active' : '',
                disabled ? 'login-panel__mode--disabled' : '',
              ]
                .filter(Boolean)
                .join(' ')}
              role="tab"
              aria-selected={mode === item ? 'true' : 'false'}
              data-testid={`login-mode-${item}`}
              onClick={() => selectMode(item)}
            >
              <Text className="login-panel__mode-label">{LOGIN_MODE_LABELS[item]}</Text>
            </View>
          );
        })}
      </View>

      {mode === 'password' ? (
        <View className="login-panel__fields">
          <View className="login-panel__field">
            <Text className="login-panel__label">账号</Text>
            <Input
              className="login-panel__input"
              value={values.username}
              name="username"
              placeholder="请输入账号"
              maxlength={64}
              nativeProps={{ 'aria-label': '账号', 'data-testid': 'login-username' }}
              onInput={(event) => updateField('username', event.detail.value)}
            />
            {fieldErrorText('username') ? (
              <Text className="login-panel__field-error" data-testid="login-username-error">
                {fieldErrorText('username')}
              </Text>
            ) : null}
          </View>
          <View className="login-panel__field">
            <Text className="login-panel__label">密码</Text>
            <Input
              className="login-panel__input"
              value={values.password}
              name="password"
              password
              placeholder="请输入密码"
              maxlength={72}
              nativeProps={{ 'aria-label': '密码', 'data-testid': 'login-password' }}
              onInput={(event) => updateField('password', event.detail.value)}
            />
            {fieldErrorText('password') ? (
              <Text className="login-panel__field-error" data-testid="login-password-error">
                {fieldErrorText('password')}
              </Text>
            ) : null}
          </View>
        </View>
      ) : null}

      {mode === 'mock' ? (
        <View className="login-panel__fields">
          <View className="login-panel__field">
            <Text className="login-panel__label">Mock 授权码</Text>
            <Input
              className="login-panel__input"
              value={values.code}
              name="mock-code"
              placeholder="请输入任意非空授权码"
              maxlength={128}
              nativeProps={{ 'aria-label': 'Mock 授权码', 'data-testid': 'login-mock-code' }}
              onInput={(event) => updateField('code', event.detail.value)}
            />
            {fieldErrorText('code') ? (
              <Text className="login-panel__field-error" data-testid="login-code-error">
                {fieldErrorText('code')}
              </Text>
            ) : null}
          </View>
          <Text className="login-panel__hint">
            Mock 渠道仅用于联调/测试：授权码经 ChannelAdapter mock 确定性映射为测试身份，不会与真实身份合并。
          </Text>
        </View>
      ) : null}

      {mode === 'wechat' ? (
        <View className="login-panel__fields">
          <View className="login-panel__field">
            <Text className="login-panel__label">AppID</Text>
            <Input
              className="login-panel__input"
              value={values.appId}
              name="wechat-appid"
              placeholder="请输入小程序 AppID"
              maxlength={64}
              nativeProps={{ 'aria-label': 'AppID', 'data-testid': 'login-wechat-appid' }}
              onInput={(event) => updateField('appId', event.detail.value)}
            />
            {fieldErrorText('app_id') ? (
              <Text className="login-panel__field-error" data-testid="login-appid-error">
                {fieldErrorText('app_id')}
              </Text>
            ) : null}
          </View>
          <View className="login-panel__field">
            <Text className="login-panel__label">授权码</Text>
            <Input
              className="login-panel__input"
              value={values.code}
              name="wechat-code"
              placeholder="请输入微信授权 code"
              maxlength={128}
              nativeProps={{ 'aria-label': '授权码', 'data-testid': 'login-wechat-code' }}
              onInput={(event) => updateField('code', event.detail.value)}
            />
            {fieldErrorText('code') ? (
              <Text className="login-panel__field-error" data-testid="login-code-error">
                {fieldErrorText('code')}
              </Text>
            ) : null}
          </View>
          <Text className="login-panel__hint">
            微信授权经 ChannelAdapter wechat 调用 code2session 换取身份；需服务端配置 WECHAT_APP_ID / WECHAT_APP_SECRET，未配置时返回 CHANNEL_UNAUTHORIZED。
          </Text>
        </View>
      ) : null}

      {mode !== 'password' && channelsNotice ? (
        <Text className="login-panel__channel-notice" data-testid="channel-notice">
          {channelsNotice}
        </Text>
      ) : null}
      {mode !== 'password' && channelDisabled ? (
        <Text
          className="login-panel__channel-notice login-panel__channel-notice--disabled"
          data-testid="channel-disabled-notice"
        >
          {CHANNEL_DISABLED_NOTICE}
        </Text>
      ) : null}
      {mode !== 'password' && channelInfo?.note && !channelsNotice ? (
        <Text className="login-panel__hint" data-testid="channel-capability-note">
          {channelInfo.note}
        </Text>
      ) : null}

      {submitError ? (
        <Notice
          variant="error"
          title="登录失败"
          message={submitError.message}
          code={submitError.code}
          testId="login-error"
        />
      ) : null}
      {fieldErrorText('provider') ? (
        <Text className="login-panel__field-error" data-testid="login-provider-error">
          {fieldErrorText('provider')}
        </Text>
      ) : null}

      <View className="login-panel__submit-row">
        <AppButton
          label="登录"
          testId="login-submit"
          disabled={submitting || channelDisabled}
          onClick={() => {
            void handleSubmit();
          }}
        />
      </View>
    </View>
  );
}
