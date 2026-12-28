package db

import (
	"context"
	"errors"
	"testing"
)

// seedPairedCard 创建一个“卡密+照片”类型且带单位成本的卡密组，返回所有者用户标识和卡密组标识。
func seedPairedCard(t *testing.T, s *Store) (int64, int64) {
	t.Helper()
	// uid 是 seedAccount 创建的测试用户标识；账号标识本用例不直接使用。
	uid, _ := seedAccount(t, s)
	// id、createErr 保存新建卡密组的标识及错误。
	id, createErr := s.Cards.Create(context.Background(), &CardFull{
		Name: "配对组", Type: "paired", UserID: uid, Enabled: true, UnitCostCents: 1500,
	})
	if createErr != nil {
		t.Fatal(createErr)
	}
	return uid, id
}

// TestCards_PairedItemCRUD 覆盖条目录入、去重、归属与类型守卫、状态过滤读取、照片修改和未售删除。
func TestCards_PairedItemCRUD(t *testing.T) {
	// s、cleanup 分别是隔离测试库和清理函数。
	s, cleanup := newTestDB(t)
	defer cleanup()
	// ctx 是测试使用的根上下文。
	ctx := context.Background()
	// uid、cardID 是被测卡密组的所有者和标识。
	uid, cardID := seedPairedCard(t, s)

	// firstID、err 保存第一条录入结果；密钥文本带首尾空白，应被规范化。
	firstID, err := s.Cards.AddPairedItem(ctx, uid, cardID, "  KEY-1  ", 11, 22)
	if err != nil || firstID <= 0 {
		t.Fatalf("录入失败: id=%d err=%v", firstID, err)
	}
	// 同组重复密钥（规范化后相同）必须拒绝，已售出密钥同样占用唯一性。
	// dupErr 保存重复录入返回的错误。
	if _, dupErr := s.Cards.AddPairedItem(ctx, uid, cardID, "KEY-1", 11, 0); !errors.Is(dupErr, ErrPairedCodeDuplicate) {
		t.Fatalf("重复密钥应返回 ErrPairedCodeDuplicate: %v", dupErr)
	}
	// 空密钥必须拒绝。
	// emptyErr 保存空内容录入返回的错误。
	if _, emptyErr := s.Cards.AddPairedItem(ctx, uid, cardID, "   ", 11, 0); emptyErr == nil {
		t.Fatal("空密钥应被拒绝")
	}
	// 其他用户的卡密组必须按 ErrNotFound 隔离。
	// foreignErr 保存跨用户录入返回的错误。
	if _, foreignErr := s.Cards.AddPairedItem(ctx, uid+999, cardID, "KEY-2", 11, 0); !errors.Is(foreignErr, ErrNotFound) {
		t.Fatalf("跨用户录入应返回 ErrNotFound: %v", foreignErr)
	}
	// data 类型卡密组录入 paired 条目必须拒绝。
	// dataID、dataErr 保存 data 卡密组创建结果。
	dataID, dataErr := s.Cards.Create(ctx, &CardFull{Name: "数据组", Type: "data", UserID: uid, Enabled: true, DataContent: "k"})
	if dataErr != nil {
		t.Fatal(dataErr)
	}
	// typeErr 保存类型守卫返回的错误。
	if _, typeErr := s.Cards.AddPairedItem(ctx, uid, dataID, "KEY-3", 11, 0); !errors.Is(typeErr, ErrPairedNotType) {
		t.Fatalf("非 paired 类型应返回 ErrPairedNotType: %v", typeErr)
	}

	// 再录入一条不带小票照片的条目，验证可选图片为 0。
	// secondID、secondErr 保存第二条录入结果。
	secondID, secondErr := s.Cards.AddPairedItem(ctx, uid, cardID, "KEY-2", 33, 0)
	if secondErr != nil || secondID <= firstID {
		t.Fatalf("第二条录入异常: id=%d err=%v", secondID, secondErr)
	}
	// items、listErr 保存按录入顺序读取的全部条目。
	items, listErr := s.Cards.ListPairedItems(ctx, uid, cardID, "")
	if listErr != nil || len(items) != 2 {
		t.Fatalf("列表异常: %+v err=%v", items, listErr)
	}
	// first 是第一条未售条目。
	first := items[0]
	if first.Code != "KEY-1" || first.KeyImageID != 11 || first.ReceiptImageID != 22 || first.Status != PairedStatusUnsold || first.UserID != uid || first.CardID != cardID {
		t.Fatalf("条目内容异常: %+v", first)
	}
	// unsoldOnly 是状态过滤后的条目集合。
	unsoldOnly, filterErr := s.Cards.ListPairedItems(ctx, uid, cardID, PairedStatusUnsold)
	if filterErr != nil || len(unsoldOnly) != 2 {
		t.Fatalf("状态过滤异常: %+v err=%v", unsoldOnly, filterErr)
	}
	// 跨用户读取必须返回空集合而不是他人条目。
	// foreignItems、foreignErr 保存跨用户列表结果。
	foreignItems, foreignErr := s.Cards.ListPairedItems(ctx, uid+999, cardID, "")
	if foreignErr != nil || len(foreignItems) != 0 {
		t.Fatalf("跨用户列表应返回空: %+v err=%v", foreignItems, foreignErr)
	}

	// 替换未售条目的照片成功。
	// updateErr 保存照片修改结果。
	if updateErr := s.Cards.UpdatePairedItem(ctx, uid, cardID, firstID, 44, 55); updateErr != nil {
		t.Fatalf("照片修改失败: %v", updateErr)
	}
	// updated 是修改后重新读取的条目。
	updated, _ := s.Cards.ListPairedItems(ctx, uid, cardID, "")
	if updated[0].KeyImageID != 44 || updated[0].ReceiptImageID != 55 || updated[0].Code != "KEY-1" {
		t.Fatalf("修改结果异常: %+v", updated[0])
	}
	// 修改不存在的条目必须映射为锁定保护错误。
	// missingErr 保存无效条目修改返回的错误。
	if missingErr := s.Cards.UpdatePairedItem(ctx, uid, cardID, 999999, 44, 0); !errors.Is(missingErr, ErrPairedItemLocked) {
		t.Fatalf("无效条目修改应返回 ErrPairedItemLocked: %v", missingErr)
	}

	// 删除未售条目成功，且不影响台账。
	// deleteErr 保存删除结果。
	if deleteErr := s.Cards.DeletePairedItem(ctx, uid, cardID, secondID); deleteErr != nil {
		t.Fatalf("删除失败: %v", deleteErr)
	}
	// remaining 是删除后剩余的条目。
	remaining, _ := s.Cards.ListPairedItems(ctx, uid, cardID, "")
	if len(remaining) != 1 || remaining[0].ID != firstID {
		t.Fatalf("删除结果异常: %+v", remaining)
	}
	// 重复删除必须返回锁定保护错误。
	// againErr 保存重复删除返回的错误。
	if againErr := s.Cards.DeletePairedItem(ctx, uid, cardID, secondID); !errors.Is(againErr, ErrPairedItemLocked) {
		t.Fatalf("重复删除应返回 ErrPairedItemLocked: %v", againErr)
	}

	// 卡密组删除时级联清理全部库存条目。
	// cardDeleteErr 保存卡密组删除结果。
	if cardDeleteErr := s.Cards.Delete(ctx, cardID); cardDeleteErr != nil {
		t.Fatalf("删除卡密组失败: %v", cardDeleteErr)
	}
	// afterCardDelete 是卡密组删除后的条目集合，应为空。
	afterCardDelete, _ := s.Cards.ListPairedItems(ctx, uid, cardID, "")
	if len(afterCardDelete) != 0 {
		t.Fatalf("卡密组删除后条目应被清理: %+v", afterCardDelete)
	}
}

