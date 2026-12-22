import { useCallback, useEffect, useMemo, useState } from 'react';
import { useRouter } from '@tarojs/taro';
import { View, Text } from '@tarojs/components';
import AppButton from '../../../components/AppButton';
import FieldInput from '../../../components/FieldInput';
import MerchantPageShell from '../../../components/MerchantPageShell';
import Notice from '../../../components/Notice';
import RouteGuard from '../../../components/RouteGuard';
import {
  SESSION_STATUS_LABELS,
  SLOT_STATUS_LABELS,
  buildDefaultSessionDraft,
  combineDayTime,
  formatDateTime,
  formatYuan,
  statusLabel,
  toTimeInput,
  validateSessionDraft,
} from '../../../config/merchant';
import { getRoute } from '../../../config/routes';
import { useAuth } from '../../../services/auth-context';
import {
  describeApiError,
  fieldErrorMap,
  isSessionExpiredError,
  type ApiErrorDisplay,
} from '../../../services/errors';
import {
  cancelSession,
  changeSessionLocation,
  copySession,
  createDish,
  createSession,
  getSession,
  listDishes,
  listSessions,
  patchSessionMenuItem,
  publishSession,
  updateSession,
  updateTimeSlots,
  type BusinessSession,
  type BusinessSessionDetail,
  type Dish,
  type SessionMenuItem,
  type SessionUpsertRequest,
  type TimeSlot,
} from '../../../services/merchant-trade';
import './index.css';

const route = getRoute('pages/merchant/session-edit/index');

interface DraftItem {
  dish_id: string;
  name: string;
  priceFen: string;
  totalQty: string;
}

interface DraftSlot {
  startTime: string;
  endTime: string;
  capacity: string;
}

function defaultForm() {
  const draft = buildDefaultSessionDraft();
  return {
    title: '',
    day: draft.day,
    startTime: toTimeInput(draft.start_at),
    endTime: toTimeInput(draft.end_at),
    address: '',
    lat: '',
    lng: '',
    note: '',
  };
}

function parseYuanToFen(input: string): number | null {
  const value = Number(input.trim());
  if (!Number.isFinite(value) || value < 0) {
    return null;
  }
  return Math.round(value * 100);
}

function parseOptionalNumber(input: string): number | null | undefined {
  const trimmed = input.trim();
  if (!trimmed) {
    return undefined;
  }
  const value = Number(trimmed);
  return Number.isFinite(value) ? value : null;
}

