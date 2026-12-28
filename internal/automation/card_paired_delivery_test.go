package automation

import (
	"context"
	"errors"
	"testing"

	"xianyu-go/internal/db"
)

// pairedDeliveryFixture 创建带所有者标识和订单上下文的隔离夹具，并返回录入两条密钥的 paired 卡密组。
func pairedDeliveryFixture(t *testing.T) (*db.Store, int64, Task, func()) {
	t.Helper()
	// ctx 是夹具装配共用的上下文。
	ctx := context.Background()
	// store、cleanup 是隔离测试数据库及其清理函数。
	store, cleanup := newAutomationTestStore(t)
	// admin 是卡密组所有者的测试管理员。
	admin, adminErr := store.Users.GetByUsername(ctx, "admin")
	if adminErr != nil {
		cleanup()
		t.Fatal(adminErr)
	}
	// cardID 是新建 paired 卡密组标识，带单位成本快照用于台账断言。
	cardID, createErr := store.Cards.Create(ctx, &db.CardFull{
		Name: "配对发货组", Type: "paired", UserID: admin.ID, Enabled: true, UnitCostCents: 3000,
	})
	if createErr != nil {
		cleanup()
		t.Fatal(createErr)
	}
	// 第一条密钥带卡面照片 11 与小票照片 22；第二条只有卡面照片 33。
	// firstErr、secondErr 保存两条录入错误。
	_, firstErr := store.Cards.AddPairedItem(ctx, admin.ID, cardID, "PAIR-A", 11, 22)
	if firstErr != nil {
		cleanup()
		t.Fatal(firstErr)
	}
	// secondErr 保存第二条密钥的录入错误。
	_, secondErr := store.Cards.AddPairedItem(ctx, admin.ID, cardID, "PAIR-B", 33, 0)
	if secondErr != nil {
		cleanup()
		t.Fatal(secondErr)
	}
	// task 是购买数量为 1 的发货任务，订单上下文完整。
	task := Task{AccountID: "cid", OrderID: "paired-order", ItemID: "item-1", BuyerID: "buyer-1", ChatID: "chat", Quantity: "1"}
	return store, cardID, task, cleanup
}

// pairedAction 构造指向被测卡密组的发卡动作。
func pairedAction(cardID int64, deliveryCount int) db.AutomationAction {
	// 返回付款发货规则中常见的 send_card 动作，配置为空 JSON。
	return db.AutomationAction{ActionType: ActionSendCard, Enabled: true, CardID: cardID, DeliveryCount: deliveryCount, ConfigJSON: `{}`}
}

// pairedImageSender 按图片主键注入失败的发送器替身：failImageID 非零且等于当前图片主键时返回 failErr，
// 其余图片复用 libraryImageSender 的成功记录行为，用于单独验证小票照片失败分支。
type pairedImageSender struct {
	// libraryImageSender 提供文本发送与图片发送顺序记录。
	*libraryImageSender
	// failImageID 是需要注入失败的资源库图片主键，0 表示不注入。
	failImageID int64
	// failErr 是注入失败时返回的错误。
	failErr error
}

// SendLibraryImage 对指定图片主键返回注入错误，其余按默认逻辑记录并成功。
func (s *pairedImageSender) SendLibraryImage(ctx context.Context, chatID, toUserID string, imageID, cardID int64) error {
	// 注入目标与当前图片一致时直接返回失败，不记录成功发送。
	if s.failImageID != 0 && imageID == s.failImageID {
		return s.failErr
	}
	return s.libraryImageSender.SendLibraryImage(ctx, chatID, toUserID, imageID, cardID)
}

// itemStatuses 读取卡密组指定状态的条目密钥集合，用于断言库存流转。
func itemStatuses(t *testing.T, store *db.Store, userID, cardID int64, status string) []string {
	t.Helper()
	// items、listErr 保存条目读取结果。
	items, listErr := store.Cards.ListPairedItems(context.Background(), userID, cardID, status)
	if listErr != nil {
		t.Fatal(listErr)
	}
	// codes 按录入顺序保存密钥文本。
	codes := make([]string, 0, len(items))
	for /* item 是当前遍历的库存条目。 */ _, item := range items {
		codes = append(codes, item.Code)
	}
	return codes
}

