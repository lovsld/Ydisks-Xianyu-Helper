import { Pencil, Plus, Trash2 } from 'lucide-react';
import React, { useState } from 'react';
import { ImageSourceField } from '../../../../shared/ui/ImageSourceField';
import { emptyImageSource, libraryImageContentUrl, type ImageSourceValue, type LibraryImageChooserComponent } from '../../../../shared/ui/imageSource';
import type { PairedItem } from '../models';
import { usePairedStock, validatePairedItemDraft } from '../pairedStock';

// PairedStockPanelProps 描述“卡密+照片”库存面板需要的卡密组、图片选择器和忙碌回调。
export interface PairedStockPanelProps {
  // cardId 是被管理的卡密组主键；面板按卡密组 key 挂载，切换即重置草稿。
  cardId: number;
  // chooser 是应用壳注入的图片库选择器；缺省时照片只能由用户先到资源库上传。
  chooser?: LibraryImageChooserComponent;
  // onBusy 在录入、修改或删除请求开始与结束时调用，供弹窗锁定其他操作。
  onBusy: (busy: boolean) => void;
}

// PairedPhotoDraft 是一条照片草稿：卡面照片必填、小票照片可选，两者都只接受资源库图片。
interface PairedPhotoDraft {
  // keyImage 是卡面照片来源。
  keyImage: ImageSourceValue;
  // receiptImage 是小票照片来源。
  receiptImage: ImageSourceValue;
}

// emptyPhotoDraft 创建未选择任何照片的初始草稿。
const emptyPhotoDraft = (): PairedPhotoDraft => ({ keyImage: emptyImageSource, receiptImage: emptyImageSource });

// PairedItemRowProps 描述单行未售条目的展示与操作回调。
interface PairedItemRowProps {
  // item 是当前未售或待核对条目。
  item: PairedItem;
  // busy 表示有写入在途，期间禁用本行操作。
  busy: boolean;
  // onReplace 请求把本行进入照片编辑态。
  onReplace: (item: PairedItem) => void;
  // onDelete 提交删除本条未售密钥。
  onDelete: (item: PairedItem) => void;
}

// PairedItemRow 渲染一行库存条目：密钥文本、两张照片缩略图和操作按钮；待核对条目只读。
const PairedItemRow: React.FC<PairedItemRowProps> = ({ item, busy, onReplace, onDelete }) => (
  <tr className="border-b border-gray-50">
    <td className="px-3 py-2 font-mono text-xs break-all">{item.code}</td>
    <td className="px-3 py-2">
      <img src={libraryImageContentUrl(item.key_image_id)} alt={`条目 ${item.id} 的卡面照片`} className="h-12 w-12 rounded-lg bg-slate-100 object-cover" />
    </td>
    <td className="px-3 py-2">
      {item.receipt_image_id > 0
        ? <img src={libraryImageContentUrl(item.receipt_image_id)} alt={`条目 ${item.id} 的小票照片`} className="h-12 w-12 rounded-lg bg-slate-100 object-cover" />
        : <span className="text-xs text-gray-400">未配置</span>}
    </td>
    <td className="px-3 py-2">
      {item.status === 'reserved' ? (
        <span className="rounded-md bg-amber-50 px-2 py-0.5 text-[11px] font-bold text-amber-600">待核对</span>
      ) : (
        <div className="flex items-center gap-1">
          <button type="button" disabled={busy} onClick={/* 进入照片编辑态。 */ () => onReplace(item)} aria-label={`修改条目 ${item.id} 的照片`}
            className="rounded-lg p-2 text-gray-500 hover:bg-gray-100 disabled:opacity-50" title="更换照片">
            <Pencil className="h-4 w-4" />
          </button>
          <button type="button" disabled={busy} onClick={/* 删除本条未售密钥。 */ () => onDelete(item)} aria-label={`删除条目 ${item.id}`}
            className="rounded-lg p-2 text-gray-500 hover:bg-red-50 hover:text-red-500 disabled:opacity-50" title="删除">
            <Trash2 className="h-4 w-4" />
          </button>
        </div>
      )}
    </td>
  </tr>
);

// PairedPhotoFormProps 描述照片录入/编辑表单的字段边界。
interface PairedPhotoFormProps {
  // code 是密钥文本草稿值。
  code: string;
  // onCodeChange 更新密钥文本草稿；codeReadOnly 时不再触发。
  onCodeChange: (next: string) => void;
  // draft 是两张照片的来源草稿。
  draft: PairedPhotoDraft;
  // onDraftChange 更新照片来源草稿。
  onDraftChange: (next: PairedPhotoDraft) => void;
  // chooser 是应用壳注入的图片库选择器。
  chooser?: LibraryImageChooserComponent;
  // submitLabel 是提交按钮文案。
  submitLabel: string;
  // busy 表示写入在途，禁用提交。
  busy: boolean;
  // codeReadOnly 表示密钥文本只读（照片编辑态不允许改密钥）。
  codeReadOnly?: boolean;
  // onSubmit 提交表单。
  onSubmit: () => void;
  // onCancel 存在时显示取消按钮并回调。
  onCancel?: () => void;
}