function SessionEditContent() {
  const auth = useAuth();
  const router = useRouter();
  const routeId = typeof router.params?.id === 'string' ? router.params.id : '';

  const [sessions, setSessions] = useState<BusinessSession[]>([]);
  const [dishes, setDishes] = useState<Dish[]>([]);
  const [activeId, setActiveId] = useState('');
  const [detail, setDetail] = useState<BusinessSessionDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [error, setError] = useState<ApiErrorDisplay | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [actionSuccess, setActionSuccess] = useState('');
  const [locationNotice, setLocationNotice] = useState('');
  const [cancelResult, setCancelResult] = useState('');
  const [cancelPending, setCancelPending] = useState(false);

  const [form, setForm] = useState(defaultForm);
  const [formItems, setFormItems] = useState<DraftItem[]>([]);
  const [formSlots, setFormSlots] = useState<DraftSlot[]>([]);
  const [slotCapacities, setSlotCapacities] = useState<Record<string, string>>({});

  const [newDishName, setNewDishName] = useState('');
  const [newDishPriceYuan, setNewDishPriceYuan] = useState('');
  const [menuPriceYuan, setMenuPriceYuan] = useState('');
  const [menuQty, setMenuQty] = useState('10');
  const [slotStart, setSlotStart] = useState('18:00');
  const [slotEnd, setSlotEnd] = useState('20:00');
  const [slotCapacity, setSlotCapacity] = useState('20');

  const [newLocation, setNewLocation] = useState('');
  const [locationReason, setLocationReason] = useState('');
  const [cancelReason, setCancelReason] = useState('');

  const activeSession = detail?.session;

  const handleFailure = useCallback(
    (caught: unknown) => {
      if (isSessionExpiredError(caught)) {
        auth.clearSession();
        return;
      }
      const display = describeApiError(caught);
      setError(display);
      setFieldErrors(fieldErrorMap(display.fieldErrors));
    },
    [auth],
  );

  const applyDetail = useCallback((next: BusinessSessionDetail) => {
    const session = next.session;
    setForm({
      title: session.title ?? '',
      day: session.day,
      startTime: toTimeInput(session.start_at),
      endTime: toTimeInput(session.end_at),
      address: session.address ?? '',
      lat: typeof session.lat === 'number' ? String(session.lat) : '',
      lng: typeof session.lng === 'number' ? String(session.lng) : '',
      note: session.note ?? '',
    });
    const items = session.items ?? [];
    setFormItems(
      items.map((item) => ({
        dish_id: item.dish_id,
        name: item.name,
        priceFen: String(item.price_fen),
        totalQty: String(item.total_qty),
      })),
    );
    const slots = session.slots ?? [];
    setFormSlots(
      slots.map((slot) => ({
        startTime: toTimeInput(slot.start_at),
        endTime: toTimeInput(slot.end_at),
        capacity: String(slot.capacity),
      })),
    );
    const capacityMap: Record<string, string> = {};
    for (const slot of slots) {
      capacityMap[slot.id] = String(slot.capacity);
    }
    setSlotCapacities(capacityMap);
    setNewLocation(session.address ?? '');
    setLocationNotice('');
    setCancelPending(false);
  }, []);

  const selectSession = useCallback(
    async (id: string) => {
      setActiveId(id);
      setError(null);
      setFieldErrors({});
      setActionSuccess('');
      setCancelResult('');
      setBusyAction('select');
      try {
        const next = await getSession(id);
        setDetail(next);
        applyDetail(next);
      } catch (caught) {
        handleFailure(caught);
      } finally {
        setBusyAction(null);
      }
    },
    [applyDetail, handleFailure],
  );

  const loadInitial = useCallback(
    async (preferredId?: string) => {
      setLoading(true);
      setError(null);
      try {
        const [dishPage, sessionPage] = await Promise.all([
          listDishes({ page: 1, page_size: 50 }),
          listSessions({ page: 1, page_size: 100 }),
        ]);
        setDishes(Array.isArray(dishPage.items) ? dishPage.items : []);
        const list = Array.isArray(sessionPage.items) ? sessionPage.items : [];
        setSessions(list);
        const wanted = preferredId || list[0]?.id || '';
        if (wanted) {
          setActiveId(wanted);
          const next = await getSession(wanted);
          setDetail(next);
          applyDetail(next);
        } else {
          setActiveId('');
          setDetail(null);
          setForm(defaultForm());
          setFormItems([]);
          setFormSlots([]);
          setNewLocation('');
        }
      } catch (caught) {
        handleFailure(caught);
      } finally {
        setLoading(false);
      }
    },
    [applyDetail, handleFailure],
  );

  useEffect(() => {
    void loadInitial(routeId);
  }, [loadInitial, routeId]);

  const setField = (key: keyof ReturnType<typeof defaultForm>, value: string) => {
    setForm((prev) => ({ ...prev, [key]: value }));
  };

  function buildPayload(): SessionUpsertRequest | null {
    const errors: Record<string, string> = {};
    const startIso = combineDayTime(form.day, form.startTime);
    const endIso = combineDayTime(form.day, form.endTime);
    const baseErrors = validateSessionDraft({
      day: form.day,
      start_at: startIso ?? '',
      end_at: endIso ?? '',
      address: form.address,
    });
    Object.assign(errors, baseErrors);
    if (!startIso) {
      errors.start_at = '开始时间格式需为 HH:mm';
    }
    if (!endIso) {
      errors.end_at = '结束时间格式需为 HH:mm';
    }
    const lat = parseOptionalNumber(form.lat);
    if (lat === null || (typeof lat === 'number' && (lat < -90 || lat > 90))) {
      errors.lat = '纬度需为 -90 到 90 的数字';
    }
    const lng = parseOptionalNumber(form.lng);
    if (lng === null || (typeof lng === 'number' && (lng < -180 || lng > 180))) {
      errors.lng = '经度需为 -180 到 180 的数字';
    }

    const items = formItems.map((item, index) => {
      const priceFen = Number(item.priceFen.trim());
      const qty = Number.parseInt(item.totalQty.trim(), 10);
      if (!Number.isFinite(priceFen) || priceFen < 0) {
        errors[`items.${index}.price_fen`] = '场次售价需为不小于 0 的数字';
      }
      if (!Number.isFinite(qty) || qty <= 0) {
        errors[`items.${index}.total_qty`] = '库存需为大于 0 的整数';
      }
      return {
        dish_id: item.dish_id,
        price_fen: Number.isFinite(priceFen) ? Math.round(priceFen) : 0,
        total_qty: Number.isFinite(qty) ? qty : 0,
      };
    });

    const slots = formSlots.map((slot, index) => {
      const slotStartIso = combineDayTime(form.day, slot.startTime);
      const slotEndIso = combineDayTime(form.day, slot.endTime);
      const capacity = Number.parseInt(slot.capacity.trim(), 10);
      if (!slotStartIso || !slotEndIso) {
        errors[`slots.${index}`] = '时段开始/结束时间格式需为 HH:mm';
      } else if (new Date(slotStartIso).getTime() >= new Date(slotEndIso).getTime()) {
        errors[`slots.${index}`] = '时段结束时间必须晚于开始时间';
      }
      if (!Number.isFinite(capacity) || capacity <= 0) {
        errors[`slots.${index}.capacity`] = '时段容量需为大于 0 的整数';
      }
      return {
        start_at: slotStartIso ?? '',
        end_at: slotEndIso ?? '',
        capacity: Number.isFinite(capacity) ? capacity : 0,
      };
    });

    setFieldErrors(errors);
    if (Object.keys(errors).length > 0 || !startIso || !endIso) {
      setError({
        code: 'VALIDATION_FAILED',
        message: '请检查场次表单填写',
        fieldErrors: Object.entries(errors).map(([field, message]) => ({ field, message })),
      });
      return null;
    }
    setError(null);
    const payload: SessionUpsertRequest = {
      day: form.day.trim(),
      start_at: startIso,
      end_at: endIso,
      title: form.title.trim() || undefined,
      address: form.address.trim() || undefined,
      lat: typeof lat === 'number' ? lat : undefined,
      lng: typeof lng === 'number' ? lng : undefined,
      note: form.note.trim() || undefined,
    };
    if (items.length > 0) {
      payload.items = items;
    }
    if (slots.length > 0) {
      payload.slots = slots;
    }
    return payload;
  }

  async function perform(actionKey: string, fn: () => Promise<void>) {
    if (busyAction) {
      return;
    }
    setBusyAction(actionKey);
    setError(null);
    setFieldErrors({});
    setActionSuccess('');
    try {
      await fn();
    } catch (caught) {
      handleFailure(caught);
    } finally {
      setBusyAction(null);
    }
  }

  const handleCreate = () =>
    perform('create', async () => {
      const payload = buildPayload();
      if (!payload) {
        return;
      }
      const created = await createSession(payload);
      const next: BusinessSessionDetail = { session: created, orders_summary: {} };
      setSessions((prev) => [created, ...prev.filter((item) => item.id !== created.id)]);
      setActiveId(created.id);
      setDetail(next);
      applyDetail(next);
      setActionSuccess('场次草稿已创建');
    });

  const handleSaveDraft = () =>
    perform('save', async () => {
      if (!activeId) {
        setError({ code: 'VALIDATION_FAILED', message: '请先选择或创建场次', fieldErrors: [] });
        return;
      }
      const payload = buildPayload();
      if (!payload) {
        return;
      }
      const updated = await updateSession(activeId, payload);
      const next: BusinessSessionDetail = {
        session: { ...updated, items: updated.items ?? detail?.session.items, slots: updated.slots ?? detail?.session.slots },
        orders_summary: detail?.orders_summary,
      };
      setSessions((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      setDetail(next);
      applyDetail(next);
      setActionSuccess('草稿已保存');
    });

  const handlePublish = () =>
    perform('publish', async () => {
      if (!activeId) {
        setError({ code: 'VALIDATION_FAILED', message: '请先选择或创建场次', fieldErrors: [] });
        return;
      }
      const updated = await publishSession(activeId);
      const next: BusinessSessionDetail = {
        session: { ...updated, items: updated.items ?? detail?.session.items, slots: updated.slots ?? detail?.session.slots },
        orders_summary: detail?.orders_summary,
      };
      setSessions((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      setDetail(next);
      applyDetail(next);
      setActionSuccess('发布成功');
    });

  const handleCopy = () =>
    perform('copy', async () => {
      const copied = await copySession();
      const next: BusinessSessionDetail = { session: copied, orders_summary: {} };
      setSessions((prev) => [copied, ...prev.filter((item) => item.id !== copied.id)]);
      setActiveId(copied.id);
      setDetail(next);
      applyDetail(next);
      setActionSuccess('已复制昨日菜单为新草稿');
    });

  const handleCreateDish = () =>
    perform('dish', async () => {
      const name = newDishName.trim();
      if (!name) {
        setError({ code: 'VALIDATION_FAILED', message: '请填写新菜品名称', fieldErrors: [] });
        return;
      }
      const price = parseYuanToFen(newDishPriceYuan || '0');
      if (price === null) {
        setError({ code: 'VALIDATION_FAILED', message: '新菜品参考价需为不小于 0 的数字', fieldErrors: [] });
        return;
      }
      const dish = await createDish({ name, price_fen: price, status: 'active' });
      setDishes((prev) => [dish, ...prev.filter((item) => item.id !== dish.id)]);
      setNewDishName('');
      setNewDishPriceYuan('');
      setActionSuccess('菜品已创建并加入菜品库');
    });

  function addDishToDraft(dish: Dish) {
    if (formItems.some((item) => item.dish_id === dish.id)) {
      setError({ code: 'VALIDATION_FAILED', message: '该菜品已在当前场次菜单中', fieldErrors: [] });
      return;
    }
    const priceFen = menuPriceYuan.trim() ? parseYuanToFen(menuPriceYuan) : dish.price_fen;
    const qty = Number.parseInt(menuQty.trim() || '10', 10);
    if (priceFen === null) {
      setError({ code: 'VALIDATION_FAILED', message: '场次售价需为不小于 0 的数字', fieldErrors: [] });
      return;
    }
    if (!Number.isFinite(qty) || qty <= 0) {
      setError({ code: 'VALIDATION_FAILED', message: '库存需为大于 0 的整数', fieldErrors: [] });
      return;
    }
    setError(null);
    setFormItems((prev) => [
      ...prev,
      { dish_id: dish.id, name: dish.name, priceFen: String(priceFen), totalQty: String(qty) },
    ]);
  }

  function addSlot() {
    const startIso = combineDayTime(form.day, slotStart);
    const endIso = combineDayTime(form.day, slotEnd);
    const capacity = Number.parseInt(slotCapacity.trim(), 10);
    if (!startIso || !endIso || new Date(startIso).getTime() >= new Date(endIso).getTime()) {
      setError({ code: 'VALIDATION_FAILED', message: '时段需为合法 HH:mm 且结束时间晚于开始时间', fieldErrors: [] });
      return;
    }
    if (!Number.isFinite(capacity) || capacity <= 0) {
      setError({ code: 'VALIDATION_FAILED', message: '时段容量需为大于 0 的整数', fieldErrors: [] });
      return;
    }
    setError(null);
    setFormSlots((prev) => [...prev, { startTime: slotStart, endTime: slotEnd, capacity: String(capacity) }]);
  }

  const handleToggleSoldOut = (item: SessionMenuItem) =>
    perform(`soldout-${item.id}`, async () => {
      const target = !item.is_sold_out;
      const updated = await patchSessionMenuItem(item.id, { is_sold_out: target });
      setDetail((prev) => {
        if (!prev) {
          return prev;
        }
        const items = (prev.session.items ?? []).map((row) => (row.id === updated.id ? updated : row));
        return { ...prev, session: { ...prev.session, items } };
      });
      setActionSuccess(target ? '已标记售罄' : '已恢复售卖');
    });

  const handleSaveSlotCapacity = (slot: TimeSlot) =>
    perform(`slot-${slot.id}`, async () => {
      const raw = slotCapacities[slot.id] ?? String(slot.capacity);
      const capacity = Number.parseInt(raw, 10);
      if (!Number.isFinite(capacity) || capacity < 0) {
        setError({ code: 'VALIDATION_FAILED', message: '时段容量需为不小于 0 的整数', fieldErrors: [] });
        return;
      }
      const updated = await updateTimeSlots([{ id: slot.id, capacity }]);
      setDetail((prev) => {
        if (!prev) {
          return prev;
        }
        const existing = prev.session.slots ?? [];
        const merged = existing.map((row) => updated.find((item) => item.id === row.id) ?? row);
        return { ...prev, session: { ...prev.session, slots: merged } };
      });
      setActionSuccess('时段容量已更新');
    });

  const handleToggleSlotStatus = (slot: TimeSlot) =>
    perform(`slot-status-${slot.id}`, async () => {
      const nextStatus = slot.status === 'closed' ? 'active' : 'closed';
      const updated = await updateTimeSlots([{ id: slot.id, status: nextStatus }]);
      setDetail((prev) => {
        if (!prev) {
          return prev;
        }
        const existing = prev.session.slots ?? [];
        const merged = existing.map((row) => updated.find((item) => item.id === row.id) ?? row);
        return { ...prev, session: { ...prev.session, slots: merged } };
      });
      setActionSuccess(nextStatus === 'closed' ? '时段已关闭' : '时段已开放');
    });

  const handleChangeLocation = () =>
    perform('location', async () => {
      if (!activeId) {
        setError({ code: 'VALIDATION_FAILED', message: '请先选择场次', fieldErrors: [] });
        return;
      }
      const address = newLocation.trim();
      if (!address) {
        setError({ code: 'VALIDATION_FAILED', message: '请填写新地点', fieldErrors: [] });
        return;
      }
      const updated = await changeSessionLocation(activeId, {
        address,
        reason: locationReason.trim() || undefined,
      });
      setSessions((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      setDetail((prev) => (prev ? { ...prev, session: { ...prev.session, ...updated } } : prev));
      setForm((prev) => ({ ...prev, address }));
      setLocationNotice(updated.status === 'published' ? '已通知顾客' : '地点已保存');
      setActionSuccess('地点已更新');
      setLocationReason('');
    });

  const handleCancelSession = () =>
    perform('cancel', async () => {
      if (!activeId) {
        setError({ code: 'VALIDATION_FAILED', message: '请先选择场次', fieldErrors: [] });
        return;
      }
      const paidCount = detail?.orders_summary?.paid_count ?? 0;
      const updated = await cancelSession(activeId, cancelReason.trim() || undefined);
      setSessions((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      setDetail((prev) => (prev ? { ...prev, session: { ...prev.session, ...updated } } : prev));
      setCancelPending(false);
      setCancelReason('');
      setActionSuccess('营业已取消');
      setCancelResult(
        `已通知顾客并触发批量全额退款（涉及已支付订单 ${paidCount} 笔），请在退款处理中跟进。`,
      );
    });

  const menuItems = useMemo(() => activeSession?.items ?? [], [activeSession]);
  const slots = useMemo(() => activeSession?.slots ?? [], [activeSession]);
  const canEditDraft = !activeSession || activeSession.status === 'draft';
  const canManage = activeSession && activeSession.status !== 'cancelled' && activeSession.status !== 'ended';

  return (
    <MerchantPageShell
      title={route.title}
      testId="merchant-session-edit-page"
      description="复制昨日菜单、维护场次菜单/库存/时段与定位，发布营业场次；支持地点变更通知与取消营业批量退款提示。"
    >
      {loading ? (
        <Text className="merchant-status" data-testid="session-edit-loading">
          加载中…
        </Text>
      ) : null}

      {busyAction === 'select' ? (
        <Text className="merchant-status" data-testid="session-detail-loading">
          正在加载场次详情…
        </Text>
      ) : null}
      {error ? (
        <Notice
          variant="error"
          title="操作未完成"
          message={error.message}
          code={error.code}
          testId="session-edit-error"
        />
      ) : null}
      {Object.keys(fieldErrors).length > 0 ? (
        <View className="merchant-card" data-testid="session-edit-field-errors">
          {Object.entries(fieldErrors).map(([field, message]) => (
            <Text key={field} className="merchant-card__hint">
              {field}：{message}
            </Text>
          ))}
        </View>
      ) : null}
      {actionSuccess ? (
        <Notice variant="success" title="操作成功" message={actionSuccess} testId="session-edit-success" />
      ) : null}

      <View className="merchant-card" data-testid="session-actions">
        <Text className="merchant-card__title">场次操作</Text>
        <View className="merchant-actions">
          <AppButton
            label="复制昨日菜单"
            variant="secondary"
            testId="copy-yesterday"
            disabled={Boolean(busyAction)}
            onClick={() => void handleCopy()}
          />
          <AppButton
            label="新建场次"
            testId="session-create"
            disabled={Boolean(busyAction)}
            onClick={() => void handleCreate()}
          />
        </View>
        <Text className="merchant-card__hint">
          复制昨日菜单会沿用上一已发布场次的菜品、价格、库存与时段（库存占用清零），生成新的草稿场次。
        </Text>
      </View>

      <View className="merchant-card" data-testid="session-list">
        <Text className="merchant-card__title">营业场次列表</Text>
        {sessions.length === 0 ? (
          <Text className="merchant-status" data-testid="session-empty">
            暂无场次，可新建或复制昨日菜单
          </Text>
        ) : (
          sessions.map((session) => (
            <View key={session.id} className="merchant-row" data-testid={`session-item-${session.id}`}>
              <Text className="merchant-row__title">
                {session.day} · {session.title || '夜宵场'}
              </Text>
              <Text className="merchant-row__desc">
                {formatDateTime(session.start_at)} - {toTimeInput(session.end_at)}
              </Text>
              <AppButton
                label={session.id === activeId ? '当前场次' : '选择场次'}
                variant="secondary"
                testId={`select-session-${session.id}`}
                disabled={Boolean(busyAction)}
                onClick={() => void selectSession(session.id)}
              />
            </View>
          ))
        )}
      </View>

      {activeSession ? (
        <View className="merchant-card" data-testid="session-active">
          <Text className="merchant-card__title">
            {activeSession.day} · {activeSession.title || '夜宵场'}
          </Text>
          <Text className="merchant-badge" data-testid="session-active-status">
            {statusLabel(SESSION_STATUS_LABELS, activeSession.status)}
          </Text>
          <Text className="merchant-row__desc">
            时间：{formatDateTime(activeSession.start_at)} - {formatDateTime(activeSession.end_at)}
          </Text>
          <Text className="merchant-row__desc">地址：{activeSession.address || '未填写'}</Text>
          {detail?.orders_summary ? (
            <Text className="merchant-row__desc" data-testid="session-orders-summary">
              已支付订单 {detail.orders_summary.paid_count ?? 0} 笔 · 已核销{' '}
              {detail.orders_summary.redeemed_count ?? 0} 笔 · 已支付金额{' '}
              {formatYuan(detail.orders_summary.revenue_fen ?? 0)}
            </Text>
          ) : null}
        </View>
      ) : null}

      <View className="merchant-card" data-testid="session-form-card">
        <Text className="merchant-card__title">{activeSession ? '编辑场次信息' : '新建场次'}</Text>
        <FieldInput
          label="场次标题"
          value={form.title}
          onChange={(value) => setField('title', value)}
          placeholder="选填，如：周五夜宵场"
          testId="session-title-input"
        />
        <FieldInput
          label="营业日"
          value={form.day}
          onChange={(value) => setField('day', value)}
          placeholder="YYYY-MM-DD"
          testId="session-day-input"
        />
        <View className="session-edit__time-row">
          <FieldInput
            label="开始时间"
            value={form.startTime}
            onChange={(value) => setField('startTime', value)}
            placeholder="18:00"
            testId="session-start-input"
          />
          <FieldInput
            label="结束时间"
            value={form.endTime}
            onChange={(value) => setField('endTime', value)}
            placeholder="22:00"
            testId="session-end-input"
          />
        </View>
        <FieldInput
          label="地址"
          value={form.address}
          onChange={(value) => setField('address', value)}
          placeholder="营业地址"
          testId="session-address-input"
        />
        <View className="session-edit__time-row">
          <FieldInput
            label="纬度"
            value={form.lat}
            onChange={(value) => setField('lat', value)}
            placeholder="选填"
            testId="session-lat-input"
          />
          <FieldInput
            label="经度"
            value={form.lng}
            onChange={(value) => setField('lng', value)}
            placeholder="选填"
            testId="session-lng-input"
          />
        </View>
        <FieldInput
          label="场次备注"
          value={form.note}
          onChange={(value) => setField('note', value)}
          placeholder="选填"
          testId="session-note-input"
        />
        <View className="merchant-actions">
          {canEditDraft ? (
            <AppButton
              label="保存草稿"
              variant="secondary"
              testId="save-draft"
              disabled={Boolean(busyAction)}
              onClick={() => void handleSaveDraft()}
            />
          ) : null}
          <AppButton
            label="发布场次"
            testId="session-publish"
            disabled={Boolean(busyAction) || !activeSession || activeSession.status !== 'draft'}
            onClick={() => void handlePublish()}
          />
        </View>
        <Text className="merchant-card__hint">
          发布条件：至少 1 个可售菜品且至少 1 个容量大于 0 的时段。
        </Text>
      </View>

      <View className="merchant-card" data-testid="session-menu-card">
        <Text className="merchant-card__title">菜品库与场次菜单</Text>
        <View className="session-edit__time-row">
          <FieldInput
            label="新菜品名称"
            value={newDishName}
            onChange={setNewDishName}
            placeholder="输入菜品名称"
            testId="new-dish-name"
          />
          <FieldInput
            label="新菜品参考价(元)"
            value={newDishPriceYuan}
            onChange={setNewDishPriceYuan}
            placeholder="例如 28"
            testId="new-dish-price"
          />
        </View>
        <AppButton
          label="新增菜品"
          variant="secondary"
          testId="create-dish"
          disabled={Boolean(busyAction)}
          onClick={() => void handleCreateDish()}
        />

        <View className="session-edit__time-row">
          <FieldInput
            label="场次售价(元)"
            value={menuPriceYuan}
            onChange={setMenuPriceYuan}
            placeholder="留空使用参考价"
            testId="menu-price-input"
          />
          <FieldInput
            label="场次库存"
            value={menuQty}
            onChange={setMenuQty}
            placeholder="例如 10"
            testId="menu-qty-input"
          />
        </View>
        <Text className="merchant-card__hint">菜品库（点击加入当前草稿菜单）：</Text>
        {dishes.length === 0 ? (
          <Text className="merchant-status" data-testid="dish-library-empty">
            菜品库为空，请先新增菜品
          </Text>
        ) : (
          <View data-testid="dish-library">
            {dishes.map((dish) => (
              <View key={dish.id} className="merchant-row" data-testid={`dish-item-${dish.id}`}>
                <Text className="merchant-row__title">
                  {dish.name} · {formatYuan(dish.price_fen)}
                </Text>
                <AppButton
                  label="加入菜单"
                  variant="secondary"
                  testId={`add-dish-${dish.id}`}
                  disabled={Boolean(busyAction) || !canEditDraft}
                  onClick={() => addDishToDraft(dish)}
                />
              </View>
            ))}
          </View>
        )}

        <Text className="merchant-card__hint">草稿菜单项：</Text>
        {formItems.length === 0 ? (
          <Text className="merchant-status" data-testid="form-items-empty">
            尚未添加菜品
          </Text>
        ) : (
          formItems.map((item, index) => (
            <View key={`${item.dish_id}-${index}`} className="merchant-row" data-testid={`form-item-${index}`}>
              <Text className="merchant-row__title">{item.name}</Text>
              <Text className="merchant-row__desc">
                售价 {formatYuan(Number(item.priceFen))} · 库存 {item.totalQty}
              </Text>
              <AppButton
                label="移除"
                variant="text"
                testId={`remove-item-${index}`}
                disabled={Boolean(busyAction)}
                onClick={() => setFormItems((prev) => prev.filter((_, i) => i !== index))}
              />
            </View>
          ))
        )}

        {menuItems.length > 0 ? (
          <View data-testid="session-menu-items">
            <Text className="merchant-card__hint">当前场次菜品（支持售罄/恢复售卖）：</Text>
            {menuItems.map((item) => (
              <View key={item.id} className="merchant-row" data-testid={`session-menu-item-${item.id}`}>
                <Text className="merchant-row__title">{item.name}</Text>
                <Text className="merchant-row__desc">
                  {formatYuan(item.price_fen)} · 库存 {item.total_qty} · 已售 {item.sold_qty} · 剩余{' '}
                  {item.remaining_qty ?? Math.max(item.total_qty - item.sold_qty, 0)}
                </Text>
                {item.is_sold_out ? (
                  <Text className="merchant-badge merchant-badge--warn" data-testid="dish-soldout-tag">
                    已售罄
                  </Text>
                ) : null}
                <AppButton
                  label={item.is_sold_out ? '恢复售卖' : '标记售罄'}
                  variant={item.is_sold_out ? 'secondary' : 'danger'}
                  testId="dish-soldout"
                  disabled={Boolean(busyAction)}
                  onClick={() => void handleToggleSoldOut(item)}
                />
              </View>
            ))}
          </View>
        ) : null}
      </View>

      <View className="merchant-card" data-testid="session-slots-card">
        <Text className="merchant-card__title">时段管理</Text>
        <View className="session-edit__time-row">
          <FieldInput
            label="时段开始"
            value={slotStart}
            onChange={setSlotStart}
            placeholder="18:00"
            testId="slot-start-input"
          />
          <FieldInput
            label="时段结束"
            value={slotEnd}
            onChange={setSlotEnd}
            placeholder="20:00"
            testId="slot-end-input"
          />
          <FieldInput
            label="时段容量"
            value={slotCapacity}
            onChange={setSlotCapacity}
            placeholder="20"
            testId="slot-capacity-input"
          />
        </View>
        <AppButton
          label="添加时段"
          variant="secondary"
          testId="add-slot"
          disabled={Boolean(busyAction) || !canEditDraft}
          onClick={addSlot}
        />
        {formSlots.length === 0 ? (
          <Text className="merchant-status" data-testid="form-slots-empty">
            草稿暂无时段
          </Text>
        ) : (
          formSlots.map((slot, index) => (
            <View key={`${slot.startTime}-${index}`} className="merchant-row" data-testid={`form-slot-${index}`}>
              <Text className="merchant-row__desc">
                草稿时段：{slot.startTime} - {slot.endTime} · 容量 {slot.capacity}
              </Text>
              <AppButton
                label="移除"
                variant="text"
                testId={`remove-slot-${index}`}
                disabled={Boolean(busyAction)}
                onClick={() => setFormSlots((prev) => prev.filter((_, i) => i !== index))}
              />
            </View>
          ))
        )}

        {slots.length > 0 ? (
          <View data-testid="session-slots">
            <Text className="merchant-card__hint">当前场次时段（支持调整容量与开关）：</Text>
            {slots.map((slot) => (
              <View key={slot.id} className="merchant-row" data-testid={`session-slot-${slot.id}`}>
                <Text className="merchant-row__title">
                  {formatDateTime(slot.start_at)} - {toTimeInput(slot.end_at)} ·{' '}
                  {statusLabel(SLOT_STATUS_LABELS, slot.status)}
                </Text>
                <Text className="merchant-row__desc">
                  容量 {slot.capacity} · 已预订 {slot.booked_count ?? 0}
                </Text>
                <FieldInput
                  label={`调整时段容量 ${slot.id}`}
                  value={slotCapacities[slot.id] ?? String(slot.capacity)}
                  onChange={(value) => setSlotCapacities((prev) => ({ ...prev, [slot.id]: value }))}
                  testId={`slot-capacity-${slot.id}`}
                />
                <View className="merchant-actions">
                  <AppButton
                    label="保存容量"
                    variant="secondary"
                    testId={`slot-save-${slot.id}`}
                    disabled={Boolean(busyAction)}
                    onClick={() => void handleSaveSlotCapacity(slot)}
                  />
                  <AppButton
                    label={slot.status === 'closed' ? '开放时段' : '关闭时段'}
                    variant="secondary"
                    testId={`slot-toggle-${slot.id}`}
                    disabled={Boolean(busyAction)}
                    onClick={() => void handleToggleSlotStatus(slot)}
                  />
                </View>
              </View>
            ))}
          </View>
        ) : null}
      </View>

      {activeSession && canManage ? (
        <>
          <View className="merchant-card" data-testid="session-location-card">
            <Text className="merchant-card__title">地点变更</Text>
            <Text className="merchant-card__hint">
              变更已发布场次地址会通知所有已预订顾客；已支付有效订单将自动发起全额退款（不可逆，请谨慎操作）。
            </Text>
            <FieldInput
              label="新地点"
              value={newLocation}
              onChange={setNewLocation}
              placeholder="输入新的营业地址"
              testId="session-edit-location"
            />
            <FieldInput
              label="地点变更原因"
              value={locationReason}
              onChange={setLocationReason}
              placeholder="选填"
              testId="location-reason-input"
            />
            <AppButton
              label="确认变更"
              testId="location-confirm"
              disabled={Boolean(busyAction)}
              onClick={() => void handleChangeLocation()}
            />
            {locationNotice ? (
              <Notice variant="success" title={locationNotice} testId="session-location-notice" />
            ) : null}
          </View>

          <View className="merchant-card" data-testid="session-cancel-card">
            <Text className="merchant-card__title">取消营业</Text>
            <Text className="merchant-card__hint">
              取消营业将通知该场次全部已预订顾客，并对未完成订单批量发起全额退款；历史订单快照会保留。
            </Text>
            <FieldInput
              label="取消原因"
              value={cancelReason}
              onChange={setCancelReason}
              placeholder="选填"
              testId="cancel-reason-input"
            />
            {cancelPending ? (
              <View className="merchant-actions">
                <AppButton
                  label="确认取消营业"
                  variant="danger"
                  testId="session-cancel-confirm"
                  disabled={Boolean(busyAction)}
                  onClick={() => void handleCancelSession()}
                />
                <AppButton
                  label="暂不取消"
                  variant="secondary"
                  testId="session-cancel-abort"
                  onClick={() => setCancelPending(false)}
                />
              </View>
            ) : (
              <AppButton
                label="取消营业"
                variant="danger"
                testId="session-cancel"
                disabled={Boolean(busyAction)}
                onClick={() => setCancelPending(true)}
              />
            )}
          </View>
        </>
      ) : null}

      {cancelResult ? (
        <View className="merchant-card" data-testid="session-cancel-result-card">
          <Notice
            variant="warning"
            title="取消营业已完成"
            message={cancelResult}
            testId="session-cancel-result"
          />
        </View>
      ) : null}
    </MerchantPageShell>
  );
}

/**
 * 场次编辑（T13）：复制昨日菜单/新建草稿/菜单与库存/时段/定位/发布/地点变更通知/取消营业批量退款提示。
 */
export default function MerchantSessionEditPage() {
  return (
    <RouteGuard route={route}>
      <SessionEditContent />
    </RouteGuard>
  );
}