// TestPairedCardDeliverySendsTrioInOrder 验证单个发送单位按 密钥文字 → 卡面照片 → 小票照片 顺序发送，
// 台账确认售出并带成本快照，未消费条目保持未售。
func TestPairedCardDeliverySendsTrioInOrder(t *testing.T) {
	// store、cardID、task、cleanup 是隔离夹具。
	store, cardID, task, cleanup := pairedDeliveryFixture(t)
	defer cleanup()
	// sender 记录文本与图片库图片的混合发送顺序。
	sender := &libraryImageSender{testSender: &testSender{}}
	// center 是绑定测试发送器的自动化中心。
	center := New(store, anySenderProvider{sender: sender}, nil)
	// admin 是卡密组所有者，用于按状态读取条目。
	admin, _ := store.Users.GetByUsername(context.Background(), "admin")

	// result、err 保存发卡结果。
	result, err := center.actions.sendCardWithProof(context.Background(), task, pairedAction(cardID, 1))
	if err != nil || result.sent != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	// 发送顺序必须是 卡面照片 11、小票照片 22、密钥文字 PAIR-A（密钥最后发出，防止买家在订单发货前拿到密钥）。
	if len(sender.order) != 3 || sender.order[0] != "image:1" || sender.order[1] != "image:2" || sender.order[2] != "text:PAIR-A" {
		t.Fatalf("发送顺序异常: %+v", sender.order)
	}
	if sender.imageIDs[0] != 11 || sender.imageIDs[1] != 22 || sender.cardIDs[0] != cardID {
		t.Fatalf("图片发送异常: ids=%v cards=%v", sender.imageIDs, sender.cardIDs)
	}
	// proof 凭证按发送顺序记录两张 library_image 消息与最后的密钥文本，文本进入确认发货凭证。
	if len(result.proof.messages) != 3 || result.proof.messages[0].Kind != "library_image" || result.proof.messages[0].Content != "11" ||
		result.proof.messages[1].Kind != "library_image" || result.proof.messages[1].Content != "22" ||
		result.proof.messages[2].Kind != "text" || result.proof.messages[2].Content != "PAIR-A" ||
		result.proof.tradeText != "PAIR-A" || result.proof.preparedUnits != 1 || result.proof.expectedUnits != 1 {
		t.Fatalf("凭证异常: %+v", result.proof)
	}
	// 台账记录为已售并带订单上下文与成本快照。
	records, _ := store.Cards.ListSaleRecordsByOrder(context.Background(), admin.ID, task.OrderID)
	if len(records) != 1 || records[0].Content != "PAIR-A" || records[0].CardType != "paired" ||
		records[0].Status != db.SaleStatusSold || records[0].CostCents != 3000 || records[0].BuyerID != "buyer-1" {
		t.Fatalf("台账异常: %+v", records)
	}
	// 库存流转：PAIR-A 已结算为 sold，PAIR-B 保持未售。
	if sold := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusSold); len(sold) != 1 || sold[0] != "PAIR-A" {
		t.Fatalf("已售条目异常: %+v", sold)
	}
	// unsold 是仍未被消费的第二条密钥集合。
	if unsold := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusUnsold); len(unsold) != 1 || unsold[0] != "PAIR-B" {
		t.Fatalf("未售条目异常: %+v", unsold)
	}
}