// TestCards_ReserveReleaseSettlePairedItem 覆盖扣减的 FIFO 顺序、台账与成本快照、确定失败回补、
// 售出结算及库存耗尽、类型守卫等错误路径。
func TestCards_ReserveReleaseSettlePairedItem(t *testing.T) {
	// s、cleanup 分别是隔离测试库和清理函数。
	s, cleanup := newTestDB(t)
	defer cleanup()
	// ctx 是测试使用的根上下文。
	ctx := context.Background()
	// uid、cardID 是被测卡密组的所有者和标识。
	uid, cardID := seedPairedCard(t, s)
	// 按录入顺序放入两条密钥。
	// firstID、err1 保存第一条录入结果。
	firstID, err1 := s.Cards.AddPairedItem(ctx, uid, cardID, "KEY-A", 11, 22)
	if err1 != nil {
		t.Fatal(err1)
	}
	// secondID、err2 保存第二条录入结果。
	secondID, err2 := s.Cards.AddPairedItem(ctx, uid, cardID, "KEY-B", 33, 0)
	if err2 != nil {
		t.Fatal(err2)
	}

	// 第一次扣减必须取出录入最早的 KEY-A，并写入带订单上下文与成本快照的 reserved 台账。
	// item、recordID、err 保存扣减结果。
	item, recordID, err := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{RunID: 7, CookieID: "acc1", OrderID: "o1", ItemID: "i1", BuyerID: "b1"})
	if err != nil || item.Code != "KEY-A" || item.ID != firstID || recordID == 0 {
		t.Fatalf("扣减结果异常: item=%+v record=%d err=%v", item, recordID, err)
	}
	// 扣减后条目状态与台账关联必须同步落库。
	// stored 是重新读取的条目。
	stored, _ := s.Cards.ListPairedItems(ctx, uid, cardID, PairedStatusReserved)
	if len(stored) != 1 || stored[0].SaleRecordID != recordID {
		t.Fatalf("reserved 状态异常: %+v", stored)
	}
	// records 是按订单读取的台账。
	records, recordsErr := s.Cards.ListSaleRecordsByOrder(ctx, uid, "o1")
	if recordsErr != nil || len(records) != 1 {
		t.Fatalf("台账异常: %+v err=%v", records, recordsErr)
	}
	// record 是本次扣减对应的台账记录。
	record := records[0]
	if record.Content != "KEY-A" || record.Status != SaleStatusReserved || record.CardType != "paired" ||
		record.CostCents != 1500 || record.RunID != 7 || record.CookieID != "acc1" || record.Source != SaleSourceAuto {
		t.Fatalf("台账内容异常: %+v", record)
	}

	// 台账确认售出后，关联库存条目必须同步结算为 sold 并记录售出时间。
	// markErr 保存结算错误。
	if markErr := s.Cards.MarkSaleRecordsSold(ctx, recordID); markErr != nil {
		t.Fatalf("结算失败: %v", markErr)
	}
	// soldItems 是 sold 状态条目。
	soldItems, _ := s.Cards.ListPairedItems(ctx, uid, cardID, PairedStatusSold)
	if len(soldItems) != 1 || soldItems[0].SoldAt == 0 {
		t.Fatalf("条目未结算为 sold: %+v", soldItems)
	}
	// 已结算条目再次结算必须安全忽略。
	// repeatErr 保存重复结算错误。
	if repeatErr := s.Cards.MarkSaleRecordsSold(ctx, recordID); repeatErr != nil {
		t.Fatalf("重复结算应被忽略: %v", repeatErr)
	}
	// 已发出条目不允许再修改或删除。
	// lockedErr 保存锁定守卫错误。
	if lockedErr := s.Cards.UpdatePairedItem(ctx, uid, cardID, firstID, 11, 0); !errors.Is(lockedErr, ErrPairedItemLocked) {
		t.Fatalf("已发出条目修改应被拒绝: %v", lockedErr)
	}

	// 第二次扣减按 FIFO 取出 KEY-B；构造确定未发送场景验证回补。
	// item2、recordID2、err2 保存第二次扣减结果。
	item2, recordID2, err2 := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{OrderID: "o2"})
	if err2 != nil || item2.Code != "KEY-B" || item2.ID != secondID {
		t.Fatalf("第二次扣减异常: item=%+v err=%v", item2, err2)
	}
	// releaseErr 保存回补结果。
	if releaseErr := s.Cards.ReleasePairedItem(ctx, cardID, item2.ID, recordID2); releaseErr != nil {
		t.Fatalf("回补失败: %v", releaseErr)
	}
	// unsold 是回补后的未售条目，KEY-B 应回到库存且台账被删除。
	unsold, _ := s.Cards.ListPairedItems(ctx, uid, cardID, PairedStatusUnsold)
	if len(unsold) != 1 || unsold[0].Code != "KEY-B" || unsold[0].SaleRecordID != 0 {
		t.Fatalf("回补结果异常: %+v", unsold)
	}
	// 台账已被删除后再次回补必须返回状态守卫错误，库存保持不变。
	// orphanErr 保存重复回补返回的错误。
	if orphanErr := s.Cards.ReleasePairedItem(ctx, cardID, secondID, recordID2); !errors.Is(orphanErr, ErrSaleRecordNotReserved) {
		t.Fatalf("已结算台账回补应返回 ErrSaleRecordNotReserved: %v", orphanErr)
	}

	// 回补后的 KEY-B 重新参与 FIFO：下一次扣减必须再次取出它，验证回补确实恢复库存。
	// rebornItem、rebornRecord、rebornErr 保存 KEY-B 的再次扣减结果。
	rebornItem, rebornRecord, rebornErr := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{OrderID: "o3"})
	if rebornErr != nil || rebornItem.Code != "KEY-B" || rebornItem.ID != secondID {
		t.Fatalf("回补后扣减异常: %+v err=%v", rebornItem, rebornErr)
	}
	// 结算 KEY-B 让它退出库存，为耗尽场景做准备。
	// settleErr 保存结算错误。
	if settleErr := s.Cards.MarkSaleRecordsSold(ctx, rebornRecord); settleErr != nil {
		t.Fatal(settleErr)
	}
	// thirdID、err3 保存第三条录入结果。
	thirdID, err3 := s.Cards.AddPairedItem(ctx, uid, cardID, "KEY-C", 11, 0)
	if err3 != nil {
		t.Fatal(err3)
	}
	// 扣空 KEY-C 后组内不再有未售条目。
	// itemC、recordC、errC 保存 KEY-C 的扣减结果。
	itemC, recordC, errC := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{})
	if errC != nil || itemC.Code != "KEY-C" || itemC.ID != thirdID {
		t.Fatalf("KEY-C 扣减异常: %+v err=%v", itemC, errC)
	}
	// emptyErr 保存库存耗尽时返回的错误。
	if _, _, emptyErr := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{}); !errors.Is(emptyErr, ErrPairedStockEmpty) {
		t.Fatalf("库存耗尽应返回 ErrPairedStockEmpty: %v", emptyErr)
	}
	// 台账未结算时释放必须成功，避免运行失败后库存被锁死。
	// releaseCErr 保存释放结果。
	if releaseCErr := s.Cards.ReleasePairedItem(ctx, cardID, thirdID, recordC); releaseCErr != nil {
		t.Fatalf("释放失败: %v", releaseCErr)
	}

	// 非 paired 卡密组扣减必须返回类型守卫错误。
	// dataErr 保存 data 卡密组创建错误。
	dataID, dataErr := s.Cards.Create(ctx, &CardFull{Name: "数据组", Type: "data", UserID: uid, Enabled: true, DataContent: "k"})
	if dataErr != nil {
		t.Fatal(dataErr)
	}
	// guardErr 保存类型守卫错误。
	if _, _, guardErr := s.Cards.ReservePairedItem(ctx, dataID, CardSaleMeta{}); !errors.Is(guardErr, ErrPairedNotType) {
		t.Fatalf("非 paired 扣减应返回 ErrPairedNotType: %v", guardErr)
	}
	// 不存在的卡密组必须映射为 ErrNotFound。
	// missingErr 保存缺失卡密组错误。
	if _, _, missingErr := s.Cards.ReservePairedItem(ctx, 999999, CardSaleMeta{}); !errors.Is(missingErr, ErrNotFound) {
		t.Fatalf("缺失卡密组应返回 ErrNotFound: %v", missingErr)
	}
}

