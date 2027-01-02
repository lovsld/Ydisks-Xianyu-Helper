package db

import (
	"context"
	"testing"
)

// TestMultiDB_SellerStyleRecordAndQuery 验证卖家本人消息的记录、同文去重与按时间正序读取。
func TestMultiDB_SellerStyleRecordAndQuery(t *testing.T) {
	// target 表示当前执行回归的数据库方言目标。
	for _, target := range allTestTargets(t) {
		// target 是当前子测试独占的数据库目标副本。
		target := target
		t.Run(target.name, func(t *testing.T) {
			defer target.cleanup()
			// ctx 是当前方言内全部操作共用的测试上下文。
			ctx := context.Background()
			// account 是被测账号。
			account, _ := newOrderContextAccount(t, target, "seller-style")
			// err 保存第一条卖家消息的写入错误。
			if err := target.store.AIReply.RecordSellerMessage(ctx, account, "chat-1", "buyer-1", "在的"); err != nil {
				t.Fatalf("record first: %v", err)
			}
			// err 保存第二条卖家消息的写入错误。
			if err := target.store.AIReply.RecordSellerMessage(ctx, account, "chat-1", "buyer-1", "可以看看阿区礼品卡"); err != nil {
				t.Fatalf("record second: %v", err)
			}
			// err 保存重复正文（平台重复回显）的写入错误；应静默去重。
			if err := target.store.AIReply.RecordSellerMessage(ctx, account, "chat-1", "buyer-1", "在的"); err != nil {
				t.Fatalf("record duplicate: %v", err)
			}
			// messages、err 是读回的卖家消息及错误。
			messages, err := target.store.AIReply.SellerStyleMessages(ctx, account, "chat-1", 10)
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if len(messages) != 2 || messages[0] != "在的" || messages[1] != "可以看看阿区礼品卡" {
				t.Fatalf("应按时间正序返回且去重: %v", messages)
			}
			// other、err 是另一会话的读取结果；会话之间互不串扰。
			other, err := target.store.AIReply.SellerStyleMessages(ctx, account, "chat-2", 10)
			if err != nil || len(other) != 0 {
				t.Fatalf("其他会话应为空: %v err=%v", other, err)
			}
			// history、err 是按商品过滤的 AI 对话历史；卖家素材 item_id 为空，不应混入。
			if err := target.store.AIReply.AddConversation(ctx, account, "chat-1", "buyer-1", "item-1",
				AIConversationMessage{Role: "user", Content: "在吗", Intent: "chat"}); err != nil {
				t.Fatalf("add conversation: %v", err)
			}
			// history、err 是按商品过滤读取的对话历史及错误。
			if history, err := target.store.AIReply.ConversationHistory(ctx, account, "chat-1", "item-1", 10); err != nil || len(history) != 1 {
				t.Fatalf("商品历史不应包含卖家素材: %+v err=%v", history, err)
			}
		})
	}
}
