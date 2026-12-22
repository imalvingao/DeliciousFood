import { useCallback, useEffect, useState } from 'react';
import Taro from '@tarojs/taro';
import { View, Text } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import { REVIEW_STATUS_LABELS, formatDateTime, statusLabel } from '../../../config/merchant';
import { getRoute } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  isFeatureUnavailableError,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  createContent,
  createShareCard,
  deleteContent,
  guessMimeType,
  listMerchantContents,
  readLocalFileBytes,
  uploadMediaAsset,
  type ContentPost,
  type MediaAsset,
  type ShareCard,
} from '../../../services/merchant-content';
import { listSessions, type BusinessSession } from '../../../services/merchant-trade';
import './index.css';

const route = getRoute('pages/merchant/session-media/index');

const CONTENT_TYPES: Array<{ value: string; label: string }> = [
  { value: 'note', label: '图文动态' },
  { value: 'video', label: '视频' },
  { value: 'dish_story', label: '菜品故事' },
  { value: 'event', label: '活动' },
  { value: 'announcement', label: '公告' },
];

function MediaContent() {
  const auth = useAuth();
  const [sessions, setSessions] = useState<BusinessSession[]>([]);
  const [contents, setContents] = useState<ContentPost[]>([]);
  const [assets, setAssets] = useState<MediaAsset[]>([]);
  const [shareCard, setShareCard] = useState<ShareCard | null>(null);
  const [loading, setLoading] = useState(true);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [featureUnavailable, setFeatureUnavailable] = useState<ApiErrorDisplay | null>(null);
  const [successMessage, setSuccessMessage] = useState('');

  const [fileUrl, setFileUrl] = useState('');
  const [fileName, setFileName] = useState('photo.jpg');
  const [mediaKind, setMediaKind] = useState<'image' | 'video'>('image');

  const [contentType, setContentType] = useState('note');
  const [contentTitle, setContentTitle] = useState('');
  const [contentBody, setContentBody] = useState('');
  const [contentMediaUrl, setContentMediaUrl] = useState('');

  const [shareSessionId, setShareSessionId] = useState('');
  const [shareContentId, setShareContentId] = useState('');
  const [shareChannel, setShareChannel] = useState('wechat');

  const handleFailure = useCallback(
    (caught: unknown, unavailableTestId?: string) => {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      const display = describeApiError(caught);
      setError(display);
      if (isFeatureUnavailableError(caught)) {
        setFeatureUnavailable({ ...display, code: unavailableTestId ? display.code : display.code });
      }
    },
    [auth],
  );

  const loadInitial = useCallback(async () => {
    setLoading(true);
    setError(null);
    setFeatureUnavailable(null);
    try {
      const [contentPage, sessionPage] = await Promise.all([
        listMerchantContents({ page: 1, page_size: 20 }),
        listSessions({ page: 1, page_size: 100 }),
      ]);
      setContents(Array.isArray(contentPage.items) ? contentPage.items : []);
      const sessionList = Array.isArray(sessionPage.items) ? sessionPage.items : [];
      setSessions(sessionList);
      if (sessionList[0]) {
        setShareSessionId(sessionList[0].id);
      }
    } catch (caught) {
      handleFailure(caught, 'content-unavailable');
    } finally {
      setLoading(false);
    }
  }, [handleFailure]);

  useEffect(() => {
    void loadInitial();
  }, [loadInitial]);

  async function perform(actionKey: string, fn: () => Promise<void>, unavailable = false) {
    if (busyAction) {
      return;
    }
    setBusyAction(actionKey);
    setError(null);
    setSuccessMessage('');
    if (!unavailable) {
      setFeatureUnavailable(null);
    }
    try {
      await fn();
    } catch (caught) {
      handleFailure(caught, unavailable ? 'content-unavailable' : undefined);
    } finally {
      setBusyAction(null);
    }
  }

  async function pickImage() {
    setMediaKind('image');
    try {
      const result = await Taro.chooseImage({ count: 1, sizeType: ['compressed'] });
      const paths = result?.tempFilePaths ?? [];
      if (paths[0]) {
        setFileUrl(paths[0]);
        setFileName(paths[0].split('/').pop() || 'photo.jpg');
        setError(null);
      }
    } catch (caught) {
      setError(
        describeApiError(
          caught instanceof Error ? caught : new Error('未选择图片或当前环境不支持文件选择'),
        ),
      );
    }
  }

  async function pickVideo() {
    setMediaKind('video');
    try {
      const result = await Taro.chooseVideo({ sourceType: ['album', 'camera'] });
      const path = result?.tempFilePath ?? '';
      if (path) {
        setFileUrl(path);
        setFileName(path.split('/').pop() || 'video.mp4');
        setError(null);
      }
    } catch (caught) {
      setError(
        describeApiError(
          caught instanceof Error ? caught : new Error('未选择视频或当前环境不支持文件选择'),
        ),
      );
    }
  }

  const handleUpload = () =>
    perform('upload', async () => {
      const url = fileUrl.trim();
      if (!url) {
        setError({ code: 'VALIDATION_FAILED', message: '请先选择或填写素材文件地址', fieldErrors: [] });
        return;
      }
      const name = fileName.trim() || (mediaKind === 'video' ? 'video.mp4' : 'photo.jpg');
      const mime = guessMimeType(name, mediaKind);
      const bytes = await readLocalFileBytes(url);
      const asset = await uploadMediaAsset({ bytes, mimeType: mime, filename: name, mediaType: mediaKind });
      setAssets((prev) => [asset, ...prev.filter((item) => item.id !== asset.id)]);
      setContentMediaUrl(asset.url);
      if (mediaKind === 'video') {
        setContentType('video');
      }
      setSuccessMessage(`素材上传成功（${asset.id}），已通过 SHA-256 校验`);
    });

  const handleCreateContent = () =>
    perform(
      'content',
      async () => {
        const title = contentTitle.trim();
        if (!title) {
          setError({ code: 'VALIDATION_FAILED', message: '请填写内容标题', fieldErrors: [] });
          return;
        }
        const mediaUrls = contentMediaUrl
          .split(',')
          .map((item) => item.trim())
          .filter((item) => item.length > 0);
        const post = await createContent({
          type: contentType as 'note' | 'video' | 'dish_story' | 'event' | 'announcement',
          title,
          body: contentBody.trim() || undefined,
          media_urls: mediaUrls.length > 0 ? mediaUrls : undefined,
          draft: false,
        });
        setContents((prev) => [post, ...prev.filter((item) => item.id !== post.id)]);
        setContentTitle('');
        setContentBody('');
        setSuccessMessage(`内容已创建：${post.title}`);
      },
      true,
    );

  const handleDeleteContent = (post: ContentPost) =>
    perform(`delete-${post.id}`, async () => {
      await deleteContent(post.id);
      setContents((prev) => prev.filter((item) => item.id !== post.id));
      setSuccessMessage('内容已删除');
    });

  const handleCreateShareCard = () =>
    perform(
      'share-card',
      async () => {
        const merchantId = auth.merchantAccess.merchantId;
        if (!merchantId) {
          setError({ code: 'VALIDATION_FAILED', message: '缺少商户上下文，无法生成分享卡', fieldErrors: [] });
          return;
        }
        const card = await createShareCard({
          merchant_id: merchantId,
          session_id: shareSessionId || undefined,
          content_id: shareContentId || undefined,
          channel: shareChannel.trim() || 'wechat',
        });
        setShareCard(card);
        setSuccessMessage('分享卡已生成');
      },
      true,
    );

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-session-media-page"
      description="上传采购/备菜图片与视频素材（预签名直传 + SHA-256 校验），发布内容并生成分享卡。"
    >
      {loading ? (
        <Text className="merchant-status" data-testid="session-media-loading">
          加载中…
        </Text>
      ) : null}
      {error ? (
        <Notice
          variant="error"
          title="操作未完成"
          message={error.message}
          code={error.code}
          testId="session-media-error"
        />
      ) : null}
      {featureUnavailable ? (
        <Notice
          variant="info"
          title="内容/素材能力暂不可用"
          message={`${featureUnavailable.message} 当前功能开关可能未开启，稍后可重试。`}
          code={featureUnavailable.code}
          testId="session-media-unavailable"
        />
      ) : null}
      {successMessage ? (
        <Notice variant="success" title="操作成功" message={successMessage} testId="session-media-success" />
      ) : null}

      <View className="merchant-card" data-testid="media-upload-card">
        <Text className="merchant-card__title">上传素材</Text>
        <Text className="merchant-card__hint">
          支持图片（≤10MiB）与视频（≤100MiB）。选择本地文件后上传，服务端会校验 MIME、大小与 SHA-256。
        </Text>
        <View className="merchant-actions">
          <AppButton
            label="选择图片"
            variant="secondary"
            testId="media-pick-image"
            disabled={Boolean(busyAction)}
            onClick={() => void pickImage()}
          />
          <AppButton
            label="选择视频"
            variant="secondary"
            testId="media-pick-video"
            disabled={Boolean(busyAction)}
            onClick={() => void pickVideo()}
          />
        </View>
        <FieldInput
          label="素材文件地址"
          value={fileUrl}
          onChange={setFileUrl}
          placeholder="H5 可填写 data/blob URL 或选择本地文件"
          testId="media-file-url"
        />
        <FieldInput
          label="素材文件名"
          value={fileName}
          onChange={setFileName}
          placeholder="例如 photo.jpg"
          testId="media-file-name"
        />
        <Text className="merchant-row__desc" data-testid="media-kind">
          素材类型：{mediaKind === 'video' ? '视频' : '图片'}
        </Text>
        <View className="merchant-actions">
          <AppButton
            label="上传素材"
            testId="media-upload"
            disabled={Boolean(busyAction)}
            onClick={() => void handleUpload()}
          />
        </View>
        {assets.length > 0 ? (
          <View data-testid="media-assets">
            <Text className="merchant-card__hint">已上传素材：</Text>
            {assets.map((asset) => (
              <View key={asset.id} className="merchant-row" data-testid={`media-asset-${asset.id}`}>
                <Text className="merchant-row__title">
                  {asset.id} · {asset.media_type === 'video' ? '视频' : '图片'} · {asset.status}
                </Text>
                <Text className="merchant-row__desc">{asset.url}</Text>
                <AppButton
                  label="用于内容"
                  variant="secondary"
                  testId={`media-use-${asset.id}`}
                  onClick={() => setContentMediaUrl(asset.url)}
                />
              </View>
            ))}
          </View>
        ) : null}
      </View>

      <View className="merchant-card" data-testid="content-card">
        <Text className="merchant-card__title">发布内容</Text>
        <View className="merchant-actions">
          {CONTENT_TYPES.map((item) => (
            <AppButton
              key={item.value}
              label={item.label}
              variant={contentType === item.value ? 'primary' : 'secondary'}
              testId={`content-type-${item.value}`}
              onClick={() => setContentType(item.value)}
            />
          ))}
        </View>
        <FieldInput
          label="内容标题"
          value={contentTitle}
          onChange={setContentTitle}
          placeholder="请输入标题"
          testId="content-title-input"
        />
        <FieldInput
          label="内容正文"
          value={contentBody}
          onChange={setContentBody}
          placeholder="选填"
          testId="content-body-input"
        />
        <FieldInput
          label="媒体 URL（逗号分隔）"
          value={contentMediaUrl}
          onChange={setContentMediaUrl}
          placeholder="上传素材后自动填入，也可手动填写"
          testId="content-media-input"
        />
        <AppButton
          label="发布内容"
          testId="content-create"
          disabled={Boolean(busyAction)}
          onClick={() => void handleCreateContent()}
        />
        {contents.length > 0 ? (
          <View data-testid="contents-list">
            <Text className="merchant-card__hint">已发布内容：</Text>
            {contents.map((post) => (
              <View key={post.id} className="merchant-row" data-testid={`content-${post.id}`}>
                <Text className="merchant-row__title">
                  {post.title} · {post.type}
                </Text>
                <Text className="merchant-row__desc">
                  审核状态：{statusLabel(REVIEW_STATUS_LABELS, post.review_status)}
                  {post.created_at ? ` · 创建时间 ${formatDateTime(post.created_at)}` : ''}
                </Text>
                <View className="merchant-actions">
                  <AppButton
                    label="用于分享卡"
                    variant="secondary"
                    testId={`content-use-${post.id}`}
                    onClick={() => setShareContentId(post.id)}
                  />
                  <AppButton
                    label="删除"
                    variant="danger"
                    testId={`content-delete-${post.id}`}
                    disabled={Boolean(busyAction)}
                    onClick={() => void handleDeleteContent(post)}
                  />
                </View>
              </View>
            ))}
          </View>
        ) : (
          <Text className="merchant-status" data-testid="contents-empty">
            暂无内容
          </Text>
        )}
      </View>

      <View className="merchant-card" data-testid="share-card-section">
        <Text className="merchant-card__title">生成分享卡</Text>
        <Text className="merchant-card__hint">
          选择关联场次/内容后生成带签名的分享卡落地页与海报地址，用于微信等渠道分享。
        </Text>
        <View className="merchant-actions">
          {sessions.length > 0 ? (
            sessions.map((session) => (
              <AppButton
                key={session.id}
                label={`${session.day} · ${session.title || '夜宵场'}`}
                variant={shareSessionId === session.id ? 'primary' : 'secondary'}
                testId={`share-session-${session.id}`}
                onClick={() => setShareSessionId(session.id)}
              />
            ))
          ) : (
            <Text className="merchant-status" data-testid="share-sessions-empty">
              暂无可关联场次（可不选场次直接生成）
            </Text>
          )}
        </View>
        {contents.length > 0 ? (
          <View className="merchant-actions">
            {contents.map((post) => (
              <AppButton
                key={post.id}
                label={`内容：${post.title}`}
                variant={shareContentId === post.id ? 'primary' : 'secondary'}
                testId={`share-content-${post.id}`}
                onClick={() => setShareContentId(post.id)}
              />
            ))}
          </View>
        ) : null}
        <FieldInput
          label="分享渠道"
          value={shareChannel}
          onChange={setShareChannel}
          placeholder="默认 wechat"
          testId="share-channel-input"
        />
        <View className="merchant-actions">
          <AppButton
            label="生成分享卡"
            testId="share-card-create"
            disabled={Boolean(busyAction)}
            onClick={() => void handleCreateShareCard()}
          />
        </View>
        {shareCard ? (
          <View className="merchant-row" data-testid="share-card-result">
            <Text className="merchant-row__title">分享卡已生成</Text>
            <Text className="merchant-row__desc" data-testid="share-card-landing">
              落地页：{shareCard.landing_url}
            </Text>
            <Text className="merchant-row__desc" data-testid="share-card-image">
              海报：{shareCard.image_url || '—'}
            </Text>
            <Text className="merchant-row__desc" data-testid="share-card-token">
              Token：{shareCard.token}
            </Text>
            <Text className="merchant-row__desc">
              过期时间：{formatDateTime(shareCard.expires_at)}
            </Text>
          </View>
        ) : null}
      </View>
    </MerchantPageShell>
  );
}

/**
 * 场次素材（T13）：素材上传（预签名 + SHA-256 校验）、内容发布/删除、分享卡生成。
 */
export default function MerchantSessionMediaPage() {
  return (
    <RouteGuard route={route}>
      <MediaContent />
    </RouteGuard>
  );
}