// TestPairedCardDeliveryQuantityConsumesFIFO 验证购买数量按每份 1 条放大发送单位，FIFO 消耗全部条目，
// 无小票照片的条目只发 密钥+卡面照片 两条消息。
func TestPairedCardDeliveryQuantityConsumesFIFO(t *testing.T) {
	// store、cardID、task、cleanup 是隔离夹具。
	store, cardID, task, cleanup := pairedDeliveryFixture(t)
	defer cleanup()
	// task2 把购买数量放大到 2。
	task2 := task
	task2.Quantity = "2"
	// sender 记录全部发送顺序。
	sender := &libraryImageSender{testSender: &testSender{}}
	// center 是绑定测试发送器的自动化中心。
	center := New(store, anySenderProvider{sender: sender}, nil)

	// result、err 保存发卡结果；两个发送单位共 5 条消息（3+2）。
	result, err := center.actions.sendCardWithProof(context.Background(), task2, pairedAction(cardID, 1))
	if err != nil || result.sent != 2 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	// 第一条单位消耗 PAIR-A（卡面照、小票照、密钥文字），第二条消耗 PAIR-B（卡面照、密钥文字）。
	if len(sender.order) != 5 || sender.order[0] != "image:1" || sender.order[1] != "image:2" || sender.order[2] != "text:PAIR-A" ||
		sender.order[3] != "image:3" || sender.order[4] != "text:PAIR-B" {
		t.Fatalf("FIFO 顺序异常: %+v", sender.order)
	}
	// 两条台账均为已售，成本快照一致。
	admin, _ := store.Users.GetByUsername(context.Background(), "admin")
	// records 保存按订单读取的两条台账。
	records, _ := store.Cards.ListSaleRecordsByOrder(context.Background(), admin.ID, task2.OrderID)
	if len(records) != 2 || records[0].Content != "PAIR-A" || records[1].Content != "PAIR-B" {
		t.Fatalf("台账异常: %+v", records)
	}
	// 库存全部结算后未售条目为空。
	if unsold := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusUnsold); len(unsold) != 0 {
		t.Fatalf("应无未售条目: %+v", unsold)
	}
}

// TestPairedCardDeliveryNotSentReleasesItem 验证密钥文字确定未发送时条目回补未售、台账删除，错误可安全重试。
func TestPairedCardDeliveryNotSentReleasesItem(t *testing.T) {
	// store、cardID、task、cleanup 是隔离夹具。
	store, cardID, task, cleanup := pairedDeliveryFixture(t)
	defer cleanup()
	// sender 的文本发送返回确定未发送错误。
	sender := &libraryImageSender{testSender: &testSender{err: errors.Join(ErrMessageNotSent, errors.New("离线"))}}
	// center 是绑定测试发送器的自动化中心。
	center := New(store, anySenderProvider{sender: sender}, nil)

	// result、err 保存发卡结果。
	result, err := center.actions.sendCardWithProof(context.Background(), task, pairedAction(cardID, 1))
	// 错误必须是确定未发送（可安全重试），且没有已发送凭证。
	if !errors.Is(err, ErrMessageNotSent) || result.sent != 0 || len(result.proof.messages) != 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	// 条目回到未售，台账没有残留。
	admin, _ := store.Users.GetByUsername(context.Background(), "admin")
	// unsold 是回补后应恢复的两条未售条目。
	if unsold := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusUnsold); len(unsold) != 2 {
		t.Fatalf("回补后应有两条未售: %+v", unsold)
	}
	// records 保存本订单的台账，确定未发送后应为空。
	records, _ := store.Cards.ListSaleRecordsByOrder(context.Background(), admin.ID, task.OrderID)
	if len(records) != 0 {
		t.Fatalf("确定未发送不应留台账: %+v", records)
	}
}

// TestPairedCardDeliveryUncertainTextQuarantinesItem 验证密钥文字结果不确定时条目保持 reserved，
// reviewProof 携带已发出的两张照片与可能已投递的密钥文本供人工核对，错误被标记为不确定。
func TestPairedCardDeliveryUncertainTextQuarantinesItem(t *testing.T) {
	// store、cardID、task、cleanup 是隔离夹具。
	store, cardID, task, cleanup := pairedDeliveryFixture(t)
	defer cleanup()
	// sender 的文本发送返回普通错误（结果不确定）。
	sender := &libraryImageSender{testSender: &testSender{err: errors.New("连接中断")}}
	// center 是绑定测试发送器的自动化中心。
	center := New(store, anySenderProvider{sender: sender}, nil)

	// result、err 保存发卡结果。
	result, err := center.actions.sendCardWithProof(context.Background(), task, pairedAction(cardID, 1))
	// 错误必须是不确定动作错误。
	var uncertain *uncertainActionError
	if !errors.As(err, &uncertain) {
		t.Fatalf("应返回不确定错误: %v", err)
	}
	// reviewProof 按发送顺序记录卡面照、小票照与可能已投递的密钥文本。
	if len(result.reviewProof.messages) != 3 ||
		result.reviewProof.messages[0].Kind != "library_image" || result.reviewProof.messages[0].Content != "11" ||
		result.reviewProof.messages[1].Kind != "library_image" || result.reviewProof.messages[1].Content != "22" ||
		result.reviewProof.messages[2].Kind != "text" || result.reviewProof.messages[2].Content != "PAIR-A" {
		t.Fatalf("核对凭证异常: %+v", result.reviewProof)
	}
	// 条目保持 reserved，台账保持 reserved 等待人工核对。
	admin, _ := store.Users.GetByUsername(context.Background(), "admin")
	// reserved 是保持待核对状态的条目集合。
	if reserved := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusReserved); len(reserved) != 1 || reserved[0] != "PAIR-A" {
		t.Fatalf("reserved 条目异常: %+v", reserved)
	}
	// records 保存本订单的台账，应仍为待核对。
	records, _ := store.Cards.ListSaleRecordsByOrder(context.Background(), admin.ID, task.OrderID)
	if len(records) != 1 || records[0].Status != db.SaleStatusReserved {
		t.Fatalf("台账应为待核对: %+v", records)
	}
}

