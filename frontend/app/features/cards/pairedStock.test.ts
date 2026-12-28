// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import { addPairedItem, deletePairedItem, getPairedItems, updatePairedItem } from './api';
import type { PairedItem } from './models';
import { usePairedStock, validatePairedItemDraft } from './pairedStock';

vi.mock('./api', /* pairedApiMockFactory 提供库存条目 Hook 的确定性 API 替身。 */ () => ({
  getPairedItems: vi.fn(),
  addPairedItem: vi.fn(),
  updatePairedItem: vi.fn(),
  deletePairedItem: vi.fn(),
}));

// listMock 是条目查询的可控替身。
const listMock = vi.mocked(getPairedItems);
// addMock 是录入请求的可控替身。
const addMock = vi.mocked(addPairedItem);
// updateMock 是照片修改请求的可控替身。
const updateMock = vi.mocked(updatePairedItem);
// removeMock 是删除请求的可控替身。
const removeMock = vi.mocked(deletePairedItem);

// itemOf 构造一条指定状态与照片的测试结果条目。
const itemOf = (id: number, code: string, status: PairedItem['status'], keyImageId = 11, receiptImageId = 0): PairedItem => ({
  id, card_id: 7, code, key_image_id: keyImageId, receipt_image_id: receiptImageId,
  status, sale_record_id: status === 'unsold' ? 0 : id, created_at: 1000, sold_at: status === 'sold' ? 2000 : 0,
});

describe('validatePairedItemDraft', /* 录入与照片修改草稿校验。 */ () => {
  test('密钥必填且卡面照片必选，小票照片可选', /* 各分支。 */ () => {
    expect(validatePairedItemDraft('  ', 11)).toBe('请输入密钥');
    expect(validatePairedItemDraft('KEY-1', 0)).toBe('请选择或上传卡面照片');
    expect(validatePairedItemDraft('KEY-1', -3)).toBe('请选择或上传卡面照片');
    // 小票照片为 0 表示未配置，不影响通过。
    expect(validatePairedItemDraft(' KEY-1 ', 11)).toBe('');
  });
});

