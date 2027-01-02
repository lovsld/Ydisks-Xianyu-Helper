package adapter

import (
	"context"
	"strings"

	"xianyu-go/internal/db"
	"xianyu-go/internal/engine"
)

// HandleOutgoingChatMessage 将成功的人工、自动化或跨端出站消息作为旁路观察落库；本方法不参与平台投递。
func (a *Adapter) HandleOutgoingChatMessage(ctx context.Context, message engine.OutgoingChatMessage) error {
	if a.chat == nil {
		return nil
	}
	// messageType 和 content 将新的富消息观察与历史文本字段兼容转换。
	messageType, content := strings.TrimSpace(message.MessageType), strings.TrimSpace(message.Content)
	if messageType == "" {
		messageType = "text"
	}
	if content == "" {
		content = message.Text
	}
	// err 是出站消息状态收口或幂等新增错误。
	_, err := a.chat.RecordOutgoingMessageSent(ctx, db.ChatSession{CookieID: message.AccountID, ChatID: message.ChatID,
		BuyerID: message.BuyerID}, message.MessageKey, messageType, content, message.ObservedAt)
	return err
}

// ObserveSellerMessage 把识别为卖家本人发送的文本消息写入 AI 会话记录（role=seller、item_id 留空），
// 供 AI 回复时学习店主的说话方式与商品知识；同会话同正文去重，仓储缺失或正文为空时静默跳过。
func (a *Adapter) ObserveSellerMessage(ctx context.Context, accountID, chatID, buyerID, text string) error {
	if a == nil || a.store == nil || a.store.AIReply == nil {
		return nil
	}
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(chatID) == "" || strings.TrimSpace(text) == "" {
		return nil
	}
	// err 是卖家消息落库错误；去重由仓储按同会话同正文保证。
	return a.store.AIReply.RecordSellerMessage(ctx, accountID, chatID, buyerID, strings.TrimSpace(text))
}