// TestPairedCardDeliveryImageFailures 验证照片发送失败的两类语义：
// 确定未发送（消息未到达买家）时条目回补、运行可安全重试且密钥文字不会重复发出；
// 结果不确定时条目保持 reserved 并携带可能已投递的照片凭证转人工核对。
func TestPairedCardDeliveryImageFailures(t *testing.T) {
	// definite 子用例：卡面照片确定未发送 → 回补库存，无任何消息发出。
	t.Run("卡面照片确定未发送时回补库存", func(t *testing.T) {
		// store、cardID、task、cleanup 是隔离夹具。
		store, cardID, task, cleanup := pairedDeliveryFixture(t)
		defer cleanup()
		// 文本发送正常；图片发送返回确定未发送错误。
		sender := &libraryImageSender{testSender: &testSender{}, err: errors.Join(ErrMessageNotSent, errors.New("图片已删除"))}
		// center 是绑定测试发送器的自动化中心。
		center := New(store, anySenderProvider{sender: sender}, nil)

		// result、err 保存发卡结果。
		result, err := center.actions.sendCardWithProof(context.Background(), task, pairedAction(cardID, 1))
		// 错误必须是确定未发送（可安全重试），且没有已发送凭证。
		if !errors.Is(err, ErrMessageNotSent) || result.sent != 0 || len(result.proof.messages) != 0 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		// 密钥文字不应被发送（照片在前、密钥最后）。
		if len(sender.texts) != 0 {
			t.Fatalf("确定失败后不应发出密钥文字: %+v", sender.texts)
		}
		// admin 是卡密组所有者。
		admin, _ := store.Users.GetByUsername(context.Background(), "admin")
		// unsold 是回补后应保持的两条未售条目。
		if unsold := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusUnsold); len(unsold) != 2 {
			t.Fatalf("回补后应有两条未售: %+v", unsold)
		}
		// records 保存本订单的台账，确定未发送后应为空。
		records, _ := store.Cards.ListSaleRecordsByOrder(context.Background(), admin.ID, task.OrderID)
		if len(records) != 0 {
			t.Fatalf("确定未发送不应留台账: %+v", records)
		}
	})

	// uncertain 子用例：卡面照片结果不确定 → 条目 reserved，凭证含该照片令牌。
	t.Run("卡面照片结果不确定时转人工核对", func(t *testing.T) {
		// store、cardID、task、cleanup 是隔离夹具。
		store, cardID, task, cleanup := pairedDeliveryFixture(t)
		defer cleanup()
		// 图片发送返回普通错误（结果不确定）。
		sender := &libraryImageSender{testSender: &testSender{}, err: errors.New("连接中断")}
		// center 是绑定测试发送器的自动化中心。
		center := New(store, anySenderProvider{sender: sender}, nil)

		// result、err 保存发卡结果。
		result, err := center.actions.sendCardWithProof(context.Background(), task, pairedAction(cardID, 1))
		// 错误必须是不确定动作错误。
		var uncertain *uncertainActionError
		if !errors.As(err, &uncertain) {
			t.Fatalf("应返回不确定错误: %v", err)
		}
		// reviewProof 记录可能已投递的卡面照片令牌；密钥文字未发出。
		if len(result.reviewProof.messages) != 1 || result.reviewProof.messages[0].Kind != "library_image" || result.reviewProof.messages[0].Content != "11" {
			t.Fatalf("核对凭证异常: %+v", result.reviewProof)
		}
		// admin 是卡密组所有者。
		admin, _ := store.Users.GetByUsername(context.Background(), "admin")
		// reserved 是照片不确定后保持待核对的条目集合。
		if reserved := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusReserved); len(reserved) != 1 || reserved[0] != "PAIR-A" {
			t.Fatalf("reserved 条目异常: %+v", reserved)
		}
		// unsold 是未被消费的第二条密钥。
		if unsold := itemStatuses(t, store, admin.ID, cardID, db.PairedStatusUnsold); len(unsold) != 1 || unsold[0] != "PAIR-B" {
			t.Fatalf("未消费条目异常: %+v", unsold)
		}
	})

	// receiptUncertain 子用例：小票照片结果不确定 → 凭证含卡面照与小票照两条消息。
	t.Run("小票照片结果不确定时携带已发凭证", func(t *testing.T) {
		// store、cardID、task、cleanup 是隔离夹具。
		store, cardID, task, cleanup := pairedDeliveryFixture(t)
		defer cleanup()
		// 只对第二张小票照片（主键 22）注入不确定失败。
		sender := &pairedImageSender{
			libraryImageSender: &libraryImageSender{testSender: &testSender{}},
			failImageID:        22,
			failErr:            errors.New("连接中断"),
		}
		// center 是绑定测试发送器的自动化中心。
		center := New(store, anySenderProvider{sender: sender}, nil)

		// result、err 保存发卡结果。
		result, err := center.actions.sendCardWithProof(context.Background(), task, pairedAction(cardID, 1))
		// 错误必须是不确定动作错误。
		var uncertain *uncertainActionError
		if !errors.As(err, &uncertain) {
			t.Fatalf("应返回不确定错误: %v", err)
		}
		// reviewProof 按发送顺序记录已确定的卡面照与可能已投递的小票照。
		if len(result.reviewProof.messages) != 2 ||
			result.reviewProof.messages[0].Kind != "library_image" || result.reviewProof.messages[0].Content != "11" ||
			result.reviewProof.messages[1].Kind != "library_image" || result.reviewProof.messages[1].Content != "22" {
			t.Fatalf("核对凭证异常: %+v", result.reviewProof)
		}
		// 密钥文字未发出（照片失败即中止本条目）。
		if len(sender.texts) != 0 {
			t.Fatalf("照片失败后不应发出密钥文字: %+v", sender.texts)
		}
	})
}

