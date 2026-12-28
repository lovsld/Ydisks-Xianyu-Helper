package db

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
)

// TestMultiDB_CardPairedItems 验证迁移 00091 在 SQLite/MySQL/Postgres 三方言下均允许 paired 卡密组类型，
// 且条目录入、去重守卫、FIFO 扣减、台账成本快照、确定失败回补、售出结算、照片修改与未售删除行为一致。
func TestMultiDB_CardPairedItems(t *testing.T) {
	// tg 是当前方言的测试数据库目标。
	for _, tg := range allTestTargets(t) {
		t.Run(tg.name, func(t *testing.T) {
			defer tg.cleanup()
			// ctx 是本用例共用的上下文；s 是当前方言的仓储集合。
			ctx, s := context.Background(), tg.store
			// uid 是本用例独占的用户名。
			uid := fmt.Sprintf("%s_paired_user_%d", tg.name, atomic.AddUint64(&multidbCounter, 1))
			// ok、err 表示创建测试用户的结果与错误。
			ok, err := s.Users.Create(ctx, uid, uid+"@e.com", "pw")
			if err != nil || !ok {
				t.Fatalf("create user: ok=%v err=%v", ok, err)
			}
			// user 是卡密组外键所需的用户。
			user, _ := s.Users.GetByUsername(ctx, uid)

			// 创建 paired 卡密组；若类型约束未随迁移放宽，这里会直接失败。
			// cardID、cardErr 保存新建卡密组标识及错误。
			cardID, cardErr := s.Cards.Create(ctx, &CardFull{
				Name: uid + "_配对组", Type: "paired", UserID: user.ID, Enabled: true, UnitCostCents: 2500,
			})
			if cardErr != nil {
				t.Fatalf("create paired card: %v", cardErr)
			}

			// 按录入顺序放入两条密钥；第二条不带小票照片。
			// firstID、firstErr 保存第一条录入结果。
			firstID, firstErr := s.Cards.AddPairedItem(ctx, user.ID, cardID, "MD-KEY-A", 11, 22)
			if firstErr != nil {
				t.Fatalf("add first item: %v", firstErr)
			}
			// secondID、secondErr 保存第二条录入结果。
			secondID, secondErr := s.Cards.AddPairedItem(ctx, user.ID, cardID, "MD-KEY-B", 33, 0)
			if secondErr != nil {
				t.Fatalf("add second item: %v", secondErr)
			}
			// 重复密钥必须被拒绝。
			// dupErr 保存重复录入错误。
			if _, dupErr := s.Cards.AddPairedItem(ctx, user.ID, cardID, "MD-KEY-A", 11, 0); !errors.Is(dupErr, ErrPairedCodeDuplicate) {
				t.Fatalf("duplicate should be rejected: %v", dupErr)
			}

			// 未售列表应按录入顺序返回两条条目。
			// unsold、unsoldErr 保存未售条目集合。
			unsold, unsoldErr := s.Cards.ListPairedItems(ctx, user.ID, cardID, PairedStatusUnsold)
			if unsoldErr != nil || len(unsold) != 2 || unsold[0].ID != firstID || unsold[1].ID != secondID {
				t.Fatalf("unsold list mismatch: %+v err=%v", unsold, unsoldErr)
			}

			// FIFO 扣减第一条：台账写入 reserved 并带成本快照与订单上下文。
			// item、recordID、reserveErr 保存扣减结果。
			item, recordID, reserveErr := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{RunID: 91, CookieID: "acc", OrderID: "o91", ItemID: "i91", BuyerID: "b91"})
			if reserveErr != nil || item.ID != firstID || item.Code != "MD-KEY-A" || recordID == 0 {
				t.Fatalf("reserve mismatch: item=%+v record=%d err=%v", item, recordID, reserveErr)
			}
			// records 是按订单读取的台账。
			records, recordsErr := s.Cards.ListSaleRecordsByOrder(ctx, user.ID, "o91")
			if recordsErr != nil || len(records) != 1 {
				t.Fatalf("sale records mismatch: %+v err=%v", records, recordsErr)
			}
			// record 是本次扣减对应的台账。
			record := records[0]
			if record.Content != "MD-KEY-A" || record.CardType != "paired" || record.CostCents != 2500 ||
				record.Status != SaleStatusReserved || record.RunID != 91 {
				t.Fatalf("record mismatch: %+v", record)
			}

			// 确定未发送回补：条目回到未售、台账删除；重复回补被状态守卫拒绝。
			// releaseErr 保存回补结果。
			if releaseErr := s.Cards.ReleasePairedItem(ctx, cardID, firstID, recordID); releaseErr != nil {
				t.Fatalf("release: %v", releaseErr)
			}
			// guardErr 保存重复回补的守卫错误。
			if guardErr := s.Cards.ReleasePairedItem(ctx, cardID, firstID, recordID); !errors.Is(guardErr, ErrSaleRecordNotReserved) {
				t.Fatalf("second release should be guarded: %v", guardErr)
			}

			// 再次扣减并结算为 sold：条目状态与台账一致。
			// item2、recordID2、reserve2Err 保存第二次扣减结果。
			item2, recordID2, reserve2Err := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{OrderID: "o91b"})
			if reserve2Err != nil || item2.ID != firstID {
				t.Fatalf("second reserve mismatch: item=%+v err=%v", item2, reserve2Err)
			}
			// markErr 保存结算错误。
			if markErr := s.Cards.MarkSaleRecordsSold(ctx, recordID2); markErr != nil {
				t.Fatalf("mark sold: %v", markErr)
			}
			// soldItems 是 sold 状态条目。
			soldItems, _ := s.Cards.ListPairedItems(ctx, user.ID, cardID, PairedStatusSold)
			if len(soldItems) != 1 || soldItems[0].ID != firstID || soldItems[0].SoldAt == 0 {
				t.Fatalf("sold settle mismatch: %+v", soldItems)
			}
			// 已发出条目不允许修改或删除。
			// lockedErr 保存锁定守卫错误。
			if lockedErr := s.Cards.UpdatePairedItem(ctx, user.ID, cardID, firstID, 11, 0); !errors.Is(lockedErr, ErrPairedItemLocked) {
				t.Fatalf("sold item update should be locked: %v", lockedErr)
			}
			// 删除同样被锁定守卫拒绝。
			// lockedErr 保存删除已发出条目的守卫错误。
			if lockedErr := s.Cards.DeletePairedItem(ctx, user.ID, cardID, firstID); !errors.Is(lockedErr, ErrPairedItemLocked) {
				t.Fatalf("sold item delete should be locked: %v", lockedErr)
			}

			// 未售条目的照片修改与删除。
			// updateErr 保存照片修改错误。
			if updateErr := s.Cards.UpdatePairedItem(ctx, user.ID, cardID, secondID, 44, 55); updateErr != nil {
				t.Fatalf("update images: %v", updateErr)
			}
			// deleteErr 保存删除错误。
			if deleteErr := s.Cards.DeletePairedItem(ctx, user.ID, cardID, secondID); deleteErr != nil {
				t.Fatalf("delete unsold item: %v", deleteErr)
			}
			// 库存耗尽后扣减返回稳定错误。
			// emptyErr 保存耗尽错误。
			if _, _, emptyErr := s.Cards.ReservePairedItem(ctx, cardID, CardSaleMeta{}); !errors.Is(emptyErr, ErrPairedStockEmpty) {
				t.Fatalf("empty stock should error: %v", emptyErr)
			}

			// 卡密组删除时清理全部库存条目，台账保留供核对。
			// cardDeleteErr 保存卡密组删除错误。
			if cardDeleteErr := s.Cards.Delete(ctx, cardID); cardDeleteErr != nil {
				t.Fatalf("delete card: %v", cardDeleteErr)
			}
			// afterDelete 是删除后读取的条目集合，应为空。
			afterDelete, _ := s.Cards.ListPairedItems(ctx, user.ID, cardID, "")
			if len(afterDelete) != 0 {
				t.Fatalf("items should be cleaned with card: %+v", afterDelete)
			}
			// keptRecords 确认售出台账在卡密组删除后仍可核对。
			keptRecords, _ := s.Cards.ListSaleRecordsByOrder(ctx, user.ID, "o91b")
			if len(keptRecords) != 1 || keptRecords[0].Status != SaleStatusSold {
				t.Fatalf("sale record should survive card deletion: %+v", keptRecords)
			}
		})
	}
}
