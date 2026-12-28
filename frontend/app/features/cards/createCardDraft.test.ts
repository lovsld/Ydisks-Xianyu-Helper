import { describe, expect, test } from 'vitest';
import { buildCreatePayload, costApplies, emptyAddForm, validateAddForm, validateUnitCost } from './createCardDraft';

describe('新增卡密草稿', /* 验证校验分支与四种类型的载荷映射。 */ () => {
  test('名称为空、内容为空时返回对应原因', /* 校验失败分支。 */ () => {
    expect(validateAddForm(emptyAddForm())).toBe('请输入卡密名称');
    expect(validateAddForm({ ...emptyAddForm(), name: '卡' })).toBe('请输入卡密内容');
    expect(validateAddForm({ ...emptyAddForm(), name: '接口', type: 'api' })).toBe('请输入 API 地址');
  });

  test('图片卡密只选图片库图片也算通过', /* 图库图片与内容互斥。 */ () => {
    expect(validateAddForm({ ...emptyAddForm(), name: '图', type: 'image', library_image_id: 5 })).toBe('');
    expect(validateAddForm({ ...emptyAddForm(), name: '文', type: 'text', content: '好' })).toBe('');
  });

  test('四种类型映射为各自的内容字段', /* 载荷映射。 */ () => {
    expect(buildCreatePayload({ ...emptyAddForm(), name: ' 库存 ', type: 'data', content: ' A\nB ' })).toMatchObject({ name: '库存', type: 'data', data_content: 'A\nB' });
    expect(buildCreatePayload({ ...emptyAddForm(), name: '文', type: 'text', content: ' 谢谢 ' })).toMatchObject({ type: 'text', text_content: '谢谢' });
    expect(buildCreatePayload({ ...emptyAddForm(), name: '图', type: 'image', content: 'https://x/a.png', library_image_id: 7 })).toMatchObject({ image_url: '', library_image_id: 7 });
    expect(buildCreatePayload({ ...emptyAddForm(), name: '图', type: 'image', content: ' https://x/a.png ' })).toMatchObject({ image_url: 'https://x/a.png', library_image_id: 0 });
    expect(buildCreatePayload({ ...emptyAddForm(), name: '接口', type: 'api', content: 'https://x/api' }).api_config).toMatchObject({ url: 'https://x/api', headers_action: 'replace' });
  });

  test('卡密+照片组创建时不要求内容且映射成本字段', /* paired 分支。 */ () => {
    // 名称必填仍然生效；内容为空不再拦截 paired 类型。
    expect(validateAddForm({ ...emptyAddForm(), name: '配对组', type: 'paired' })).toBe('');
    expect(validateAddForm({ ...emptyAddForm(), type: 'paired' })).toBe('请输入卡密名称');
    // 成本单价对 paired 生效。
    expect(costApplies('paired')).toBe(true);
    expect(validateAddForm({ ...emptyAddForm(), name: '配对组', type: 'paired', unit_cost: 'abc' })).toContain('成本单价');
    // 载荷不携带任何内容字段，只提交元数据与成本。
    expect(buildCreatePayload({ ...emptyAddForm(), name: ' 配对组 ', type: 'paired', content: '不应提交', unit_cost: ' 2.5 ' }))
      .toMatchObject({ name: '配对组', type: 'paired', unit_cost: '2.5' });
    // payload 是不带内容字段的 paired 创建载荷。
    const payload = buildCreatePayload({ ...emptyAddForm(), name: '配对组', type: 'paired' });
    expect(payload).not.toHaveProperty('text_content');
    expect(payload).not.toHaveProperty('data_content');
    expect(payload).not.toHaveProperty('image_url');
    expect(payload).not.toHaveProperty('library_image_id');
  });

  test('成本单价只对 data、API 与卡密+照片卡密校验并提交', /* 成本字段的校验与映射。 */ () => {
    expect(costApplies('data')).toBe(true);
    expect(costApplies('api')).toBe(true);
    expect(costApplies('paired')).toBe(true);
    expect(costApplies('text')).toBe(false);
    expect(costApplies('image')).toBe(false);
    expect(costApplies(undefined)).toBe(false);
    expect(validateUnitCost('')).toBe('');
    expect(validateUnitCost(' 1.5 ')).toBe('');
    expect(validateUnitCost('10000000')).toBe('');
    expect(validateUnitCost('10000000.01')).toContain('成本单价');
    expect(validateUnitCost('-1')).toContain('成本单价');
    expect(validateUnitCost('1.234')).toContain('成本单价');
    expect(validateAddForm({ ...emptyAddForm(), name: '库存', type: 'data', content: 'A', unit_cost: 'abc' })).toContain('成本单价');
    expect(validateAddForm({ ...emptyAddForm(), name: '文', type: 'text', content: '好', unit_cost: 'abc' })).toBe('');
    expect(buildCreatePayload({ ...emptyAddForm(), name: '库存', type: 'data', content: 'A', unit_cost: ' 2.5 ' })).toMatchObject({ unit_cost: '2.5' });
    expect(buildCreatePayload({ ...emptyAddForm(), name: '库存', type: 'data', content: 'A' })).not.toHaveProperty('unit_cost');
    expect(buildCreatePayload({ ...emptyAddForm(), name: '文', type: 'text', content: '好', unit_cost: '3' })).not.toHaveProperty('unit_cost');
  });
});
