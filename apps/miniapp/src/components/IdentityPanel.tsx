import { useCallback, useEffect, useState } from 'react';
import { View, Text, Input } from '@tarojs/components';
import AppButton from './AppButton';
import Notice from './Notice';
import {
  BIND_CONFIRM_TEXT,
  BIND_PROVIDERS,
  BIND_PROVIDER_LABELS,
  LAST_IDENTITY_NOTICE,
  buildBindRequest,
  canUnbindIdentity,
  hasFieldErrors,
  identityProviderLabel,
  maskIdentityUid,
  validateBindForm,
  type BindFormValues,
  type BindProvider,
  type FieldErrors,
} from '../config/auth-flow';
import { bindIdentity, listIdentities, unbindIdentity, type UserIdentity } from '../services/auth';
import { useAuth } from '../services/auth-context';
import {
  describeApiError,
  fieldErrorMap,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../services/errors';
import './IdentityPanel.css';

function formatDate(value?: string): string {
  if (!value) {
    return '—';
  }
  return value.slice(0, 10);
}

/**
 * 登录方式管理（显式绑定 / 显式解绑，T06 /v1/auth/identities 系列接口）：
 * - 绑定必须勾选显式确认（confirm_merge: true），否则不发起请求；
 * - 解绑需二次确认；仅剩一种登录方式时禁止解绑并提示「至少需要保留一种登录方式」；
 * - 服务端 409（身份已绑定其他账号 / 至少保留一种登录方式）原样展示服务端提示。
 */
export default function IdentityPanel() {
  const { clearSession } = useAuth();
  const [identities, setIdentities] = useState<UserIdentity[] | null>(null);
  const [loadError, setLoadError] = useState<ApiErrorDisplay | null>(null);
  const [actionError, setActionError] = useState<ApiErrorDisplay | null>(null);
  const [actionSuccess, setActionSuccess] = useState<string | null>(null);
  const [pendingUnbindId, setPendingUnbindId] = useState<string | null>(null);
  const [unbindingId, setUnbindingId] = useState<string | null>(null);

  const [bindProvider, setBindProvider] = useState<BindProvider>('phone');
  const [bindPhone, setBindPhone] = useState('');
  const [bindAppId, setBindAppId] = useState('');
  const [bindCode, setBindCode] = useState('');
  const [bindConfirm, setBindConfirm] = useState(false);
  const [bindFieldErrors, setBindFieldErrors] = useState<FieldErrors>({});
  const [bindError, setBindError] = useState<ApiErrorDisplay | null>(null);
  const [bindSuccess, setBindSuccess] = useState<string | null>(null);
  const [binding, setBinding] = useState(false);

  const load = useCallback(async () => {
    setLoadError(null);
    try {
      const list = await listIdentities();
      setIdentities(Array.isArray(list) ? list : []);
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      setLoadError(describeApiError(caught));
    }
  }, [clearSession]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleUnbind = async (id: string) => {
    if (unbindingId) {
      return;
    }
    setUnbindingId(id);
    setActionError(null);
    setActionSuccess(null);
    try {
      await unbindIdentity(id);
      setPendingUnbindId(null);
      setActionSuccess('解绑成功');
      await load();
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      const display = describeApiError(caught);
      setActionError(display);
      setActionSuccess(null);
      if (display.code === 'NOT_FOUND') {
        await load();
      }
    } finally {
      setUnbindingId(null);
    }
  };

  const selectBindProvider = (provider: BindProvider) => {
    setBindProvider(provider);
    setBindFieldErrors({});
    setBindError(null);
    setBindSuccess(null);
  };

  const clearBindFieldError = (key: string) => {
    setBindFieldErrors((prev) => {
      if (!(key in prev)) {
        return prev;
      }
      const next = { ...prev };
      delete next[key];
      return next;
    });
    setBindError(null);
    setBindSuccess(null);
  };

  const handleBind = async () => {
    if (binding) {
      return;
    }
    const values: BindFormValues = {
      provider: bindProvider,
      phone: bindPhone,
      appId: bindAppId,
      code: bindCode,
      confirmMerge: bindConfirm,
    };
    const localErrors = validateBindForm(values);
    setBindFieldErrors(localErrors);
    setBindError(null);
    setBindSuccess(null);
    if (hasFieldErrors(localErrors)) {
      return;
    }
    setBinding(true);
    try {
      const payload = buildBindRequest(values);
      await bindIdentity(payload);
      setBindSuccess(`绑定成功：${BIND_PROVIDER_LABELS[bindProvider]}`);
      setBindPhone('');
      setBindAppId('');
      setBindCode('');
      setBindConfirm(false);
      await load();
    } catch (caught) {
      if (isSessionExpiredError(caught)) {
        clearSession();
        return;
      }
      const display = describeApiError(caught);
      setBindFieldErrors(fieldErrorMap(display.fieldErrors));
      setBindError(display);
    } finally {
      setBinding(false);
    }
  };

  const list = identities ?? [];
  const allowUnbind = canUnbindIdentity(list.length);

  return (
    <View className="identity-panel" data-testid="identity-panel">
      <Text className="identity-panel__title">登录方式管理</Text>
      <Text className="identity-panel__desc">
        绑定/解绑用于登录当前账号的跨平台身份。绑定需显式确认：若该身份已绑定其他账号，不会自动合并，需由本人显式操作。
      </Text>

      {identities === null && !loadError ? (
        <Text className="identity-panel__hint" data-testid="identities-loading">
          正在加载登录方式…
        </Text>
      ) : null}

      {loadError ? (
        <View className="identity-panel__block" data-testid="identities-error">
          <Notice
            variant="error"
            title="加载登录方式失败"
            message={loadError.message}
            code={loadError.code}
          />
          <AppButton
            label="重新加载"
            variant="secondary"
            testId="identities-retry"
            onClick={() => {
              void load();
            }}
          />
        </View>
      ) : null}

      {identities !== null ? (
        <View className="identity-panel__list" data-testid="identity-list">
          {list.length === 0 ? (
            <Text className="identity-panel__hint" data-testid="identities-empty">
              暂无已绑定登录方式
            </Text>
          ) : null}
          {list.map((identity) => (
            <View
              key={identity.id}
              className="identity-item"
              data-testid={`identity-item-${identity.provider}`}
            >
              <View className="identity-item__info">
                <Text className="identity-item__provider">
                  {identityProviderLabel(identity.provider)}
                </Text>
                <Text className="identity-item__uid">
                  {maskIdentityUid(identity.provider, identity.provider_uid)}
                  {identity.app_id ? `（AppID：${identity.app_id}）` : ''}
                </Text>
                <Text className="identity-item__date">
                  绑定时间：{formatDate(identity.bound_at ?? identity.created_at)}
                </Text>
              </View>
              {pendingUnbindId === identity.id ? (
                <View className="identity-item__confirm" data-testid="identity-unbind-prompt">
                  <Text className="identity-item__confirm-text">
                    确认解绑该登录方式？解绑后将无法再用它登录当前账号。
                  </Text>
                  <View className="identity-item__actions">
                    <AppButton
                      label="确认解绑"
                      variant="danger"
                      testId="identity-unbind-confirm"
                      disabled={unbindingId !== null}
                      onClick={() => {
                        void handleUnbind(identity.id);
                      }}
                    />
                    <AppButton
                      label="取消"
                      variant="secondary"
                      testId="identity-unbind-cancel"
                      disabled={unbindingId !== null}
                      onClick={() => setPendingUnbindId(null)}
                    />
                  </View>
                </View>
              ) : (
                <AppButton
                  label="解绑"
                  variant="secondary"
                  testId={`identity-unbind-${identity.provider}`}
                  disabled={!allowUnbind || unbindingId !== null}
                  onClick={() => {
                    setPendingUnbindId(identity.id);
                    setActionError(null);
                    setActionSuccess(null);
                  }}
                />
              )}
            </View>
          ))}
        </View>
      ) : null}

      {identities !== null && !allowUnbind ? (
        <Text className="identity-panel__hint" data-testid="last-identity-notice">
          {LAST_IDENTITY_NOTICE}，当前登录方式不可解绑。
        </Text>
      ) : null}

      {actionError ? (
        <Notice
          variant="error"
          title="解绑失败"
          message={actionError.message}
          code={actionError.code}
          testId="identity-action-error"
        />
      ) : null}
      {actionSuccess ? (
        <Notice variant="success" message={actionSuccess} testId="identity-action-success" />
      ) : null}

      <View className="identity-panel__bind">
        <Text className="identity-panel__subtitle">绑定新的登录方式</Text>
        <View className="identity-panel__providers" role="radiogroup">
          {BIND_PROVIDERS.map((provider) => (
            <View
              key={provider}
              className={[
                'identity-panel__provider',
                bindProvider === provider ? 'identity-panel__provider--active' : '',
              ]
                .filter(Boolean)
                .join(' ')}
              role="radio"
              aria-checked={bindProvider === provider ? 'true' : 'false'}
              data-testid={`bind-provider-${provider}`}
              onClick={() => selectBindProvider(provider)}
            >
              <Text className="identity-panel__provider-label">{BIND_PROVIDER_LABELS[provider]}</Text>
            </View>
          ))}
        </View>

        {bindProvider === 'phone' ? (
          <View className="identity-panel__field">
            <Text className="identity-panel__label">手机号</Text>
            <Input
              className="identity-panel__input"
              value={bindPhone}
              name="bind-phone"
              placeholder="请输入要绑定的手机号"
              maxlength={20}
              nativeProps={{ 'aria-label': '绑定手机号', 'data-testid': 'bind-phone-input' }}
              onInput={(event) => {
                setBindPhone(event.detail.value);
                clearBindFieldError('phone');
              }}
            />
            {bindFieldErrors.phone ? (
              <Text className="identity-panel__field-error" data-testid="bind-phone-error">
                {bindFieldErrors.phone}
              </Text>
            ) : null}
          </View>
        ) : (
          <View className="identity-panel__field-group">
            <View className="identity-panel__field">
              <Text className="identity-panel__label">AppID</Text>
              <Input
                className="identity-panel__input"
                value={bindAppId}
                name="bind-appid"
                placeholder="请输入 AppID"
                maxlength={64}
                nativeProps={{ 'aria-label': '绑定 AppID', 'data-testid': 'bind-appid-input' }}
                onInput={(event) => {
                  setBindAppId(event.detail.value);
                  clearBindFieldError('app_id');
                }}
              />
              {bindFieldErrors.app_id ? (
                <Text className="identity-panel__field-error" data-testid="bind-appid-error">
                  {bindFieldErrors.app_id}
                </Text>
              ) : null}
            </View>
            <View className="identity-panel__field">
              <Text className="identity-panel__label">授权码</Text>
              <Input
                className="identity-panel__input"
                value={bindCode}
                name="bind-code"
                placeholder="请输入授权码 code"
                maxlength={128}
                nativeProps={{ 'aria-label': '绑定授权码', 'data-testid': 'bind-code-input' }}
                onInput={(event) => {
                  setBindCode(event.detail.value);
                  clearBindFieldError('code');
                }}
              />
              {bindFieldErrors.code ? (
                <Text className="identity-panel__field-error" data-testid="bind-code-error">
                  {bindFieldErrors.code}
                </Text>
              ) : null}
            </View>
          </View>
        )}

        <View
          className={[
            'identity-panel__confirm',
            bindConfirm ? 'identity-panel__confirm--checked' : '',
          ]
            .filter(Boolean)
            .join(' ')}
          role="checkbox"
          aria-checked={bindConfirm ? 'true' : 'false'}
          data-testid="bind-confirm-checkbox"
          onClick={() => {
            setBindConfirm((prev) => !prev);
            clearBindFieldError('confirm_merge');
          }}
        >
          <Text className="identity-panel__confirm-box">{bindConfirm ? '✓' : ''}</Text>
          <Text className="identity-panel__confirm-text">{BIND_CONFIRM_TEXT}</Text>
        </View>
        {bindFieldErrors.confirm_merge ? (
          <Text className="identity-panel__field-error" data-testid="bind-confirm-error">
            {bindFieldErrors.confirm_merge}
          </Text>
        ) : null}

        {bindError ? (
          <Notice
            variant="error"
            title="绑定失败"
            message={bindError.message}
            code={bindError.code}
            testId="bind-error"
          />
        ) : null}
        {bindSuccess ? (
          <Notice variant="success" message={bindSuccess} testId="bind-success" />
        ) : null}

        <AppButton
          label="绑定身份"
          testId="bind-submit"
          disabled={binding}
          onClick={() => {
            void handleBind();
          }}
        />
      </View>
    </View>
  );
}
