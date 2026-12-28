import { beforeEach, describe, expect, test, vi } from 'vitest';

// putMock、postMock 是契约客户端 PUT 与 POST 方法的替身，捕获保存规则的实际请求体。
const { putMock, postMock } = vi.hoisted(/* clientMockFactory 创建契约客户端方法替身。 */ () => ({
  putMock: vi.fn(),
  postMock: vi.fn(),
}));

vi.mock('../../../shared/api-contract/client', /* contractClientModuleMockFactory 提供发货规则保存测试所需的契约依赖。 */ () => ({
  // contractClient 只提供本测试覆盖的 PUT 与 POST 操作。
  contractClient: { GET: vi.fn(), PUT: putMock, POST: postMock, DELETE: vi.fn() },
  // contractMultipartBody 保持模块导入完整；本测试不发起 multipart 请求。
  contractMultipartBody: vi.fn(),
  // runContractRequest 执行 feature adapter 传入的请求回调并返回其结果。
  runContractRequest: /* runContractRequestMock 同步执行契约请求回调。 */ async (execute: (signal: AbortSignal) => Promise<{ /* data 是契约客户端解码出的成功响应。 */ data?: unknown }>) => (await execute(new AbortController().signal)).data,
}));

import { updateShippingRule } from './api';
import type { ShippingRule, ShippingVariant } from './models';

// pairedVariant 构造一条指向「卡密+照片」组 12 的发货规格。
const pairedVariant: ShippingVariant = { spec_name: '', spec_value: '', card_id: 12, delivery_count: 1, enabled: true };

// templateVariant 构造一条使用发货模板 9 的发货规格。
const templateVariant: ShippingVariant = { spec_name: '', spec_value: '', card_id: 0, delivery_count: 1, enabled: true, delivery_mode: 'template', delivery_template_id: 9 };

// savedRule 组装一次保存请求的最小规则草稿。
const savedRule = (overrides: Partial<ShippingRule> = {}): Partial<ShippingRule> => ({
  id: '4',
  cookie_id: 'acc1',
  item_id: 'item1',
  trigger_type: 'order_paid',
  enabled: true,
  variants: [pairedVariant],
  ...overrides,
});

// putBody 返回最近一次 PUT 保存的动作列表；未捕获到请求体时返回空数组。
const putBody = (): Array<Record<string, unknown>> => {
  // call 是 PUT 替身的最近一次调用参数。
  const call = putMock.mock.calls.at(-1);
  // body 是契约客户端 options 中的请求体。
  const body = (call?.[1] as { /* body 是 PUT 请求体。 */ body?: { /* actions 是提交的动作列表。 */ actions?: Array<Record<string, unknown>> } })?.body;
  return body?.actions ?? [];
};

describe('updateShippingRule 动作排序', /* 当前回调验证 paired 规则确认发货前置与传统顺序回退。 */ () => {
  beforeEach(/* 重置替身。 */ () => {
    putMock.mockReset();
    postMock.mockReset();
    putMock.mockResolvedValue({ success: true });
    postMock.mockResolvedValue({ success: true });
  });

  test('发货动作全部指向卡密+照片组时确认发货前置', /* 确认前置断言。 */ async () => {
    await updateShippingRule(savedRule(), [12]);
    // actions 按 sort_order 排列：确认发货第一，发卡第二。
    const actions = putBody();
    expect(actions).toHaveLength(2);
    expect(actions[0]).toMatchObject({ action_type: 'confirm_shipment', sort_order: 1 });
    expect(actions[1]).toMatchObject({ action_type: 'send_card', card_id: 12, sort_order: 2 });
  });

  test('未提供配对卡密列表时保持先发货后确认的传统顺序', /* 传统顺序回退断言。 */ async () => {
    await updateShippingRule(savedRule());
    // 缺省 pairedCardIds 时 allPaired 不成立，确认发货仍排最后。
    const actions = putBody();
    expect(actions).toHaveLength(2);
    expect(actions[0]).toMatchObject({ action_type: 'send_card', card_id: 12, sort_order: 1 });
    expect(actions[1]).toMatchObject({ action_type: 'confirm_shipment', sort_order: 2 });
  });

  test('混合模板发货时即使提供配对列表也保持传统顺序', /* 混合模板回退断言。 */ async () => {
    // rule 的规格同时包含 paired 卡密与发货模板两行。
    const rule = savedRule({ variants: [pairedVariant, { ...templateVariant, spec_name: '版本' }] });
    await updateShippingRule(rule, [12]);
    // 存在 send_template 动作时 allPaired 为 false，确认发货排最后。
    const actions = putBody();
    expect(actions).toHaveLength(3);
    expect(actions[0]).toMatchObject({ action_type: 'send_card', sort_order: 1 });
    expect(actions[1]).toMatchObject({ action_type: 'send_template', sort_order: 2 });
    expect(actions[2]).toMatchObject({ action_type: 'confirm_shipment', sort_order: 3 });
  });

  test('拍下改价规则不注入确认发货动作', /* 改价触发器不注入确认断言。 */ async () => {
    // rule 是 order_created 触发器下的改价规则。
    const rule = savedRule({
      trigger_type: 'order_created',
      variants: [],
      actions: [{ action_type: 'adjust_price', card_id: 0, delivery_count: 1, enabled: true, sort_order: 1, message_template: '', delay_seconds: 0, config_json: '{"target_price":"9.9"}' }],
    });
    await updateShippingRule(rule, [12]);
    // 非 order_paid 触发器直接沿用动作列表，只补 sort_order。
    const actions = putBody();
    expect(actions).toHaveLength(1);
    expect(actions[0]).toMatchObject({ action_type: 'adjust_price', sort_order: 1 });
  });

  test('新建规则走 POST 且确认发货同样前置', /* POST 新建前置断言。 */ async () => {
    // rule 没有 id，保存应走 POST 创建路径。
    const rule = savedRule({ id: undefined });
    await updateShippingRule(rule, [12]);
    expect(putMock).not.toHaveBeenCalled();
    expect(postMock).toHaveBeenCalledTimes(1);
    // body 取自 POST 调用的第二个参数 options。
    const body = (postMock.mock.calls[0][1] as { /* body 是 POST 请求体。 */ body?: { /* actions 是提交的动作列表。 */ actions?: Array<Record<string, unknown>> } }).body;
    expect(body?.actions?.[0]).toMatchObject({ action_type: 'confirm_shipment', sort_order: 1 });
    expect(body?.actions?.[1]).toMatchObject({ action_type: 'send_card', card_id: 12, sort_order: 2 });
  });
});