package db

import (
	"context"
	"testing"
)

// TestOrderPriceAdjustedRoundTrip 验证改价标记的写入、读取与列表暴露：Upsert 置位后 Get/findByIDs/列表查询都带出标记，
// 订单同步的批量写入不携带该字段时不得清除已有标记。
func TestOrderPriceAdjustedRoundTrip(t *testing.T) {
	// store、cleanup 是独立 SQLite 测试库及其释放函数。
	store, cleanup := newTestDB(t)
	defer cleanup()
	// ctx 是不会取消的测试上下文。
	ctx := context.Background()
	// err 是创建订单所属用户的结果。
	if _, err := store.Users.Create(ctx, "price-owner", "price-owner@example.com", "pw"); err != nil {
		t.Fatal(err)
	}
	// owner 是订单所属账号的用户，外键要求订单引用已存在的账号。
	owner, _ := store.Users.GetByUsername(ctx, "price-owner")
	// err 是创建订单所属账号的结果。
	if err := store.Cookies.CreateOwned(ctx, "price-account", "cookie", owner.ID); err != nil {
		t.Fatal(err)
	}
	// adjusted 是恒真的改价标记。
	adjusted := true
	// err 是首次写入带改价标记订单的结果。
	if err := store.Orders.Upsert(ctx, "price-order", OrderUpsertOpts{CookieID: "price-account", ItemID: "price-item", BuyerID: "price-buyer", ChatID: "price-chat", OrderStatus: "pending_ship", Amount: "9.90", PriceAdjusted: &adjusted}); err != nil {
		t.Fatal(err)
	}
	// order 是读回的订单事实。
	order, err := store.Orders.Get(ctx, "price-order")
	if err != nil || order == nil || !order.PriceAdjusted {
		t.Fatalf("改价标记应可读取: order=%+v err=%v", order, err)
	}
	// rows 是批量查询结果。
	rows, err := store.Orders.FindByIDsForAccount(ctx, "price-account", []string{"price-order"})
	if err != nil || rows["price-order"] == nil || !rows["price-order"].PriceAdjusted {
		t.Fatalf("批量查询应带出改价标记: rows=%+v err=%v", rows, err)
	}
	// listRows 是账号分页订单列表。
	listRows, _, err := store.Orders.ListForUser(ctx, OrderListFilter{UserID: owner.ID, Limit: 10})
	if err != nil || len(listRows) == 0 || !listRows[0].PriceAdjusted {
		t.Fatalf("订单列表应带出改价标记: rows=%+v err=%v", listRows, err)
	}
	// 订单同步的批量写入不携带改价标记，不得清除已有标记。
	// err 是批量写入的结果。
	if err := store.Orders.UpsertMany(ctx, []BatchOrderUpsert{{OrderID: "price-order", Options: OrderUpsertOpts{CookieID: "price-account", OrderStatus: "pending_ship", Amount: "9.90"}}}); err != nil {
		t.Fatal(err)
	}
	// order 是同步后读回的订单事实。
	order, err = store.Orders.Get(ctx, "price-order")
	if err != nil || order == nil || !order.PriceAdjusted {
		t.Fatalf("同步写入不应清除改价标记: order=%+v err=%v", order, err)
	}
}
