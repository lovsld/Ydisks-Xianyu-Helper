package cards

import (
	"context"
	"errors"
	"testing"
)

// pairedCardFixture 返回一个归属用户 7 的 paired 卡密组替身，供库存条目用例复用。
func pairedCardFixture() (cardRepositoryStub, Card) {
	// stub 是记录调用参数并返回预设结果的持久化替身。
	stub := cardRepositoryStub{}
	// card 是归属校验通过的 paired 卡密组。
	card := Card{ID: 3, UserID: 7, Type: "paired", Enabled: true}
	stub.card = card
	stub.cards = []Card{card}
	return stub, card
}

// TestServicePairedItemValidation 覆盖录入与照片修改的输入校验、类型守卫和归属隔离。
func TestServicePairedItemValidation(t *testing.T) {
	// ctx 是不访问真实平台的测试上下文。
	ctx := context.Background()

	// 录入成功：密钥文本去除首尾空白后交给仓储。
	// stub、_ 是带 paired 卡密组的替身仓储。
	stub, _ := pairedCardFixture()
	// service 是绑定替身仓储的卡券应用服务。
	service := NewService(&stub)
	// stub.addedPairedID 是录入成功时返回的预设主键。
	stub.addedPairedID = 88
	// id、addErr 保存录入结果。
	id, addErr := service.AddPairedItem(ctx, 7, 3, PairedItem{Code: "  KEY-1  ", KeyImageID: 11, ReceiptImageID: 22})
	if addErr != nil || id != 88 {
		t.Fatalf("录入失败: id=%d err=%v", id, addErr)
	}
	// 校验仓储收到的是规范化后的密钥与两张照片主键。
	if stub.addedPairedItem.Code != "KEY-1" || stub.addedPairedItem.KeyImageID != 11 || stub.addedPairedItem.ReceiptImageID != 22 {
		t.Fatalf("录入参数异常: %+v", stub.addedPairedItem)
	}

	// 空密钥、缺失卡面照片、负数小票标识都必须在触达仓储前被拒绝。
	// validationTarget 是用于类型断言的校验错误目标指针。
	var validationTarget *ValidationError
	// emptyErr 保存空密钥校验错误。
	_, emptyErr := service.AddPairedItem(ctx, 7, 3, PairedItem{Code: " ", KeyImageID: 11})
	if !errors.As(emptyErr, &validationTarget) {
		t.Fatalf("空密钥应返回校验错误: %v", emptyErr)
	}
	// imageErr 保存缺失卡面照片的校验错误。
	if _, imageErr := service.AddPairedItem(ctx, 7, 3, PairedItem{Code: "KEY-2", KeyImageID: 0}); !errors.Is(imageErr, ErrPairedImageRequired) {
		t.Fatalf("缺失卡面照片应返回 ErrPairedImageRequired: %v", imageErr)
	}
	// negativeErr 保存负数小票标识的校验错误。
	if _, negativeErr := service.AddPairedItem(ctx, 7, 3, PairedItem{Code: "KEY-3", KeyImageID: 11, ReceiptImageID: -1}); negativeErr == nil {
		t.Fatal("负数小票标识应被拒绝")
	}
	// 以上失败调用都不得触达仓储录入；仓储收到的仍应是第一条成功录入的规范化参数。
	if stub.addedPairedItem.Code != "KEY-1" {
		t.Fatalf("无效输入不应触发录入调用: %+v", stub.addedPairedItem)
	}

	// 非 paired 类型卡密组的录入必须返回类型守卫错误。
	// typeStub 是返回 data 卡密组的替身。
	typeStub := cardRepositoryStub{card: Card{ID: 4, UserID: 7, Type: "data"}}
	// typeService 是绑定 data 卡密组替身的服务。
	typeService := NewService(&typeStub)
	// typeErr 保存类型守卫错误。
	if _, typeErr := typeService.AddPairedItem(ctx, 7, 4, PairedItem{Code: "KEY-4", KeyImageID: 11}); !errors.Is(typeErr, ErrPairedNotType) {
		t.Fatalf("data 卡密组录入应返回 ErrPairedNotType: %v", typeErr)
	}

	// 他人卡密组必须按归属隔离拒绝。
	// foreignStub 是卡密组归属用户 8 的替身。
	foreignStub := cardRepositoryStub{card: Card{ID: 5, UserID: 8, Type: "paired"}}
	// foreignService 是绑定他人卡密组替身的服务。
	foreignService := NewService(&foreignStub)
	// foreignErr 保存归属校验错误。
	if _, foreignErr := foreignService.AddPairedItem(ctx, 7, 5, PairedItem{Code: "KEY-5", KeyImageID: 11}); !errors.Is(foreignErr, ErrForbidden) {
		t.Fatalf("跨用户录入应返回 ErrForbidden: %v", foreignErr)
	}

	// 照片修改不要求密钥文本，但卡面照片必填。
	// updateStub 是记录修改参数的替身。
	updateStub := cardRepositoryStub{card: Card{ID: 3, UserID: 7, Type: "paired"}}
	// updateService 是绑定替身的服务。
	updateService := NewService(&updateStub)
	// updateErr 保存照片修改错误。
	if err := updateService.UpdatePairedItem(ctx, 7, 3, 88, PairedItem{KeyImageID: 0}); !errors.Is(err, ErrPairedImageRequired) {
		t.Fatalf("照片修改缺失卡面照片应被拒绝: %v", err)
	}
	// 修改成功后仓储收到的条目不应携带密钥文本。
	if err := updateService.UpdatePairedItem(ctx, 7, 3, 88, PairedItem{KeyImageID: 11, ReceiptImageID: 0}); err != nil {
		t.Fatalf("照片修改失败: %v", err)
	}
	if updateStub.updatedPairedItem.Code != "" || updateStub.updatedPairedItemID != 88 {
		t.Fatalf("照片修改参数异常: %+v id=%d", updateStub.updatedPairedItem, updateStub.updatedPairedItemID)
	}
	// 无效条目标识必须被拒绝。
	// badIDErr 保存无效条目标识错误。
	if badIDErr := updateService.UpdatePairedItem(ctx, 7, 3, 0, PairedItem{KeyImageID: 11}); !errors.Is(badIDErr, ErrInvalidCardID) {
		t.Fatalf("无效条目标识应返回 ErrInvalidCardID: %v", badIDErr)
	}

	// 列表查询透传状态过滤，非法过滤值被拒绝。
	// listStub 是返回两条预设条目的替身。
	listStub, _ := pairedCardFixture()
	listStub.pairedItems = []PairedItem{{ID: 1, Code: "KEY-1", Status: "unsold"}}
	// listService 是绑定列表替身的服务。
	listService := NewService(&listStub)
	// items、listErr 保存列表结果。
	items, listErr := listService.ListPairedItems(ctx, 7, 3, " unsold ")
	if listErr != nil || len(items) != 1 || listStub.pairedQueryStatus != "unsold" || listStub.pairedQueryCardID != 3 {
		t.Fatalf("列表结果异常: %+v err=%v", items, listErr)
	}
	// 非法状态过滤必须返回校验错误。
	// filterTarget 是用于类型断言的过滤校验错误目标指针。
	var filterTarget *ValidationError
	// _, badFilterErr 保存非法状态过滤的列表结果。
	_, badFilterErr := listService.ListPairedItems(ctx, 7, 3, "bogus")
	if !errors.As(badFilterErr, &filterTarget) {
		t.Fatalf("非法状态过滤应返回校验错误: %v", badFilterErr)
	}

	// 仓储返回 nil 切片时应用层必须归一为空切片，保证 HTTP 编码为 []。
	// nilStub 是不含预设条目的替身。
	nilStub, _ := pairedCardFixture()
	// nilService 是绑定空仓储替身的服务。
	nilService := NewService(&nilStub)
	// emptyItems、emptyErr 保存空列表结果。
	emptyItems, emptyErr := nilService.ListPairedItems(ctx, 7, 3, "")
	if emptyErr != nil || emptyItems == nil || len(emptyItems) != 0 {
		t.Fatalf("空列表应返回非 nil 空切片: %+v err=%v", emptyItems, emptyErr)
	}

	// 删除透传条目标识并执行类型守卫。
	// deleteStub 是记录删除参数的替身。
	deleteStub, _ := pairedCardFixture()
	// deleteService 是绑定替身的服务。
	deleteService := NewService(&deleteStub)
	// deleteErr 保存删除错误。
	if err := deleteService.DeletePairedItem(ctx, 7, 3, 88); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if deleteStub.deletedPairedCardID != 3 || deleteStub.deletedPairedItemID != 88 {
		t.Fatalf("删除参数异常: card=%d item=%d", deleteStub.deletedPairedCardID, deleteStub.deletedPairedItemID)
	}
	// 仓储锁定的条目错误必须原样上浮供 HTTP 层映射 409。
	// lockedStub 是返回锁定错误的替身。
	lockedStub, _ := pairedCardFixture()
	lockedStub.pairedErr = ErrPairedItemLocked
	// lockedService 是绑定锁定替身的服务。
	lockedService := NewService(&lockedStub)
	// lockedErr 保存锁定错误。
	if err := lockedService.DeletePairedItem(ctx, 7, 3, 88); !errors.Is(err, ErrPairedItemLocked) {
		t.Fatalf("锁定条目删除应返回 ErrPairedItemLocked: %v", err)
	}
}

