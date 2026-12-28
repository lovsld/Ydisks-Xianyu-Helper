package adapter

import (
	"context"
	"errors"

	cardsapp "xianyu-go/internal/application/cards"
	"xianyu-go/internal/db"
)

// ListPairedItems 把卡密+照片组库存条目读取能力适配到应用 Port，并转换为应用模型。
func (r *CardsRepository) ListPairedItems(ctx context.Context, userID, cardID int64, status string) ([]cardsapp.PairedItem, error) {
	// err 表示卡券适配器依赖缺失时的装配错误。
	if err := r.validate(); err != nil {
		return nil, err
	}
	// records、err 保存数据库库存条目及读取错误。
	records, err := r.store.Cards.ListPairedItems(ctx, userID, cardID, status)
	if err != nil {
		return nil, err
	}
	// result 保存转换后的应用条目列表，空输入返回非 nil 空切片以便 JSON 编码为 []。
	result := make([]cardsapp.PairedItem, 0, len(records))
	for /* record 是当前待转换的数据库库存条目 */ _, record := range records {
		result = append(result, cardsapp.PairedItem{
			ID: record.ID, CardID: record.CardID, Code: record.Code,
			KeyImageID: record.KeyImageID, ReceiptImageID: record.ReceiptImageID,
			Status: record.Status, SaleRecordID: record.SaleRecordID,
			CreatedAt: record.CreatedAt, SoldAt: record.SoldAt,
		})
	}
	return result, nil
}

// AddPairedItem 校验图片归属后把一条未售密钥写入数据库，并把数据库稳定错误映射为应用层错误。
func (r *CardsRepository) AddPairedItem(ctx context.Context, userID, cardID int64, item cardsapp.PairedItem) (int64, error) {
	// err 表示卡券适配器依赖缺失时的装配错误。
	if err := r.validate(); err != nil {
		return 0, err
	}
	// guardErr 保存图片库图片归属校验的失败原因，非空时拒绝写入。
	if guardErr := r.ensurePairedImages(ctx, userID, item); guardErr != nil {
		return 0, guardErr
	}
	// id、addErr 保存新条目主键及数据库错误。
	id, addErr := r.store.Cards.AddPairedItem(ctx, userID, cardID, item.Code, item.KeyImageID, item.ReceiptImageID)
	return id, pairedCorrectionError(addErr)
}

// UpdatePairedItem 校验图片归属后替换一条未售密钥的照片；密钥文本不允许在此修改。
func (r *CardsRepository) UpdatePairedItem(ctx context.Context, userID, cardID, itemID int64, item cardsapp.PairedItem) error {
	// err 表示卡券适配器依赖缺失时的装配错误。
	if err := r.validate(); err != nil {
		return err
	}
	// guardErr 保存图片库图片归属校验的失败原因，非空时拒绝写入。
	if guardErr := r.ensurePairedImages(ctx, userID, item); guardErr != nil {
		return guardErr
	}
	// err 保存数据库更新错误并映射为应用层稳定错误。
	return pairedCorrectionError(r.store.Cards.UpdatePairedItem(ctx, userID, cardID, itemID, item.KeyImageID, item.ReceiptImageID))
}

// DeletePairedItem 删除一条未售密钥库存条目；数据库层守卫保证已发出条目不会被删除。
func (r *CardsRepository) DeletePairedItem(ctx context.Context, userID, cardID, itemID int64) error {
	// err 表示卡券适配器依赖缺失时的装配错误。
	if err := r.validate(); err != nil {
		return err
	}
	// err 保存数据库删除错误并映射为应用层稳定错误。
	return pairedCorrectionError(r.store.Cards.DeletePairedItem(ctx, userID, cardID, itemID))
}

// ensurePairedImages 确认条目引用的卡面照片与小票照片都存在且属于当前用户；小票照片为 0 表示未配置。
func (r *CardsRepository) ensurePairedImages(ctx context.Context, userID int64, item cardsapp.PairedItem) error {
	// keyOwned、keyErr 分别保存卡面照片的归属检查结果和查询错误。
	keyOwned, keyErr := libraryImageOwnedByUser(ctx, r.store, userID, item.KeyImageID)
	if keyErr != nil {
		return keyErr
	}
	if !keyOwned {
		return cardsapp.ErrPairedLibraryImageMissing
	}
	// receiptOwned、receiptErr 分别保存小票照片的归属检查结果和查询错误。
	receiptOwned, receiptErr := libraryImageOwnedByUser(ctx, r.store, userID, item.ReceiptImageID)
	if receiptErr != nil {
		return receiptErr
	}
	if !receiptOwned {
		return cardsapp.ErrPairedLibraryImageMissing
	}
	return nil
}

// pairedCorrectionError 把卡密+照片库存的数据库错误映射为应用层稳定错误；未知错误原样返回。
func pairedCorrectionError(err error) error {
	switch {
	case errors.Is(err, db.ErrPairedCodeDuplicate):
		return cardsapp.ErrPairedCodeDuplicate
	case errors.Is(err, db.ErrPairedNotType):
		return cardsapp.ErrPairedNotType
	case errors.Is(err, db.ErrPairedItemLocked):
		return cardsapp.ErrPairedItemLocked
	case errors.Is(err, db.ErrNotFound):
		return cardsapp.ErrNotFound
	default:
		return err
	}
}
