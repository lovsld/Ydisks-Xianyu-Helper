package cards

import (
	"context"
	"errors"
	"strings"
)

// 卡密+照片组（paired 类型）库存条目的应用层稳定错误；HTTP 边界按类型映射状态码，不泄漏数据库细节。
var (
	// ErrPairedNotType 表示操作目标不是卡密+照片类型卡密组。
	ErrPairedNotType = errors.New("只有卡密+照片类型支持该操作")
	// ErrPairedCodeDuplicate 表示同组内已存在相同密钥，拒绝重复录入以避免同码二次发货。
	ErrPairedCodeDuplicate = errors.New("该密钥已存在于本卡密组，请勿重复录入")
	// ErrPairedItemLocked 表示条目已发出或待核对，不允许再编辑图片或删除。
	ErrPairedItemLocked = errors.New("该密钥已发出或待核对，不能修改或删除")
	// ErrPairedImageRequired 表示卡面照片缺失；卡面照片是 paired 条目的必填凭证图。
	ErrPairedImageRequired = errors.New("卡面照片必须选择或上传一张图片")
	// ErrPairedLibraryImageMissing 表示引用的资源库图片不存在或不属于当前用户。
	ErrPairedLibraryImageMissing = errors.New("图片库图片不存在")
)

// PairedItem 是“卡密+照片”卡密组一条库存条目的应用模型，与数据库行和 HTTP DTO 解耦。
type PairedItem struct {
	// ID 是库存条目持久化标识。
	ID int64
	// CardID 是所属卡密组标识。
	CardID int64
	// Code 是实际发给买家的密钥文本。
	Code string
	// KeyImageID 是卡面照片的资源库图片主键，业务规则要求必填（大于 0）。
	KeyImageID int64
	// ReceiptImageID 是小票照片的资源库图片主键，0 表示未配置。
	ReceiptImageID int64
	// Status 取 unsold、reserved 或 sold 之一。
	Status string
	// SaleRecordID 是扣减发货时关联的售出台账主键；未售时为 0。
	SaleRecordID int64
	// CreatedAt 是录入时间（Unix 秒）；SoldAt 是确认发出时间（Unix 秒），未确认售出时为 0。
	CreatedAt int64
	SoldAt    int64
}

// ListPairedItems 校验卡密组归属和类型后读取库存条目；status 为空返回全部，否则必须是三种状态之一。
func (s *Service) ListPairedItems(ctx context.Context, userID, cardID int64, status string) ([]PairedItem, error) {
	// err 表示用户身份或应用仓储未满足执行条件的错误。
	if err := s.validateUser(userID); err != nil {
		return nil, err
	}
	// normalized 是去掉首尾空白后的状态过滤值。
	normalized := strings.TrimSpace(status)
	if normalized != "" && normalized != "unsold" && normalized != "reserved" && normalized != "sold" {
		return nil, &ValidationError{Message: "库存状态过滤值无效"}
	}
	// card、cardErr 保存已通过归属校验的卡密组及读取错误。
	card, cardErr := s.ownedCard(ctx, userID, cardID)
	if cardErr != nil {
		return nil, cardErr
	}
	if card.Type != "paired" {
		return nil, ErrPairedNotType
	}
	// items、itemsErr 保存仓储读取结果及错误。
	items, itemsErr := s.repository.ListPairedItems(ctx, userID, cardID, normalized)
	if itemsErr != nil {
		return nil, itemsErr
	}
	// 仓储返回 nil 切片时转换为空切片，保证 HTTP 响应编码为 [] 而不是 null。
	if items == nil {
		items = []PairedItem{}
	}
	return items, nil
}