// PairedPhotoForm 渲染密钥输入加两张资源库照片选择的公共表单；录入与照片编辑共用。
const PairedPhotoForm: React.FC<PairedPhotoFormProps> = ({ code, onCodeChange, draft, onDraftChange, chooser, submitLabel, busy, codeReadOnly = false, onSubmit, onCancel }) => (
  <div className="space-y-3 rounded-xl border border-gray-100 bg-gray-50 p-3">
    <div>
      <label className="block text-sm font-bold text-gray-700 mb-2">密钥</label>
      <input value={code} onChange={/* 修改密钥草稿。 */ event => onCodeChange(event.target.value)} disabled={busy || codeReadOnly}
        className="w-full ios-input px-4 py-3 rounded-xl font-mono text-sm" placeholder="兑换码、卡号或卡号:密码" />
    </div>
    <div className="grid gap-3 md:grid-cols-2">
      <div>
        <label className="block text-sm font-bold text-gray-700 mb-2">卡面照片（必填）</label>
        <ImageSourceField value={draft.keyImage} allowUrl={false} chooser={chooser}
          onChange={/* 更新卡面照片来源。 */ source => onDraftChange({ ...draft, keyImage: source })} />
      </div>
      <div>
        <label className="block text-sm font-bold text-gray-700 mb-2">小票照片（可选）</label>
        <ImageSourceField value={draft.receiptImage} allowUrl={false} chooser={chooser}
          onChange={/* 更新小票照片来源。 */ source => onDraftChange({ ...draft, receiptImage: source })} />
      </div>
    </div>
    <div className="flex items-center gap-2">
      <button type="button" disabled={busy} onClick={onSubmit}
        className="ios-btn-primary flex items-center gap-2 rounded-xl px-4 py-2.5 text-sm font-bold disabled:opacity-50">
        <Plus className="h-4 w-4" />{submitLabel}
      </button>
      {onCancel && (
        <button type="button" disabled={busy} onClick={onCancel}
          className="rounded-xl bg-gray-100 px-4 py-2.5 text-sm font-bold text-gray-700 hover:bg-gray-200 disabled:opacity-50">取消</button>
      )}
    </div>
  </div>
);