describe('usePairedStock', /* 条目读取与写入流程。 */ () => {
  beforeEach(/* 重置替身。 */ () => {
    vi.clearAllMocks();
  });

  test('首次加载全部条目并派生未售与待核对列表', /* 读取与派生断言。 */ async () => {
    // 未售与待核对各一条，已售条目也在返回中由调用方过滤。
    listMock.mockResolvedValue([itemOf(1, 'KEY-A', 'unsold'), itemOf(2, 'KEY-B', 'reserved', 33, 44), itemOf(3, 'KEY-C', 'sold')]);
    // result 是 Hook 的当前渲染结果引用。
    const { result } = renderHook(/* hookFactory 创建库存条目 Hook。 */ () => usePairedStock(7));
    expect(result.current.loading).toBe(true);
    await waitFor(/* 等待首次加载结束。 */ () => expect(result.current.loading).toBe(false));
    expect(result.current.items).toHaveLength(3);
    expect(result.current.error).toBeNull();
    // 查询不带状态过滤，返回全部条目。
    expect(listMock.mock.calls[0][1]).toBeUndefined();
  });

  test('加载失败展示错误，重载成功后清除', /* 失败与重载分支。 */ async () => {
    listMock.mockRejectedValueOnce(new Error('服务暂不可用')).mockResolvedValueOnce([itemOf(1, 'KEY-A', 'unsold')]);
    // result 是 Hook 的当前渲染结果引用。
    const { result } = renderHook(/* hookFactory 创建库存条目 Hook。 */ () => usePairedStock(7));
    await waitFor(/* 等待失败提示出现。 */ () => expect(result.current.error).toBe('服务暂不可用'));
    expect(result.current.loading).toBe(false);
    act(/* 触发重载。 */ () => { result.current.reload(); });
    // 重载发起时先清空错误，条目写入要等第二次响应完成；两个断言都等待最终状态。
    await waitFor(/* 等待错误清除。 */ () => expect(result.current.error).toBeNull());
    await waitFor(/* 等待重载后的条目写入。 */ () => expect(result.current.items).toHaveLength(1));
    expect(listMock).toHaveBeenCalledTimes(2);
  });

  test('录入成功后刷新列表并通知忙碌状态', /* 写入成功流程。 */ async () => {
    listMock.mockResolvedValue([itemOf(1, 'KEY-A', 'unsold')]);
    addMock.mockResolvedValue({ success: true, id: 2 });
    // onBusy 记录写入在途通知。
    const onBusy = vi.fn();
    // result 是 Hook 的当前渲染结果引用。
    const { result } = renderHook(/* hookFactory 创建库存条目 Hook。 */ () => usePairedStock(7, onBusy));
    await waitFor(/* 等待首次加载结束。 */ () => expect(result.current.loading).toBe(false));

    await act(/* 提交录入并断言成功。 */ async () => {
      // ok 表示录入是否成功。
      const ok = await result.current.addItem({ code: 'KEY-B', key_image_id: 11, receipt_image_id: 22 });
      expect(ok).toBe(true);
    });
    // 录入接口收到卡密组主键与规范化输入。
    expect(addMock.mock.calls[0][0]).toBe(7);
    expect(addMock.mock.calls[0][1]).toEqual({ code: 'KEY-B', key_image_id: 11, receipt_image_id: 22 });
    // 写入成功后自动重载列表。
    await waitFor(/* 等待录入后的自动重载。 */ () => expect(listMock).toHaveBeenCalledTimes(2));
    // 忙碌状态先开始后结束。
    expect(onBusy).toHaveBeenNthCalledWith(1, true);
    expect(onBusy).toHaveBeenNthCalledWith(2, false);
    expect(result.current.busy).toBe(false);
  });

  test('录入失败展示服务端原因且不刷新列表', /* 写入失败流程。 */ async () => {
    listMock.mockResolvedValue([]);
    addMock.mockRejectedValue(new Error('该密钥已存在于本卡密组，请勿重复录入'));
    // result 是 Hook 的当前渲染结果引用。
    const { result } = renderHook(/* hookFactory 创建库存条目 Hook。 */ () => usePairedStock(7));
    await waitFor(/* 等待首次加载结束。 */ () => expect(result.current.loading).toBe(false));

    await act(/* 提交重复录入并断言失败。 */ async () => {
      // ok 表示失败的录入返回 false。
      const ok = await result.current.addItem({ code: 'KEY-A', key_image_id: 11 });
      expect(ok).toBe(false);
    });
    expect(result.current.error).toBe('该密钥已存在于本卡密组，请勿重复录入');
    // 失败后不触发重载，列表调用保持一次。
    expect(listMock).toHaveBeenCalledTimes(1);
    expect(result.current.busy).toBe(false);
  });

  test('照片修改与删除成功后都刷新列表', /* 修改与删除流程。 */ async () => {
    listMock.mockResolvedValue([itemOf(1, 'KEY-A', 'unsold', 11, 22)]);
    updateMock.mockResolvedValue({ success: true });
    removeMock.mockResolvedValue({ success: true });
    // result 是 Hook 的当前渲染结果引用。
    const { result } = renderHook(/* hookFactory 创建库存条目 Hook。 */ () => usePairedStock(7));
    await waitFor(/* 等待首次加载结束。 */ () => expect(result.current.loading).toBe(false));

    await act(/* 提交照片修改并断言成功。 */ async () => {
      // ok 表示照片修改是否成功。
      const ok = await result.current.updateItem(1, { key_image_id: 33, receipt_image_id: 0 });
      expect(ok).toBe(true);
    });
    expect(updateMock.mock.calls[0][0]).toBe(7);
    expect(updateMock.mock.calls[0][1]).toBe(1);
    expect(updateMock.mock.calls[0][2]).toEqual({ key_image_id: 33, receipt_image_id: 0 });

    await act(/* 提交删除并断言成功。 */ async () => {
      // ok 表示删除是否成功。
      const ok = await result.current.removeItem(1);
      expect(ok).toBe(true);
    });
    expect(removeMock.mock.calls[0]).toEqual([7, 1]);
    // 两次写入各触发一次重载。
    await waitFor(/* 等待删除后的自动重载。 */ () => expect(listMock).toHaveBeenCalledTimes(3));
  });

  test('删除被服务端守卫拒绝时展示冲突原因', /* 守卫拒绝分支。 */ async () => {
    listMock.mockResolvedValue([itemOf(1, 'KEY-A', 'sold')]);
    removeMock.mockRejectedValue(new Error('该密钥已发出或待核对，不能修改或删除'));
    // result 是 Hook 的当前渲染结果引用。
    const { result } = renderHook(/* hookFactory 创建库存条目 Hook。 */ () => usePairedStock(7));
    await waitFor(/* 等待首次加载结束。 */ () => expect(result.current.loading).toBe(false));

    await act(/* 提交被守卫拒绝的删除并断言失败。 */ async () => {
      // ok 表示被守卫拒绝的删除返回 false。
      const ok = await result.current.removeItem(1);
      expect(ok).toBe(false);
    });
    expect(result.current.error).toContain('不能修改或删除');
  });
});