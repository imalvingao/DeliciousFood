import { useCallback, useEffect, useRef, useState } from 'react';
import { View, Text, Navigator } from '@tarojs/components';
import Taro from '@tarojs/taro';
import AppButton from './AppButton';
import CustomerErrorNotice from './CustomerErrorNotice';
import LoginPanel from './LoginPanel';
import LogoutButton from './LogoutButton';
import Notice from './Notice';
import RuleSnapshotCard from './RuleSnapshotCard';
import {
  describeCustomerError,
  formatDateTime,
  formatDepositRatio,
  formatTime,
  formatYuan,
  ideaStatusLabel,
  type CustomerErrorDisplay,
} from '../config/customer-flow';
import { orderRoles, roleLabel } from '../config/roles';
import {
  CUSTOMER_BOOKINGS_ROUTE_PATH,
  CUSTOMER_IDEAS_ROUTE_PATH,
  CUSTOMER_PROFILE_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  MERCHANT_LOGIN_ROUTE_PATH,
} from '../config/routes';
import type { LoginResponse } from '../services/auth';
import { useAuth } from '../services/auth-context';
import {
  fetchMerchantToday,
  followMerchant,
  reportShareEvent,
  resolveShareCard,
  unfollowMerchant,
  type MerchantTodayResponse,
} from '../services/customer';
import { safeNavigate } from '../services/navigation';
import './MerchantHome.css';

interface MerchantHomeProps {
  shareToken?: string;
  merchantId?: string;
  sessionId?: string;
  /** 商户主页上下文的登录面板展开状态（由首页在 ?login=1 时控制） */
  showLogin?: boolean;
  onShowLogin?: () => void;
  onLoginSuccess?: (result: LoginResponse) => void;
}