// PairedStockPanel 管理一个“卡密+照片”卡密组的库存条目：录入、更换照片和删除未售密钥。
// 已售条目通过弹窗的“已售”页签在账台中查看；这里只展示未售与待核对。
export const PairedStockPanel: React.FC<PairedStockPanelProps> = ({ cardId, chooser, onBusy }) => {
  // stock 是条目读取状态和写入操作。
  const stock = usePairedStock(cardId, onBusy);
  // code 是新条目表单中的密钥文本草稿。
  const [code, setCode] = useState('');
  // draft 是新条目的照片来源草稿。
  const [draft, setDraft] = useState<PairedPhotoDraft>(emptyPhotoDraft);
  // editing 保存正在更换照片的条目；null 表示不在编辑态。
  const [editing, setEditing] = useState<PairedItem | null>(null);
  // editDraft 是编辑态的照片来源草稿。
  const [editDraft, setEditDraft] = useState<PairedPhotoDraft>(emptyPhotoDraft);
  // formError 是草稿校验失败提示；写入成功后清空，与读取/写入错误分开展示。
  const [formError, setFormError] = useState('');

  // unsoldItems 是未售条目列表。
  const unsoldItems = stock.items.filter(/* item 是当前待判断的条目。 */ item => item.status === 'unsold');
  // reservedItems 是待核对条目列表。
  const reservedItems = stock.items.filter(/* item 是当前待判断的条目。 */ item => item.status === 'reserved');
  // alertText 是当前要展示的错误：草稿校验优先于服务端错误。
  const alertText = formError || stock.error;

  // submitAdd 校验并提交新条目；成功后清空草稿。
  const submitAdd = async (): Promise<void> => {
    // message 是校验失败原因，空串表示通过。
    const message = validatePairedItemDraft(code, draft.keyImage.libraryImageId);
    if (message) {
      setFormError(message);
      return;
    }
    // ok 表示写入是否成功。
    const ok = await stock.addItem({ code: code.trim(), key_image_id: draft.keyImage.libraryImageId, receipt_image_id: draft.receiptImage.libraryImageId });
    if (ok) {
      setFormError('');
      setCode('');
      setDraft(emptyPhotoDraft());
    }
  };

  // startEdit 让条目进入照片编辑态并预填当前照片。
  const startEdit = (item: PairedItem): void => {
    setFormError('');
    setEditing(item);
    setEditDraft({
      keyImage: { url: '', libraryImageId: item.key_image_id },
      receiptImage: item.receipt_image_id > 0 ? { url: '', libraryImageId: item.receipt_image_id } : emptyImageSource,
    });
  };

  // submitEdit 校验并提交照片修改；成功后退出编辑态。
  const submitEdit = async (): Promise<void> => {
    if (!editing) return;
    // message 是校验失败原因，空串表示通过。
    const message = validatePairedItemDraft(editing.code, editDraft.keyImage.libraryImageId);
    if (message) {
      setFormError(message);
      return;
    }
    // ok 表示写入是否成功。
    const ok = await stock.updateItem(editing.id, { key_image_id: editDraft.keyImage.libraryImageId, receipt_image_id: editDraft.receiptImage.libraryImageId });
    if (ok) {
      setFormError('');
      setEditing(null);
    }
  };

  // confirmDelete 确认后删除一条未售密钥；已发出条目由服务端守卫拒绝。
  const confirmDelete = async (item: PairedItem): Promise<void> => {
    // 删除不可恢复未售条目，先向用户确认。
    if (!window.confirm(`确认删除密钥 ${item.code} 及其照片？删除后不可恢复，已售记录不受影响。`)) return;
    await stock.removeItem(item.id);
    // 被删除的条目若正处于编辑态，退出编辑。
    if (editing?.id === item.id) setEditing(null);
  };

  return (
    <div className="space-y-4">
      {alertText && <div role="alert" className="rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{alertText}</div>}

      {!editing && (
        <PairedPhotoForm code={code} onCodeChange={/* 修改密钥草稿并清除旧校验提示。 */ next => { setFormError(''); setCode(next); }}
          draft={draft} onDraftChange={/* 更新照片草稿并清除旧校验提示。 */ next => { setFormError(''); setDraft(next); }} chooser={chooser}
          submitLabel="添加条目" busy={stock.busy} onSubmit={/* 提交新条目。 */ () => void submitAdd()} />
      )}
      {editing && (
        <PairedPhotoForm code={editing.code} onCodeChange={/* 编辑态密钥只读，不触发。 */ () => undefined}
          draft={editDraft} onDraftChange={/* 更新照片草稿并清除旧校验提示。 */ next => { setFormError(''); setEditDraft(next); }} chooser={chooser}
          submitLabel="保存照片" busy={stock.busy} codeReadOnly onSubmit={/* 提交照片修改。 */ () => void submitEdit()}
          onCancel={/* 退出编辑态并清除提示。 */ () => { setFormError(''); setEditing(null); }} />
      )}

      {stock.loading && <p role="status" className="text-sm text-gray-500">加载中…</p>}

      {!stock.loading && unsoldItems.length === 0 && reservedItems.length === 0 && (
        <p className="py-6 text-center text-sm text-gray-400">暂无库存条目。补货时录入密钥并上传卡面照片即可自动发货。</p>
      )}

      {(unsoldItems.length > 0 || reservedItems.length > 0) && (
        <div className="overflow-x-auto rounded-xl border border-gray-100">
          <table className="w-full min-w-[36rem] text-left">
            <thead>
              <tr className="text-xs text-gray-400 border-b border-gray-100">
                <th className="px-3 py-2">密钥</th><th className="px-3 py-2">卡面照片</th>
                <th className="px-3 py-2">小票照片</th><th className="px-3 py-2">状态 / 操作</th>
              </tr>
            </thead>
            <tbody>
              {unsoldItems.map(/* item 是当前未售条目。 */ item => (
                <PairedItemRow key={item.id} item={item} busy={stock.busy} onReplace={startEdit} onDelete={/* 删除未售条目。 */ entry => void confirmDelete(entry)} />
              ))}
              {reservedItems.map(/* item 是当前待核对条目。 */ item => (
                <PairedItemRow key={item.id} item={item} busy={stock.busy} onReplace={startEdit} onDelete={/* 待核对条目不可删除。 */ () => undefined} />
              ))}
            </tbody>
          </table>
        </div>
      )}

      {reservedItems.length > 0 && (
        <p className="text-xs text-gray-500">待核对条目表示发货结果不确定，请在“自动化规则 → 需要人工处理”中核对，不要重复补发。</p>
      )}
    </div>
  );
};