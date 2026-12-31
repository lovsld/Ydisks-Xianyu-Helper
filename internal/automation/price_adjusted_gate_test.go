package automation

import (
	"context"
	"testing"
	"time"

	"xianyu-go/internal/db"
)

// seedPriceAdjustedOrder 写入一条付款门禁测试订单；adjusted 为真时同时置位订单改价标记。
func seedPriceAdjustedOrder(t *testing.T, store *db.Store, orderID string, adjusted bool) {
	t.Helper()
	// opts 是订单夹具字段，规格与付款规则动作保持一致。
	opts := db.OrderUpsertOpts{ItemID: "gate-item", BuyerID: "gate-buyer", CookieID: "gate-acc", ChatID: "gate-chat", OrderStatus: "pending_ship", Quantity: "1", Amount: "9.90", SpecName: "颜色", SpecValue: "黑"}
	if adjusted {
		// yes 是恒真的改价标记。
		yes := true
		opts.PriceAdjusted = &yes
	}
	// err 保存当前调用返回的错误，非空时测试立即失败。
	if err := store.Orders.Upsert(context.Background(), orderID, opts); err != nil {
		t.Fatalf("写入改价订单夹具失败: %v", err)
	}
}

// newPriceGateCenter 在付款门禁夹具上重建带人工处理通知探针与确认发货替身的自动化中心。
func newPriceGateCenter(t *testing.T, probe *triggerAwareNotificationProbe) (paidGateFixture, func()) {
	t.Helper()
	// fixture、cleanup 分别是付款门禁测试夹具及其资源释放函数。
	fixture, cleanup := newPaidGateFixture(t)
	// center 使用探针通知器和明确确认发货成功的平台替身重建，便于断言人工发货与改价通知。
	fixture.center = NewWithDependencies(fixture.store, testSenderProvider{sender: fixture.sender}, nil, CenterDependencies{
		MTop:     &fakeMTop{consignOk: true, consignRet: []string{"SUCCESS::调用成功"}},
		Notifier: probe,
	})
	return fixture, cleanup
}

// TestExtractTaskFromWS_PriceModified 验证卖家改价确认卡片被识别为独立的事实触发器，且不会误判为拍下或付款事件。
func TestExtractTaskFromWS_PriceModified(t *testing.T) {
	// raw 是改价确认卡片报文：业务键带 TRADE_MODIFY_FEE，订单号来自交易卡片链接。
	raw := mustMap(t, `{"1":{"2":"63107041124@goofish","7":1,"10":{"reminderContent":"[我已修改价格]","extJson":"{\"updateKey\":\"chat:63107041124:10:TRADE_MODIFY_FEE:26\"}"},"6":{"3":{"5":"{\"dxCard\":{\"item\":{\"main\":{\"targetUrl\":\"fleamarket://order_detail?id=3310145690545023994&role=seller\"}}}}"}}}}`)
	// task 是提取出的改价自动化任务。
	task := ExtractTaskFromWS("acc1", "cookie", raw)
	if task == nil || task.TriggerType != TriggerPriceModified || task.OrderID != "3310145690545023994" {
		t.Fatalf("改价卡片应识别为 price_modified: %+v", task)
	}
	// 普通聊天文本命中改价文案但无系统标记时不产生任务。
	plain := mustMap(t, `{"1":{"2":"63107041124@goofish","7":2,"10":{"reminderContent":"我已修改价格"}}}`)
	// plainTask 是普通聊天报文的解析结果，正确行为是不产生任何任务。
	plainTask := ExtractTaskFromWS("acc1", "cookie", plain)
	if plainTask != nil {
		t.Fatalf("非系统改价文本不应产生任务: %+v", plainTask)
	}
}

// TestPaidDeliveryBlockedReasonCoversPriceAdjusted 验证改价订单被付款发货门禁拦截，系统已发货仍优先拦截。
func TestPaidDeliveryBlockedReasonCoversPriceAdjusted(t *testing.T) {
	// cases 覆盖改价拦截、未改价放行与系统发货优先边界。
	cases := []struct {
		// name 是用例名称。
		name string
		// order 是输入订单。
		order *db.Order
		// want 是期望的拦截原因。
		want string
	}{
		{name: "未改价放行", order: &db.Order{OrderStatus: "pending_ship"}},
		{name: "改价拦截", order: &db.Order{OrderStatus: "pending_ship", PriceAdjusted: true}, want: reasonOrderPriceAdjusted},
		{name: "系统发货优先拦截", order: &db.Order{OrderStatus: "pending_ship", SystemShipped: true, PriceAdjusted: true}, want: "system_shipped"},
	}
	// testCase 是当前待验证的边界。
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// got 保存被测函数的实际返回值，用于与期望值比较。
			if got := paidDeliveryBlockedReason(testCase.order); got != testCase.want {
				t.Fatalf("paidDeliveryBlockedReason=%q want %q", got, testCase.want)
			}
		})
	}
}