// TestPairedCardDeliveryEmptyStockFails 验证没有未售密钥时发卡返回确定错误，运行转人工提示补货。
func TestPairedCardDeliveryEmptyStockFails(t *testing.T) {
	// ctx 是夹具装配和调用共用的上下文。
	ctx := context.Background()
	// store、cleanup 是隔离测试数据库及其清理函数。
	store, cleanup := newAutomationTestStore(t)
	defer cleanup()
	// admin 是卡密组所有者。
	admin, _ := store.Users.GetByUsername(ctx, "admin")
	// cardID 是空的 paired 卡密组标识。
	cardID, createErr := store.Cards.Create(ctx, &db.CardFull{Name: "空配对组", Type: "paired", UserID: admin.ID, Enabled: true})
	if createErr != nil {
		t.Fatal(createErr)
	}
	// sender 是只记录文本的发送器；空库存不应触发任何发送。
	sender := &libraryImageSender{testSender: &testSender{}}
	// center 是绑定测试发送器的自动化中心。
	center := New(store, anySenderProvider{sender: sender}, nil)

	// result、err 保存发卡结果。
	result, err := center.actions.sendCardWithProof(ctx, Task{AccountID: "cid", OrderID: "empty", ChatID: "c", BuyerID: "b", Quantity: "1"}, pairedAction(cardID, 1))
	// 必须返回库存耗尽错误且没有发送任何消息。
	if !errors.Is(err, db.ErrPairedStockEmpty) || result.sent != 0 || len(sender.order) != 0 {
		t.Fatalf("result=%+v err=%v order=%+v", result, err, sender.order)
	}
}
