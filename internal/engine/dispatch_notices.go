// dispatch_notices.go 平台通知与交易卡片的识别：判断哪些入站/回显文本是系统提示，
// 不进入聊天回复链，也不触发人工介入判定。

package engine

import (
	"encoding/json"
	"strings"
)

// isNonUserChatNotice 判断闲鱼 IM 中不应进入自动回复的系统提示或交易卡片。
// 典型样本：
//   - contentType=14：“有蚂蚁森林能量可领”“不想宝贝被砍价?设置不砍价回复”“退款成功”
//   - contentType=26：交易卡片，如“我已拍下，待付款”“我发起了退款申请”
//   - contentType=25：确认收货后的评价提醒，如“快给ta一个评价吧～”
//   - 会话开头的占位提示，如“您有一条新的消息~”：它以卖家账号自己的身份回显，
//     不过滤会被人工介入判定当成卖家回复，让 AI 在每个新会话开头白白暂停。
//
// 付款待发货卡片已经在 handleMessage 前半段进入 automation.Center，这里不能再进入聊天回复链。
// isNonUserChatNotice 封装isNon用户聊天Notice业务协调。
func isNonUserChatNotice(m1, m10 map[string]any, reminder string) bool {
	if strings.TrimSuffix(strings.TrimSpace(toString(m10["senderUserId"])), "@goofish") == "1400" {
		return true
	}
	// noticeText 是去除首尾空白与常见波浪号后缀的通知正文，用于识别平台占位提示的各种写法。
	noticeText := strings.TrimRight(strings.TrimSpace(reminder), "~～")
	switch noticeText {
	case "发来一条新消息", "您有一条新的消息", "你有一条新消息":
		return true
	}
	if strings.TrimSpace(reminder) == "快给ta一个评价吧～" || strings.TrimSpace(reminder) == "快给ta一个评价吧~" {
		return true
	}
	if // sessionType 用于本次流程后续判断的会话类型
	sessionType := strings.TrimSpace(toString(m10["sessionType"])); sessionType != "" && sessionType != "1" {
		return true
	}
	// contentType 用于本次流程后续判断的内容类型
	contentType := messageContentType(m1, m10)
	switch contentType {
	case "14":
		return true
	case "25", "26":
		return true
	}
	return false
}

// messageContentType 封装消息内容类型业务协调。
func messageContentType(m1, m10 map[string]any) string {
	if // ext 用于本次流程后续判断的ext
	ext, _ := m10["extJson"].(string); ext != "" {
		// extJSON 用于本次流程后续判断的extJSON
		var extJSON map[string]any
		if json.Unmarshal([]byte(ext), &extJSON) == nil {
			if // v 用于本次流程后续判断的v
			v := toString(extJSON["contentType"]); v != "" {
				return v
			}
		}
	}
	// m6 用于本次流程后续判断的m6
	m6, _ := m1["6"].(map[string]any)
	if m6 == nil {
		return ""
	}
	// m63 用于本次流程后续判断的m63
	m63, _ := m6["3"].(map[string]any)
	if m63 == nil {
		return ""
	}
	if // v 用于本次流程后续判断的v
	v := toString(m63["4"]); v != "" {
		return v
	}
	if // contentJSON 用于本次流程后续判断的内容JSON
	contentJSON, _ := m63["5"].(string); contentJSON != "" {
		// content 用于本次流程后续判断的内容
		var content map[string]any
		if json.Unmarshal([]byte(contentJSON), &content) == nil {
			return toString(content["contentType"])
		}
	}
	return ""
}