// TestPaidEventSkipsPriceAdjustedOrderAndNotifiesManual 验证改价订单的付款事件不自动发货，并发送一次人工发货通知。
func TestPaidEventSkipsPriceAdjustedOrderAndNotifiesManual(t *testing.T) {
	// probe 记录人工处理通知的环节、原因和幂等键。
	probe := &triggerAwareNotificationProbe{}
	// fixture、cleanup 分别是带探针通知器的门禁夹具及其释放函数。
	fixture, cleanup := newPriceGateCenter(t, probe)
	defer cleanup()
	// ctx 限定测试内的同步数据库调用。
	ctx := context.Background()
	seedPriceAdjustedOrder(t, fixture.store, "gate-price-adjusted", true)
	// err 保存 HandleTask 的返回错误；门禁拦截必须安全返回 nil。
	if err := fixture.center.HandleTask(ctx, paidTask("gate-price-adjusted")); err != nil {
		t.Fatalf("改价订单付款事件应被门禁拦截: %v", err)
	}
	if len(fixture.sender.texts) != 0 || fixture.runCount(t, "gate-price-adjusted") != 0 {
		t.Fatalf("改价订单不应自动发卡或创建运行: texts=%v runs=%d", fixture.sender.texts, fixture.runCount(t, "gate-price-adjusted"))
	}
	if probe.manualCalls != 1 || probe.manualAction != "改价订单人工发货" {
		t.Fatalf("应发送一次改价人工发货通知: calls=%d action=%q", probe.manualCalls, probe.manualAction)
	}
	// wantKey 是同一账号与订单共享的通知幂等键。
	wantKey := "manual-intervention:price-adjusted:gate-acc:gate-price-adjusted"
	if probe.manualKey != wantKey {
		t.Fatalf("通知幂等键=%q want %q", probe.manualKey, wantKey)
	}
	// 重复付款事件仍不得创建运行或发卡。
	if err := fixture.center.HandleTask(ctx, paidTask("gate-price-adjusted")); err != nil {
		t.Fatal(err)
	}
	if len(fixture.sender.texts) != 0 || fixture.runCount(t, "gate-price-adjusted") != 0 {
		t.Fatalf("重复付款事件不应发货: texts=%v runs=%d", fixture.sender.texts, fixture.runCount(t, "gate-price-adjusted"))
	}
}

// TestPriceModifiedEventMarksOrderForManualDelivery 验证改价事实事件写入订单标记，随后付款事件被门禁转人工。
func TestPriceModifiedEventMarksOrderForManualDelivery(t *testing.T) {
	// fixture、cleanup 分别是带探针通知器的门禁夹具及其释放函数。
	fixture, cleanup := newPriceGateCenter(t, &triggerAwareNotificationProbe{})
	defer cleanup()
	// ctx 限定测试内的同步数据库调用。
	ctx := context.Background()
	seedPriceAdjustedOrder(t, fixture.store, "gate-modify-mark", false)
	// task 模拟平台改价确认卡片产生的事实事件。
	task := Task{Source: "ws", AccountID: "gate-acc", OrderRole: OrderRoleSeller, TriggerType: TriggerPriceModified, ChatID: "gate-chat", OrderID: "gate-modify-mark", ItemID: "gate-item", BuyerID: "gate-buyer", Text: "我已修改价格"}
	// err 保存改价事件处理错误，非空时测试立即失败。
	if err := fixture.center.HandleTask(ctx, task); err != nil {
		t.Fatalf("改价事件处理失败: %v", err)
	}
	// order 是标记后的本地订单事实。
	order, err := fixture.store.Orders.Get(ctx, "gate-modify-mark")
	if err != nil || order == nil || !order.PriceAdjusted {
		t.Fatalf("改价事件应写入订单改价标记: order=%+v err=%v", order, err)
	}
	// 付款事件随后被门禁拦截，不自动发货。
	if err := fixture.center.HandleTask(ctx, paidTask("gate-modify-mark")); err != nil {
		t.Fatal(err)
	}
	if len(fixture.sender.texts) != 0 || fixture.runCount(t, "gate-modify-mark") != 0 {
		t.Fatalf("改价后付款不应自动发货: texts=%v runs=%d", fixture.sender.texts, fixture.runCount(t, "gate-modify-mark"))
	}
}