// AddPairedItem 校验归属、类型和输入后录入一条未售密钥，返回新条目主键。
// 卡面照片必填；同组内重复密钥、无效图片引用分别映射为稳定业务错误。
func (s *Service) AddPairedItem(ctx context.Context, userID, cardID int64, item PairedItem) (int64, error) {
	// err 表示用户身份或应用仓储未满足执行条件的错误。
	if err := s.validateUser(userID); err != nil {
		return 0, err
	}
	// validated、validateErr 是完成业务校验的条目及校验错误。
	validated, validateErr := validatePairedItemInput(item)
	if validateErr != nil {
		return 0, validateErr
	}
	// card、cardErr 保存已通过归属校验的卡密组及读取错误。
	card, cardErr := s.ownedCard(ctx, userID, cardID)
	if cardErr != nil {
		return 0, cardErr
	}
	if card.Type != "paired" {
		return 0, ErrPairedNotType
	}
	// id、addErr 保存仓储录入结果及错误。
	id, addErr := s.repository.AddPairedItem(ctx, userID, cardID, validated)
	if addErr != nil {
		return 0, addErr
	}
	return id, nil
}

// UpdatePairedItem 校验归属、类型和输入后替换一条未售密钥的照片；条目已发出时映射为 ErrPairedItemLocked。
func (s *Service) UpdatePairedItem(ctx context.Context, userID, cardID, itemID int64, item PairedItem) error {
	// err 表示用户身份或应用仓储未满足执行条件的错误。
	if err := s.validateUser(userID); err != nil {
		return err
	}
	if itemID <= 0 {
		return ErrInvalidCardID
	}
	// validated、validateErr 是完成照片校验的条目及校验错误；密钥文本不允许通过照片编辑接口修改。
	validated, validateErr := validatePairedImages(item)
	if validateErr != nil {
		return validateErr
	}
	// card、cardErr 保存已通过归属校验的卡密组及读取错误。
	card, cardErr := s.ownedCard(ctx, userID, cardID)
	if cardErr != nil {
		return cardErr
	}
	if card.Type != "paired" {
		return ErrPairedNotType
	}
	// err 保存仓储更新错误，条目状态守卫由数据库层保证。
	return s.repository.UpdatePairedItem(ctx, userID, cardID, itemID, validated)
}

// DeletePairedItem 校验归属和类型后删除一条未售密钥；条目已发出时映射为 ErrPairedItemLocked。
func (s *Service) DeletePairedItem(ctx context.Context, userID, cardID, itemID int64) error {
	// err 表示用户身份或应用仓储未满足执行条件的错误。
	if err := s.validateUser(userID); err != nil {
		return err
	}
	if itemID <= 0 {
		return ErrInvalidCardID
	}
	// card、cardErr 保存已通过归属校验的卡密组及读取错误。
	card, cardErr := s.ownedCard(ctx, userID, cardID)
	if cardErr != nil {
		return cardErr
	}
	if card.Type != "paired" {
		return ErrPairedNotType
	}
	return s.repository.DeletePairedItem(ctx, userID, cardID, itemID)
}

// validatePairedItemInput 校验录入条目的业务约束：密钥非空、卡面照片必填、小票照片可选。
// 图片归属校验由适配器仓储完成；返回去除首尾空白后的条目副本。
func validatePairedItemInput(item PairedItem) (PairedItem, error) {
	// normalized 是去除首尾空白后的密钥文本。
	normalized := strings.TrimSpace(item.Code)
	if normalized == "" {
		return PairedItem{}, &ValidationError{Message: "密钥内容不能为空"}
	}
	// validated 是完成照片校验后的条目副本。
	validated, err := validatePairedImages(item)
	if err != nil {
		return PairedItem{}, err
	}
	// out 是校验通过的应用条目副本，ID 与状态字段由仓储维护。
	out := validated
	out.Code = normalized
	return out, nil
}

// validatePairedImages 校验照片修改输入的业务约束：卡面照片必填、小票照片可选且标识非负。
// 返回去除密钥文本的条目副本，密钥文本只能随录入提交。
func validatePairedImages(item PairedItem) (PairedItem, error) {
	if item.KeyImageID <= 0 {
		return PairedItem{}, ErrPairedImageRequired
	}
	if item.ReceiptImageID < 0 {
		return PairedItem{}, &ValidationError{Message: "小票照片标识无效"}
	}
	// out 是校验通过的应用条目副本，Code 固定为空表示不修改密钥文本。
	out := PairedItem{CardID: item.CardID, KeyImageID: item.KeyImageID, ReceiptImageID: item.ReceiptImageID}
	return out, nil
}
