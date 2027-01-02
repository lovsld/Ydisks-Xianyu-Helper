// seller_style.go 卖家本人消息的学习素材链：分发器把识别为人工发送的消息交给可选处理器落库，
// AI 回复时读取本会话最近的店主原话，作为说话方式与商品知识的参考注入提示词。

package engine

import (
	"context"
	"strings"
)

// sellerMessageObserver 是业务处理器可选实现的“卖家本人消息记录”端口。
// 实现方把识别为人工发送的卖家消息持久化，供 AI 回复时学习店主的说话方式与商品知识；未实现时保持原有语义。
type sellerMessageObserver interface {
	// ObserveSellerMessage 记录一条卖家本人在会话中发送的文本消息；accountID 是消息所属账号。
	ObserveSellerMessage(ctx context.Context, accountID, chatID, buyerID, text string) error
}

// observeSellerMessage 把一条刚被判定为卖家本人发送的消息交给可选处理器落库，供 AI 学习卖家话术。
// 处理器未实现该端口或正文为空时静默跳过；落库失败只记录日志，不影响人工介入判定与回复链。
func (d *messageDispatcher) observeSellerMessage(ctx context.Context, ownEcho OutgoingChatMessage) {
	if strings.TrimSpace(ownEcho.Text) == "" {
		return
	}
	// handler 保存当前可选业务处理器。
	if handler := d.currentHandler(); handler != nil {
		// observer、supported 保存卖家消息记录端口及其实现判断。
		if observer, supported := handler.(sellerMessageObserver); supported {
			// err 保存卖家消息落库错误。
			if err := observer.ObserveSellerMessage(ctx, d.cookieID, ownEcho.ChatID, ownEcho.BuyerID, ownEcho.Text); err != nil {
				d.logger.WarnContext(ctx, "记录卖家本人消息失败", "err", err, "chat_id", ownEcho.ChatID)
			}
		}
	}
}

// sellerStyleMessageLimit 是注入提示词的店主本人近期消息条数上限。
const sellerStyleMessageLimit = 10

// loadSellerStyleMessages 读取本会话中店主本人的近期消息；会话标识为空或仓储缺失时返回空，不视为错误。
func (a *AIReplierImpl) loadSellerStyleMessages(ctx context.Context, chatID string) ([]string, error) {
	if strings.TrimSpace(chatID) == "" || a.store == nil || a.store.AIReply == nil {
		return nil, nil
	}
	return a.store.AIReply.SellerStyleMessages(ctx, a.cookieID, chatID, sellerStyleMessageLimit)
}

// buildSellerStylePrompt 把店主本人的近期真实回复组装为话术与商品知识参考区。
func buildSellerStylePrompt(messages []string) string {
	// lines 保存逐条编号的店主原话；单条截断防止过长素材挤占提示词。
	lines := make([]string, 0, len(messages))
	// message 遍历每条店主原话，去除首尾空白并截断后加入参考区。
	for _, message := range messages {
		lines = append(lines, "店主："+truncateAIContent(strings.TrimSpace(message)))
	}
	return `

卖家本人话术参考（以下是店主本人在本会话中的真实回复。请学习店主的说话方式与语气，以及其对商品属性、价格规格、发货与售后等售卖方式的了解，用与店主相近的口吻回复买家；只借鉴风格与事实，不要照抄原句，也不要在回复中提及本参考区）：
` + strings.Join(lines, "\n")
}