// TestManualFullDeliveryStillSendsForPriceAdjustedOrder 验证改价订单的人工完整发货不受付款门禁影响。
func TestManualFullDeliveryStillSendsForPriceAdjustedOrder(t *testing.T) {
	// fixture、cleanup 分别是带探针通知器的门禁夹具及其释放函数。
	fixture, cleanup := newPriceGateCenter(t, &triggerAwareNotificationProbe{})
	defer cleanup()
	// ctx 限定测试内的同步数据库调用。
	ctx := context.Background()
	seedPriceAdjustedOrder(t, fixture.store, "gate-manual-ok", true)
	// order 是人工发货入口读取的订单事实。
	order, err := fixture.store.Orders.Get(ctx, "gate-manual-ok")
	if err != nil {
		t.Fatal(err)
	}
	// sent 是人工完整发货发出的内容数量。
	sent, err := fixture.center.ManualFullDelivery(ctx, order)
	if err != nil || sent == 0 {
		t.Fatalf("改价订单应允许人工完整发货: sent=%d err=%v", sent, err)
	}
	if len(fixture.sender.texts) == 0 {
		t.Fatal("人工发货应发送卡密内容")
	}
}

// TestResumedPriceAdjustedRunIsNotDelivered 验证已改价订单的既有付款运行在恢复链路中不再自动发卡。
func TestResumedPriceAdjustedRunIsNotDelivered(t *testing.T) {
	// fixture、cleanup 分别是带探针通知器的门禁夹具及其释放函数。
	fixture, cleanup := newPriceGateCenter(t, &triggerAwareNotificationProbe{})
	defer cleanup()
	// ctx 限定测试内的同步数据库调用。
	ctx := context.Background()
	seedPriceAdjustedOrder(t, fixture.store, "gate-resume-price", true)
	// runID 是零进度的付款运行记录。
	runID := catchupRun(t, fixture.store, fixture.ruleID, "gate-acc", "gate-resume-price", "{}")
	// task 携带运行 ID，模拟恢复链路继续执行既有运行。
	task := paidTask("gate-resume-price")
	task.Raw = map[string]any{"automation_run_id": runID}
	// err 保存恢复处理错误，非空时测试立即失败。
	if err := fixture.center.HandleTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	// run 是恢复后的运行状态；订单仍待发货时取消条件不生效，运行保留原状等待人工发货。
	run, err := fixture.store.Automation.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(fixture.sender.texts) != 0 || run.SentCount != 0 {
		t.Fatalf("改价订单的恢复运行不应自动发卡: texts=%v run=%+v", fixture.sender.texts, run)
	}
}

// TestAIPricingAdjustMarksOrderPriceAdjusted 验证 AI 报价改价成功后写入订单改价标记与目标金额。
func TestAIPricingAdjustMarksOrderPriceAdjusted(t *testing.T) {
	// store、cleanup 保存改价标记测试数据库及清理函数。
	store, cleanup := newAutomationTestStore(t)
	defer cleanup()
	// ctx 是报价与订单事件共用的测试上下文。
	ctx := context.Background()
	// err 保存 AI 议价开关写入错误，非空时测试立即失败。
	if err := store.AIReply.UpsertSettings(ctx, "cid", db.AIReplySettings{AIEnabled: true, AutoAdjustPriceEnabled: true, MaxDiscountPercent: 10, MaxDiscountAmount: 20, MaxBargainRounds: 3, AIMode: "bargain_only"}); err != nil {
		t.Fatal(err)
	}
	// quote 是已经成功发送给指定买家和会话的 9.90 元报价。
	quote := db.AIBargainQuote{CookieID: "cid", ChatID: "chat-mark", BuyerID: "buyer-mark", ItemID: "item-mark", PriceCents: 990}
	// err 保存待消费报价写入错误，非空时测试立即失败。
	if err := store.AIReply.ReplacePendingQuote(ctx, quote, time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	// fake 是明确确认订单改价成功的平台客户端。
	fake := &fakeMTop{adjustOk: true, adjustRet: []string{"SUCCESS::调用成功"}}
	// center 是启用真实改价能力的自动化中心。
	center := NewWithDependencies(store, nil, nil, CenterDependencies{MTop: fake})
	// task 是买家拍下未付款订单事件的完整事实。
	task := Task{AccountID: "cid", TriggerType: TriggerOrderCreated, OrderID: "order-mark", ChatID: "chat-mark", BuyerID: "buyer-mark", ItemID: "item-mark", Quantity: "1"}
	// err 保存订单创建事件处理错误，非空时测试立即失败。
	if err := center.HandleTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	// order 是改价后的本地订单事实。
	order, err := store.Orders.Get(ctx, "order-mark")
	if err != nil || order == nil || !order.PriceAdjusted || order.Amount != "9.90" {
		t.Fatalf("改价后订单应带改价标记与目标金额: order=%+v err=%v", order, err)
	}
}
