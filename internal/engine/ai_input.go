// ai_input.go AI 与 Agent 回复共用的买家输入整理：图片地址提取与图文混合提示语。

package engine

import (
	"strings"

	"xianyu-go/internal/llmclient"
)

// buyerImageURL 返回买家图片消息的公网图片地址；非图片消息或提取不到地址时返回空串。
// AI 回复与 Agent 回复共用，保证两条链路对“是否为图片消息”的判断一致。
func buyerImageURL(m ChatMessage) string {
	if strings.TrimSpace(m.Text) != agentImagePlaceholder {
		return ""
	}
	return extractImageObservationContent(m.Raw)
}

// buyerImageURLs 返回本次回复应交给模型或 Agent 的买家图片公网地址（按时间顺序，最多 replyMergedMaxImages 张）。
// 合并批次使用合并时提取的图片；单条消息退回 buyerImageURL。AI 回复与 Agent 回复共用。
func buyerImageURLs(m ChatMessage) []string {
	if len(m.Parts) > 0 {
		return m.Images
	}
	// imageURL 是买家消息中的图片地址，非图片消息为空。
	if imageURL := buyerImageURL(m); imageURL != "" {
		return []string{imageURL}
	}
	return nil
}

// modelUserInput 返回本轮交给大模型的买家文字与图片：有图片时文字部分不再只是占位符，
// 纯图片消息用统一提示语，图文混合时在文字后追加提示语。没有可用图片时原样返回合并文字。
func modelUserInput(m ChatMessage) (string, []string) {
	// images 是本轮可发送的买家图片地址。
	images := buyerImageURLs(m)
	if len(images) == 0 {
		return m.Text, nil
	}
	if strings.TrimSpace(m.Text) == agentImagePlaceholder {
		return llmclient.ImagePrompt, images
	}
	return m.Text + "\n" + llmclient.ImagePrompt, images
}