function buildQuery(params: Record<string, string | undefined>): string {
  const pairs = Object.entries(params)
    .filter((entry): entry is [string, string] => typeof entry[1] === 'string' && entry[1].length > 0)
    .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`);
  return pairs.length > 0 ? `?${pairs.join('&')}` : '';
}

function buildShareLink(merchantId: string, sessionId?: string, shareToken?: string): string {
  const query = buildQuery({
    share_token: shareToken,
    merchant_id: shareToken ? undefined : merchantId,
    session_id: sessionId,
  });
  if (typeof window !== 'undefined' && window.location) {
    return `${window.location.origin}${window.location.pathname}${query}`;
  }
  return `/pages/customer/home/index${query}`;
}

/**
 * 商户专属主页（T12）：由群分享卡进入（share_token）或指定 merchant_id。
 * - 解析分享卡（带登录态时自动加入白名单）→ 今日信息（今日场次/下一场、菜单预览、规则快照、内容、共创预览）；
 * - 关注/取消关注商户、进入预约、进入共创提议、生成并分享当前分享卡链接；
 * - 未登录可浏览公开信息，预约/关注/共创引导先登录（复用 T08 登录面板与 RouteGuard）。
 */
export default function MerchantHome({
  shareToken,
  merchantId: initialMerchantId,
  sessionId: initialSessionId,
  showLogin = false,
  onShowLogin,
  onLoginSuccess,
}: MerchantHomeProps) {
  const auth = useAuth();
  const [resolvedMerchantId, setResolvedMerchantId] = useState<string | undefined>(initialMerchantId);
  const [resolvedSessionId, setResolvedSessionId] = useState<string | undefined>(initialSessionId);
  const [shareInvalid, setShareInvalid] = useState(false);
  const [today, setToday] = useState<MerchantTodayResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<CustomerErrorDisplay | null>(null);
  const [followBusy, setFollowBusy] = useState(false);
  const [actionError, setActionError] = useState<CustomerErrorDisplay | null>(null);
  const [actionSuccess, setActionSuccess] = useState<string | null>(null);
  const [shareStatus, setShareStatus] = useState<string | null>(null);
  const reportedViewsRef = useRef<Set<string>>(new Set());

  const loadToday = useCallback(async (merchantId: string) => {
    setLoading(true);
    setError(null);
    try {
      const data = await fetchMerchantToday(merchantId);
      setToday(data);
    } catch (caught) {
      setToday(null);
      setError(describeCustomerError(caught));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (auth.status === 'checking') {
      return;
    }
    let cancelled = false;
    const bootstrap = async () => {
      setActionError(null);
      setShareInvalid(false);
      if (shareToken) {
        try {
          const resolved = await resolveShareCard(shareToken);
          if (cancelled) return;
          if (!resolved.valid || !resolved.merchant_id) {
            setShareInvalid(true);
            setToday(null);
            setLoading(false);
            return;
          }
          const mid = resolved.merchant_id;
          setResolvedMerchantId(mid);
          if (resolved.session_id) {
            setResolvedSessionId(resolved.session_id);
          }
          if (!reportedViewsRef.current.has(shareToken)) {
            reportedViewsRef.current.add(shareToken);
            void reportShareEvent({
              share_card_token: shareToken,
              channel: 'wechat',
              event_type: 'view',
              merchant_id: mid,
              session_id: resolved.session_id ?? initialSessionId,
            }).catch(() => undefined);
          }
          if (!cancelled) {
            await loadToday(mid);
          }
          return;
        } catch (caught) {
          if (cancelled) return;
          setShareInvalid(true);
          setToday(null);
          setLoading(false);
          setActionError(describeCustomerError(caught));
          if (!initialMerchantId) {
            return;
          }
        }
      }
      if (initialMerchantId) {
        setResolvedMerchantId(initialMerchantId);
        await loadToday(initialMerchantId);
        return;
      }
      setLoading(false);
    };
    void bootstrap();
    return () => {
      cancelled = true;
    };
  }, [shareToken, initialMerchantId, initialSessionId, auth.status, loadToday]);

  const merchant = today?.merchant;
  const session = today?.session ?? null;
  const nextSession = today?.next_session ?? null;
  const activeSession = session ?? nextSession;
  const bookingSessionId = session?.id ?? nextSession?.id ?? resolvedSessionId;

  const goBooking = (sessionId?: string) => {
    if (!resolvedMerchantId) return;
    if (auth.status !== 'authenticated') {
      // 未登录时引导回首页登录面板，保留商户/分享上下文，登录后仍停留在商户主页
      const query = buildQuery({
        login: '1',
        merchant_id: resolvedMerchantId,
        session_id: sessionId ?? resolvedSessionId,
        share_token: shareToken,
      });
      safeNavigate(`/pages/customer/home/index${query}`);
      return;
    }
    const query = buildQuery({
      merchant_id: resolvedMerchantId,
      session_id: sessionId ?? resolvedSessionId,
      share_token: shareToken,
    });
    safeNavigate(`/pages/customer/booking/index${query}`);
  };

  const goIdeas = () => {
    if (!resolvedMerchantId) return;
    safeNavigate(`/${CUSTOMER_IDEAS_ROUTE_PATH}?merchant_id=${encodeURIComponent(resolvedMerchantId)}`);
  };

  const handleFollow = async () => {
    if (!resolvedMerchantId) return;
    if (auth.status !== 'authenticated') {
      setActionError({
        code: 'UNAUTHENTICATED',
        message: '请先登录后关注商户',
        fieldErrors: [],
        retryable: false,
      });
      return;
    }
    if (followBusy) return;
    setFollowBusy(true);
    setActionError(null);
    setActionSuccess(null);
    try {
      const following = Boolean(today?.merchant.following);
      if (following) {
        await unfollowMerchant(resolvedMerchantId);
      } else {
        await followMerchant(resolvedMerchantId);
      }
      setToday((prev) => (prev ? { ...prev, merchant: { ...prev.merchant, following: !following } } : prev));
      setActionSuccess(following ? '已取消关注商户' : '已关注商户');
    } catch (caught) {
      setActionError(describeCustomerError(caught));
    } finally {
      setFollowBusy(false);
    }
  };

  const shareLink = resolvedMerchantId
    ? buildShareLink(resolvedMerchantId, bookingSessionId, shareToken)
    : '';

  const handleShare = async () => {
    if (!resolvedMerchantId) return;
    setShareStatus('正在生成分享链接…');
    if (shareToken) {
      try {
        await reportShareEvent({
          share_card_token: shareToken,
          channel: 'wechat',
          event_type: 'share',
          merchant_id: resolvedMerchantId,
          session_id: bookingSessionId,
        });
      } catch {
        // 事件归因失败不影响分享链接生成
      }
    }
    const clipboard = (
      Taro as unknown as { setClipboardData?: (options: { data: string }) => unknown }
    ).setClipboardData;
    if (typeof clipboard === 'function') {
      try {
        await clipboard({ data: shareLink });
      } catch {
        // 剪贴板不可用时仍展示可复制链接
      }
    }
    setShareStatus('分享链接已准备，可复制链接发送给好友。');
  };

  const activeItems = activeSession?.items ?? [];
  const depositRatioText = activeSession?.rule_snapshot?.deposit_ratio_bp
    ? formatDepositRatio(activeSession.rule_snapshot.deposit_ratio_bp)
    : null;
  const nickname = auth.user?.nickname?.trim() || '未命名用户';
  const roleText = orderRoles(auth.roles).map(roleLabel).join(' / ') || '顾客';

  const accountCard = (
    <View className="merchant-home__card merchant-home__account" data-testid="merchant-account">
      {auth.status === 'checking' ? (
        <Text className="merchant-home__status" data-testid="merchant-account-checking">
          正在校验登录状态…
        </Text>
      ) : auth.status === 'error' ? (
        <View className="merchant-home__account-guest">
          <Notice
            variant="error"
            title="登录状态校验失败"
            message={auth.error?.message ?? '请稍后重试'}
            code={auth.error?.code}
            testId="merchant-account-auth-error"
          />
          <AppButton
            label="重试"
            variant="secondary"
            testId="merchant-account-auth-retry"
            onClick={() => {
              void auth.reload();
            }}
          />
        </View>
      ) : auth.status === 'authenticated' ? (
        <>
          <View className="merchant-home__account-head">
            <View className="merchant-home__avatar">
              <Text>{nickname.slice(0, 1)}</Text>
            </View>
            <View className="merchant-home__account-info">
              <Text className="merchant-home__account-name">{nickname}</Text>
              <Text className="merchant-home__meta">
                {roleText}
                {auth.user?.phone_masked ? ` · ${auth.user.phone_masked}` : ''}
              </Text>
            </View>
            <LogoutButton variant="text" testId="merchant-account-logout" label="退出" />
          </View>
          <View className="merchant-home__quick-links" data-testid="merchant-account-links">
            <Navigator
              className="merchant-home__quick-link"
              url={`/${CUSTOMER_BOOKINGS_ROUTE_PATH}`}
              data-testid="merchant-account-bookings"
            >
              <Text>我的订单</Text>
            </Navigator>
            <View
              className="merchant-home__quick-link"
              role="button"
              aria-label="共创提议"
              data-testid="merchant-account-ideas"
              onClick={goIdeas}
            >
              <Text>共创提议</Text>
            </View>
            <Navigator
              className="merchant-home__quick-link"
              url={`/${CUSTOMER_PROFILE_ROUTE_PATH}`}
              data-testid="merchant-account-profile"
            >
              <Text>个人中心</Text>
            </Navigator>
            {auth.hasMerchantAccess ? (
              <Navigator
                className="merchant-home__quick-link"
                url={`/${MERCHANT_DASHBOARD_ROUTE_PATH}`}
                data-testid="merchant-account-workbench"
              >
                <Text>商户工作台</Text>
              </Navigator>
            ) : null}
          </View>
        </>
      ) : (
        <>
          {showLogin ? (
            <View className="merchant-home__login-panel" data-testid="merchant-login-panel">
              <LoginPanel section="customer" onSuccess={onLoginSuccess} />
            </View>
          ) : (
            <View className="merchant-home__account-guest">
              <View className="merchant-home__account-info">
                <Text className="merchant-home__account-name">登录 / 注册</Text>
                <Text className="merchant-home__meta">登录后可预约下单、查看订单、关注商户与参与共创。</Text>
              </View>
              {onShowLogin ? (
                <AppButton label="登录 / 注册" testId="merchant-login-entry" onClick={onShowLogin} />
              ) : null}
            </View>
          )}
          <Navigator
            className="merchant-home__quick-link merchant-home__quick-link--wide"
            url={`/${MERCHANT_LOGIN_ROUTE_PATH}`}
            data-testid="merchant-workbench-login"
          >
            <Text>我是商户，进入商户工作台</Text>
          </Navigator>
        </>
      )}
    </View>
  );

  return (
    <View className="merchant-home" data-testid="merchant-home">
      {shareInvalid ? (
        <Notice
          variant="warning"
          title="分享卡无效或已过期"
          message="请向商户或好友索取新的分享卡链接，或直接进入商户主页。"
          testId="share-card-invalid"
        />
      ) : null}

      {actionError ? (
        <CustomerErrorNotice
          display={actionError}
          title={actionError.code === 'UNAUTHENTICATED' ? '需要登录' : '操作失败'}
          testId={actionError.code === 'UNAUTHENTICATED' ? 'merchant-login-hint' : undefined}
        />
      ) : null}
      {actionSuccess ? <Notice variant="success" message={actionSuccess} testId="merchant-action-success" /> : null}

      {loading && !today ? (
        <View className="merchant-home__card" data-testid="merchant-home-loading">
          <Text className="merchant-home__status">正在加载商户主页…</Text>
        </View>
      ) : null}

      {error ? <CustomerErrorNotice display={error} title="商户主页加载失败" onRetry={() => resolvedMerchantId && void loadToday(resolvedMerchantId)} /> : null}

      {today && merchant ? (
        <>
          <View className="merchant-home__hero">
            <View className="merchant-home__hero-art" aria-hidden="true">
              <View className="merchant-home__hero-lantern merchant-home__hero-lantern--a" />
              <View className="merchant-home__hero-lantern merchant-home__hero-lantern--b" />
              <View className="merchant-home__hero-bowl" />
              <View className="merchant-home__hero-skewer" />
            </View>
            <View className="merchant-home__hero-brand">
              <View className="merchant-home__brand-mark">
                <Text>夜</Text>
              </View>
              <Text className="merchant-home__hero-kicker">夜宵 · 实时预约</Text>
            </View>
            <Text className="merchant-home__hero-title">今晚，吃点好的</Text>
            <Text className="merchant-home__hero-sub">选时段 · 订金锁座 · 到店付余款</Text>
          </View>

          <View className="merchant-home__card merchant-home__merchant-card" data-testid="merchant-card">
            <View className="merchant-home__head">
              <View className="merchant-home__head-info">
                <Text className="merchant-home__merchant-name" data-testid="merchant-name">
                  {merchant.name}
                </Text>
                <View className="merchant-home__chips">
                  {merchant.category ? <Text className="merchant-home__chip">{merchant.category}</Text> : null}
                  {session ? <Text className="merchant-home__chip merchant-home__chip--green">可预订</Text> : null}
                  {depositRatioText ? (
                    <Text className="merchant-home__chip merchant-home__chip--orange">订金 {depositRatioText}</Text>
                  ) : null}
                </View>
              </View>
              {auth.status === 'authenticated' ? (
                <AppButton
                  label={merchant.following ? '已收藏' : '♡ 收藏'}
                  variant={merchant.following ? 'secondary' : 'secondary'}
                  testId="follow-button"
                  disabled={followBusy}
                  onClick={() => {
                    void handleFollow();
                  }}
                />
              ) : null}
            </View>
            {merchant.description ? <Text className="merchant-home__desc">{merchant.description}</Text> : null}
            {merchant.address ? (
              <View className="merchant-home__address-row">
                <Text className="merchant-home__meta" data-testid="merchant-address">
                  地址：{merchant.address}
                </Text>
              </View>
            ) : null}
            {auth.status !== 'authenticated' ? (
              <Text className="merchant-home__login-hint" data-testid="merchant-login-guidance">
                当前为公开浏览；登录后可预约下单、关注商户、参与共创提议与查看订单。
              </Text>
            ) : null}
          </View>

        </>
      ) : null}

      {/* 账户卡固定挂载于单一位置：today 延迟返回时不会在分支间重挂载，保留登录表单状态（I74-186 D6）。 */}
      {accountCard}

      {today && merchant ? (
        <>
          <View className="merchant-home__section" data-testid="today-sessions">
            <View className="merchant-home__section-head">
              <Text className="merchant-home__section-title">今日可约场次</Text>
              {session ? <Text className="merchant-home__section-extra">按时段预约</Text> : null}
            </View>
            {session ? (
              <View
                className="merchant-home__session"
                data-testid="session-card"
                role="button"
                aria-label={`查看场次 ${session.title ?? '今日场次'}`}
                onClick={() => goBooking(session.id)}
              >
                <View className="merchant-home__session-top">
                  <View className="merchant-home__dish-tile">
                    <View className="merchant-home__tile-steam" />
                    <Text className="merchant-home__tile-emoji">🍢</Text>
                  </View>
                  <View className="merchant-home__session-main">
                    <Text className="merchant-home__session-title">{session.title || '今日场次'}</Text>
                    <Text className="merchant-home__meta">
                      时间：{formatDateTime(session.start_at)} - {formatTime(session.end_at)}
                    </Text>
                    {session.address ? <Text className="merchant-home__meta">地点：{session.address}</Text> : null}
                    {session.note ? <Text className="merchant-home__meta">备注：{session.note}</Text> : null}
                  </View>
                </View>
                {(session.slots ?? []).length > 0 ? (
                  <View className="merchant-home__slot-chips">
                    {(session.slots ?? []).map((slot) => {
                      const remaining = Math.max((slot.capacity ?? 0) - (slot.booked_count ?? 0), 0);
                      const label =
                        slot.status === 'full'
                          ? '已满'
                          : slot.status === 'closed'
                            ? '已关闭'
                            : `余 ${remaining}`;
                      return (
                        <View
                          key={slot.id}
                          className={`merchant-home__slot-chip ${slot.status !== 'active' ? 'is-disabled' : ''}`}
                        >
                          <Text>{formatTime(slot.start_at)}-{formatTime(slot.end_at)}</Text>
                          <Text className="merchant-home__slot-count">{label}</Text>
                        </View>
                      );
                    })}
                  </View>
                ) : null}
                <Text className="merchant-home__meta">
                  可选时段：
                  {(session.slots ?? [])
                    .map((slot) => `${formatTime(slot.start_at)}-${formatTime(slot.end_at)}${slot.status === 'full' ? '（已满）' : slot.status === 'closed' ? '（已关闭）' : ''}`)
                    .join('、')}
                </Text>
                {depositRatioText ? (
                  <Text className="merchant-home__deposit-note">
                    订金按菜品 {depositRatioText} 计算，到店付余款
                  </Text>
                ) : null}
                <View className="merchant-home__actions">
                  <AppButton label="选时段预约 ›" testId="booking-entry" onClick={() => goBooking(session.id)} />
                </View>
              </View>
            ) : (
              <View className="merchant-home__empty" data-testid="today-empty">
                <Text className="merchant-home__status">今日暂无已发布场次。</Text>
                {nextSession ? (
                  <View
                    className="merchant-home__session"
                    data-testid="session-card"
                    role="button"
                    aria-label="查看下一场次"
                    onClick={() => goBooking(nextSession.id)}
                  >
                    <Text className="merchant-home__session-title">下一场：{nextSession.title || '即将开场'}</Text>
                    <Text className="merchant-home__meta">
                      时间：{formatDateTime(nextSession.start_at)} - {formatTime(nextSession.end_at)}
                    </Text>
                    {nextSession.address ? <Text className="merchant-home__meta">地点：{nextSession.address}</Text> : null}
                    <View className="merchant-home__actions">
                      <AppButton label="预约下一场" testId="booking-entry-next" onClick={() => goBooking(nextSession.id)} />
                    </View>
                  </View>
                ) : (
                  <Text className="merchant-home__meta">暂无其他待开场场次。</Text>
                )}
              </View>
            )}
          </View>

          {activeItems.length > 0 ? (
            <View className="merchant-home__section" data-testid="session-menu-preview">
              <View className="merchant-home__section-head">
                <Text className="merchant-home__section-title">招牌菜品</Text>
                <Text className="merchant-home__section-extra">场次菜单</Text>
              </View>
              <View className="merchant-home__dish-grid">
                {activeItems.map((item) => (
                  <View key={item.id} className="merchant-home__dish-card" data-testid="menu-preview-item">
                    <View className="merchant-home__dish-media">
                      <View className="merchant-home__dish-tile">
                        <View className="merchant-home__tile-steam" />
                        <Text className="merchant-home__tile-emoji">🍲</Text>
                      </View>
                      {item.is_sold_out ? (
                        <View className="merchant-home__dish-soldout-mask">
                          <Text>已售罄</Text>
                        </View>
                      ) : null}
                    </View>
                    <Text className="merchant-home__menu-name">{item.name}</Text>
                    <View className="merchant-home__menu-row">
                      <Text className="merchant-home__menu-price">{formatYuan(item.price_fen)}</Text>
                      <Text className="merchant-home__menu-stock">
                        {item.is_sold_out ? '已售罄' : `剩余 ${item.remaining_qty ?? 0} 份`}
                      </Text>
                    </View>
                  </View>
                ))}
              </View>
              {(activeItems ?? []).some((item) => item.is_sold_out) ? (
                <Text className="merchant-home__sold-out" data-testid="sold-out-notice">
                  部分菜品已售罄，可在预约页选择其他菜品。
                </Text>
              ) : null}
            </View>
          ) : null}

          {activeSession ? (
            <View className="merchant-home__section">
              <RuleSnapshotCard snapshot={today.rule_snapshot} title="订金与退款规则" testId="home-rule-snapshot" />
            </View>
          ) : null}

          {(today.contents ?? []).length > 0 ? (
            <View className="merchant-home__card" data-testid="merchant-contents">
              <Text className="merchant-home__section-title">商户动态</Text>
              {(today.contents ?? []).map((content) => (
                <View key={content.id} className="merchant-home__content" data-testid="merchant-content-item">
                  <Text className="merchant-home__content-title">{content.title}</Text>
                  {content.body ? <Text className="merchant-home__meta">{content.body}</Text> : null}
                </View>
              ))}
            </View>
          ) : null}

          <View className="merchant-home__card" data-testid="merchant-ideas-preview">
            <View className="merchant-home__head">
              <Text className="merchant-home__section-title">共创提议</Text>
              <AppButton label="参与共创" variant="text" testId="ideas-entry" onClick={goIdeas} />
            </View>
            {(today.ideas_preview ?? []).length > 0 ? (
              (today.ideas_preview ?? []).map((idea) => (
                <View key={idea.id} className="merchant-home__idea" data-testid="ideas-preview-item">
                  <Text className="merchant-home__idea-title">{idea.title}</Text>
                  <Text className="merchant-home__meta">
                    {ideaStatusLabel(idea.status)} · {idea.vote_count ?? 0} 票
                  </Text>
                </View>
              ))
            ) : (
              <Text className="merchant-home__meta">暂无公开提议，欢迎提交第一个共创提议。</Text>
            )}
          </View>

          <View className="merchant-home__card" data-testid="share-card">
            <Text className="merchant-home__section-title">分享卡</Text>
            <Text className="merchant-home__desc">
              {merchant.name} · {activeSession?.title || '邀请好友一起参与'}
            </Text>
            <Text className="merchant-home__share-link" data-testid="share-link">
              {shareLink}
            </Text>
            <AppButton label="分享给好友" testId="share-action" variant="secondary" onClick={() => void handleShare()} />
            {shareStatus ? <Text className="merchant-home__meta" data-testid="share-status">{shareStatus}</Text> : null}
            <View className="merchant-home__actions">
              <AppButton
                label="我的订单"
                variant="text"
                testId="home-bookings-entry"
                onClick={() => safeNavigate(`/${CUSTOMER_BOOKINGS_ROUTE_PATH}`)}
              />
            </View>
          </View>

          <View className="merchant-home__bottom-bar">
            <View
              className="merchant-home__bottom-link"
              role="button"
              aria-label="分享商户主页"
              onClick={() => void handleShare()}
            >
              <Text>分享</Text>
            </View>
            <AppButton
              label={depositRatioText ? `立即预约 · 订金 ${depositRatioText} 起` : '立即预约'}
              testId="booking-entry-bottom"
              onClick={() => goBooking(bookingSessionId)}
            />
          </View>
        </>
      ) : null}
    </View>
  );
}