// TestServicePairedDuplicateMapsStableError 验证仓储的重复密钥错误经应用层原样上浮，由 HTTP 边界映射为 409。
func TestServicePairedDuplicateMapsStableError(t *testing.T) {
	// ctx 是不访问真实平台的测试上下文。
	ctx := context.Background()
	// stub 是录入时返回重复错误的替身。
	stub, _ := pairedCardFixture()
	// 重复密钥错误由适配器把数据库稳定错误映射为应用层错误，这里直接预置应用层错误验证透传。
	stub.pairedErr = ErrPairedCodeDuplicate
	// service 是绑定替身的服务。
	service := NewService(&stub)
	// _, addErr 保存录入结果。
	_, addErr := service.AddPairedItem(ctx, 7, 3, PairedItem{Code: "KEY-1", KeyImageID: 11})
	if !errors.Is(addErr, ErrPairedCodeDuplicate) {
		t.Fatalf("重复密钥应返回 ErrPairedCodeDuplicate: %v", addErr)
	}
	// 卡密组不存在时录入必须映射为 ErrNotFound。
	// missingStub 是查询返回不存在的替身。
	missingStub := cardRepositoryStub{getErr: ErrNotFound}
	// missingService 是绑定缺失替身的服务。
	missingService := NewService(&missingStub)
	// _, missingErr 保存录入结果。
	_, missingErr := missingService.AddPairedItem(ctx, 7, 404, PairedItem{Code: "KEY-2", KeyImageID: 11})
	if !errors.Is(missingErr, ErrNotFound) {
		t.Fatalf("缺失卡密组应返回 ErrNotFound: %v", missingErr)
	}
}