// TestCards_SettlePairedItemsForSaleRecordsRunTail 验证运行收口把本次运行关联的 reserved 台账与
// “卡密+照片”条目在同一事务内结算为 sold，其他运行的条目不受影响。
func TestCards_SettlePairedItemsForSaleRecordsRunTail(t *testing.T) {
	// s、cleanup 分别是隔离测试库和清理函数。
	s, cleanup := newTestDB(t)
	defer cleanup()
	// ctx 是测试使用的根上下文。
	ctx := context.Background()
	// uid、cardID 是被测卡密组的所有者和标识。
	uid, cardID := seedPairedCard(t, s)
	// addItemErr 保存录入结果；条目主键通过扣减返回值断言。
	_, addItemErr := s.Cards.AddPairedItem(ctx, uid, cardID, "KEY-RUN", 11, 0)
	if addItemErr != nil {
		t.Fatal(addItemErr)
	}
	// 两次扣减分别属于运行 11 和 22；台账标识由对照断言使用。
	// runItem、runErr 保存运行 11 的扣减结果。
	runItem, _, runErr := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{RunID: 11, OrderID: "o11"})
	if runErr != nil || runItem.Code != "KEY-RUN" {
		t.Fatalf("运行 11 扣减异常: %+v err=%v", runItem, runErr)
	}
	// 第二条密钥用于运行 22 的对照扣减。
	// otherID、otherErr 保存第二条录入结果。
	otherID, otherErr := s.Cards.AddPairedItem(ctx, uid, cardID, "KEY-OTHER", 33, 0)
	if otherErr != nil {
		t.Fatal(otherErr)
	}
	// otherItem、otherRecord、otherReserveErr 保存运行 22 的扣减结果。
	otherItem, otherRecord, otherReserveErr := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{RunID: 22, OrderID: "o22"})
	if otherReserveErr != nil || otherItem.ID != otherID {
		t.Fatalf("运行 22 扣减异常: %+v err=%v", otherItem, otherReserveErr)
	}

	// tx 是收口事务。
	tx, beginErr := s.DB.BeginTx(ctx, nil)
	if beginErr != nil {
		t.Fatal(beginErr)
	}
	// finishErr 保存运行 11 成功收口错误。
	if finishErr := finishRunTail(ctx, tx, fakeRunResult{affected: 1}, "success", 11); finishErr != nil {
		t.Fatal(finishErr)
	}
	// settled 是收口后 sold 状态条目，只应包含运行 11 的密钥。
	settled, _ := s.Cards.ListPairedItems(ctx, uid, cardID, PairedStatusSold)
	if len(settled) != 1 || settled[0].Code != "KEY-RUN" || settled[0].SoldAt == 0 {
		t.Fatalf("运行收口结算异常: %+v", settled)
	}
	// 运行 22 的条目仍应保持 reserved。
	// reserved 是 reserved 状态条目。
	reserved, _ := s.Cards.ListPairedItems(ctx, uid, cardID, PairedStatusReserved)
	if len(reserved) != 1 || reserved[0].SaleRecordID != otherRecord {
		t.Fatalf("对照运行条目状态异常: %+v", reserved)
	}
}

// fakeRunResult 是满足 requireAutomationRunOwner 校验的最小运行更新结果替身。
type fakeRunResult struct {
	// affected 是模拟的更新命中行数。
	affected int64
}

// LastInsertId 返回 0；台账结算路径不依赖自增标识。
func (f fakeRunResult) LastInsertId() (int64, error) { return 0, nil }

// RowsAffected 返回模拟的命中行数。
func (f fakeRunResult) RowsAffected() (int64, error) { return f.affected, nil }
