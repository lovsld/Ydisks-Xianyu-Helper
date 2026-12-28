import { useCallback, useEffect, useRef, useState } from 'react';
import { addPairedItem, deletePairedItem, getPairedItems, updatePairedItem } from './api';
import type { PairedItem, PairedItemInput } from './models';

// validatePairedItemDraft 校验录入或修改草稿：密钥去除首尾空白后必填，卡面照片必须已选择资源库图片。
// 返回空串表示通过，否则返回可直接展示的原因；小票照片可选。
export const validatePairedItemDraft = (code: string, keyImageId: number): string => {
  // trimmed 是去除首尾空白后的密钥文本。
  const trimmed = code.trim();
  if (!trimmed) return '请输入密钥';
  if (keyImageId <= 0) return '请选择或上传卡面照片';
  return '';
};

// errorText 把请求失败原因转换为可展示的中文提示；取消的请求不会走到这里。
const errorText = (error: unknown, fallback: string): string => (error instanceof Error && error.message ? error.message : fallback);

// PairedStockResult 暴露库存条目的读取状态和录入、照片修改、删除操作。
export interface PairedStockResult {
  // items 是最近一次成功加载的全部条目，按录入顺序排列。
  items: PairedItem[];
  // loading 表示首次或重载查询仍在进行。
  loading: boolean;
  // error 是最近一次读取或写入失败的提示；成功或开始新操作后清空。
  error: string | null;
  // busy 表示有写入请求在途，期间弹窗锁定其他操作。
  busy: boolean;
  // reload 用当前卡密组重新读取条目列表。
  reload: () => void;
  // addItem 录入一条未售条目；成功返回 true 并自动刷新列表。
  addItem: (input: PairedItemInput) => Promise<boolean>;
  // updateItem 替换一条未售条目的照片；成功返回 true 并自动刷新列表。
  updateItem: (itemId: number, input: PairedItemInput) => Promise<boolean>;
  // removeItem 删除一条未售条目；成功返回 true 并自动刷新列表。
  removeItem: (itemId: number) => Promise<boolean>;
}

// usePairedStock 加载指定卡密组的“卡密+照片”库存条目。cardId 变化时调用方应通过 key 重新挂载；
// 每次读取用独立 AbortController，卸载或重载会取消旧请求，过期响应不会覆盖当前结果。
export const usePairedStock = (cardId: number, onBusy?: (busy: boolean) => void): PairedStockResult => {
  // items 保存最近一次成功加载的条目列表。
  const [items, setItems] = useState<PairedItem[]>([]);
  // loading 表示读取进行中。
  const [loading, setLoading] = useState(true);
  // error 保存最近一次失败提示。
  const [error, setError] = useState<string | null>(null);
  // busy 表示写入进行中；同步通知弹窗锁定其他操作。
  const [busy, setBusy] = useState(false);
  // reloadToken 递增时强制重新读取条目列表。
  const [reloadToken, setReloadToken] = useState(0);
  // onBusyRef 保存最新的忙碌回调，避免闭包捕获旧函数。
  const onBusyRef = useRef(onBusy);
  onBusyRef.current = onBusy;

  // setBusyState 统一写入忙碌状态并通知弹窗。
  const setBusyState = useCallback(/* next 表示写入是否在途；统一更新忙碌状态并通知弹窗回调。 */ (next: boolean) => {
    setBusy(next);
    onBusyRef.current?.(next);
  }, []);

  useEffect(
    // 读取副作用：卡密组或重载令牌变化时发起请求，清理函数取消尚未完成的旧请求。
    () => {
      // controller 绑定本次读取的生命周期。
      const controller = new AbortController();
      setLoading(true);
      setError(null);
      getPairedItems(cardId, undefined, { signal: controller.signal })
        .then(/* result 是本次读取的条目列表，仅当请求未被取消时才写入。 */ result => {
          if (!controller.signal.aborted) setItems(result);
        })
        .catch(/* failure 是本次读取的失败原因，被取消的请求不展示错误。 */ failure => {
          if (!controller.signal.aborted) setError(errorText(failure, '加载库存条目失败'));
        })
        .finally(/* 仅当前请求结束时才关闭加载状态。 */ () => {
          if (!controller.signal.aborted) setLoading(false);
        });
      // 清理函数：条件变化或卸载时中止尚未完成的读取。
      return /* 清理函数：中止未完成的读取。 */ () => controller.abort();
    },
    [cardId, reloadToken],
  );

  // mutate 执行一次写入并在成功后刷新列表；返回是否成功，失败原因写入 error。
  const mutate = useCallback(/* run 是写入请求，fallback 是失败时的展示提示；成功后重载列表并返回是否成功。 */ async (run: () => Promise<unknown>, fallback: string): Promise<boolean> => {
    setBusyState(true);
    setError(null);
    try {
      await run();
      // 写入成功后立即重载列表，让缩略图与状态反映服务端事实。
      setReloadToken(/* previous 是更新前的令牌。 */ previous => previous + 1);
      return true;
    } catch (/* failure 是写入请求的失败原因。 */ failure: unknown) {
      setError(errorText(failure, fallback));
      return false;
    } finally {
      setBusyState(false);
    }
  }, [setBusyState]);

  // addItem 录入一条未售条目。
  const addItem = useCallback((input: PairedItemInput) => mutate(
    /* 调用录入接口。 */ () => addPairedItem(cardId, input),
    '录入失败，请重试',
  ), [cardId, mutate]);

  // updateItem 替换一条未售条目的照片。
  const updateItem = useCallback((itemId: number, input: PairedItemInput) => mutate(
    /* 调用照片修改接口。 */ () => updatePairedItem(cardId, itemId, input),
    '修改照片失败，请重试',
  ), [cardId, mutate]);

  // removeItem 删除一条未售条目。
  const removeItem = useCallback((itemId: number) => mutate(
    /* 调用删除接口。 */ () => deletePairedItem(cardId, itemId),
    '删除失败，请重试',
  ), [cardId, mutate]);

  // reload 递增令牌触发重新读取。
  const reload = useCallback(() => setReloadToken(/* previous 是更新前的令牌。 */ previous => previous + 1), []);

  return { items, loading, error, busy, reload, addItem, updateItem, removeItem };
};