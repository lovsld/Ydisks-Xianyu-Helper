package server

import (
	"context"

	cardsapp "xianyu-go/internal/application/cards"
)

// 本文件承载卡券库存相关的应用能力端口定义。
// 从 application_ports.go 按业务职责拆出，满足生产文件 800 行上限。

// CardsPort 定义卡券库存 CRUD 与归属校验能力。
type CardsPort interface {
	// GetAPIEditor 读取所属用户主动打开的完整编辑模板。
	GetAPIEditor(context.Context, int64, int64) (cardsapp.APIEditor, error)
	// PrepareAPITest 合并所属卡密的已保存配置与临时测试草稿。
	PrepareAPITest(context.Context, int64, int64, string) (string, error)
	List(context.Context, int64) ([]cardsapp.Card, error)
	Get(context.Context, int64, int64) (cardsapp.Card, error)
	ExistsOwned(context.Context, int64, int64) (bool, error)
	Create(context.Context, int64, cardsapp.Draft) (int64, error)
	Update(context.Context, int64, int64, cardsapp.Draft) error
	Delete(context.Context, int64, int64) error
	// DeleteRestricted 供访问令牌删除卡券组，拒绝 API 卡。
	DeleteRestricted(context.Context, int64, int64) error
	AppendData(context.Context, int64, int64, string) (int, error)
	// RemoveData 批量删除未售卡密，返回实际删除数与已不在库存的条数。
	RemoveData(context.Context, int64, int64, []string) (int, int, error)
	// ListPairedItems 按状态过滤读取“卡密+照片”卡密组的库存条目；调用方已完成归属与类型校验。
	ListPairedItems(context.Context, int64, int64, string) ([]cardsapp.PairedItem, error)
	// AddPairedItem 录入一条未售的“卡密+照片”库存条目，返回新条目主键。
	AddPairedItem(context.Context, int64, int64, cardsapp.PairedItem) (int64, error)
	// UpdatePairedItem 替换一条未售库存条目的卡面照片与小票照片。
	UpdatePairedItem(context.Context, int64, int64, int64, cardsapp.PairedItem) error
	// DeletePairedItem 删除一条未售库存条目，不影响售出记录。
	DeletePairedItem(context.Context, int64, int64, int64) error
	// CardSalesPort 提供售出台账的读取、导出、手动补录与成本修正能力。
	CardSalesPort
}
