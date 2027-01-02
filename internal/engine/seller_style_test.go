package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// sellerRecordingHandler 在 recordingHandler 之上记录分发器判定为卖家本人发送的消息正文。
type sellerRecordingHandler struct {
	recordingHandler
	// mu 保护 sellerMessages，断言可与分发 goroutine 并发。
	mu sync.Mutex
	// sellerMessages 按到达顺序保存 ObserveSellerMessage 收到的正文。
	sellerMessages []string
}

// ObserveSellerMessage 记录一条卖家本人消息正文。
func (h *sellerRecordingHandler) ObserveSellerMessage(_ context.Context, _, _, _, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sellerMessages = append(h.sellerMessages, text)
	return nil
}

// recordedSellerMessages 返回已记录的卖家消息正文副本。
func (h *sellerRecordingHandler) recordedSellerMessages() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.sellerMessages...)
}

// selfEchoFrame 构造账号自身普通文本回显的最小协议夹具；text 是通知层正文，messageID 是平台消息 ID。
func selfEchoFrame(text, messageID string) map[string]any {
	return map[string]any{"1": map[string]any{
		"2": "chat-seller-style@goofish",
		"10": map[string]any{
			"reminderContent": text,
			"senderUserId":    "self-seller-style",
			"reminderUrl":     "fleamarket://message_chat?peerUserId=buyer-seller-style",
		},
		"3": map[string]any{"messageId": messageID},
	}}
}

// TestIsNonUserChatNoticeFiltersNewMessagePlaceholder 验证“您有一条新的消息~”占位提示的各种写法都判为系统提示，
// 不再以卖家账号身份触发人工介入暂停。
func TestIsNonUserChatNoticeFiltersNewMessagePlaceholder(t *testing.T) {
	// reminder 遍历占位提示的各种平台写法。
	for _, reminder := range []string{"您有一条新的消息~", "您有一条新的消息～", "您有一条新的消息", "你有一条新消息", " 您有一条新的消息~ "} {
		if !isNonUserChatNotice(map[string]any{}, map[string]any{}, reminder) {
			t.Errorf("占位提示 %q 应判为系统提示", reminder)
		}
	}
	if isNonUserChatNotice(map[string]any{}, map[string]any{}, "可以看看阿区礼品卡") {
		t.Error("卖家真实回复不应被判为系统提示")
	}
}

// TestExtractOwnWebSocketEchoSkipsPlaceholderNotice 验证占位提示不会作为自身回显进入出站观察链。
func TestExtractOwnWebSocketEchoSkipsPlaceholderNotice(t *testing.T) {
	// echo 是占位提示回显的解析结果。
	if echo := extractOwnWebSocketEcho(selfEchoFrame("您有一条新的消息~", "m-placeholder"), "acc", "unb=self-seller-style"); echo != nil {
		t.Errorf("占位提示不应成为自身回显: %+v", echo)
	}
	// echo 是真实卖家回复回显的解析结果。
	echo := extractOwnWebSocketEcho(selfEchoFrame("可以看看阿区礼品卡", "m-real"), "acc", "unb=self-seller-style")
	if echo == nil || echo.Text != "可以看看阿区礼品卡" {
		t.Fatalf("真实卖家回复应解析为自身回显: %+v", echo)
	}
}

// TestDispatcherPlaceholderDoesNotPauseButSellerEchoPausesAndRecords 验证完整分发链：
// 占位提示既不停止自动回复也不记录素材；真正的卖家回复进入暂停窗口并把原话交给处理器。
func TestDispatcherPlaceholderDoesNotPauseButSellerEchoPausesAndRecords(t *testing.T) {
	// tracker 是账号级人工介入跟踪器。
	tracker := newManualTakeoverTracker()
	// handler 是记录卖家消息的测试处理器。
	handler := &sellerRecordingHandler{}
	// dispatcher 是带人工介入判定的消息分发器。
	dispatcher := newMessageDispatcher(messageDispatcherConfig{
		CookieID:       "seller-style-account",
		CurrentCookie:  func() string { return "unb=self-seller-style" },
		CurrentHandler: func() Handler { return handler },
		ManualTakeover: tracker,
	})
	// dispatcher.handleMessageContext 处理占位提示回显。
	dispatcher.handleMessageContext(context.Background(), selfEchoFrame("您有一条新的消息~", "m-placeholder"))
	if tracker.isPaused("chat-seller-style", 10*time.Minute) {
		t.Error("占位提示不应触发人工介入暂停")
	}
	// got 是占位提示之后记录的卖家素材。
	if got := handler.recordedSellerMessages(); len(got) != 0 {
		t.Errorf("占位提示不应记录卖家素材: %v", got)
	}
	// dispatcher.handleMessageContext 处理真实卖家回复回显。
	dispatcher.handleMessageContext(context.Background(), selfEchoFrame("可以看看阿区礼品卡", "m-real"))
	if !tracker.isPaused("chat-seller-style", 10*time.Minute) {
		t.Error("卖家真实回复应触发人工介入暂停")
	}
	// got 是真实卖家回复之后记录的卖家素材。
	if got := handler.recordedSellerMessages(); len(got) != 1 || got[0] != "可以看看阿区礼品卡" {
		t.Errorf("卖家真实回复应记录为学习素材: %v", got)
	}
}

// sellerStyleSendHandler 在出站观察处理器之上记录卖家消息记录端口收到的正文。
type sellerStyleSendHandler struct {
	outgoingObserverHandler
	// mu 保护 sellerTexts，断言可与发送链并发。
	mu sync.Mutex
	// sellerTexts 按到达顺序保存 ObserveSellerMessage 收到的正文。
	sellerTexts []string
}

// ObserveSellerMessage 记录一条卖家本人消息正文。
func (h *sellerStyleSendHandler) ObserveSellerMessage(_ context.Context, _, _, _, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sellerTexts = append(h.sellerTexts, text)
	return nil
}

// TestManualWebSendRecordsSellerStyle 验证网页人工发送成功后把店主原话交给学习素材端口，
// 自动回复链的发送不重复记录。
func TestManualWebSendRecordsSellerStyle(t *testing.T) {
	// handler 是记录卖家消息的测试处理器。
	handler := &sellerStyleSendHandler{}
	// account 是绑定测试处理器的账号运行时。
	account := New(Config{CookieID: "account-web", CookieStr: "unb=me-web", Handler: handler})
	// conn 是接收发送的假连接。
	conn := &fakeWSConn{}
	account.mu.Lock()
	account.conn = conn
	account.mu.Unlock()
	// err 是网页人工发送的错误。
	if err := account.SendText(context.Background(), "chat-web", "buyer-web", "亲，在的"); err != nil {
		t.Fatal(err)
	}
	if len(handler.sellerTexts) != 1 || handler.sellerTexts[0] != "亲，在的" {
		t.Fatalf("网页人工发送应记录卖家原话: %v", handler.sellerTexts)
	}
	// err 是自动回复链发送的错误。
	if err := account.SendText(WithAutomaticReply(context.Background()), "chat-web", "buyer-web", "稍等哈"); err != nil {
		t.Fatal(err)
	}
	if len(handler.sellerTexts) != 1 {
		t.Fatalf("自动回复链不应记录卖家素材: %v", handler.sellerTexts)
	}
}

// TestBuildSellerStylePrompt 验证话术参考区包含全部店主原话与使用边界说明。
func TestBuildSellerStylePrompt(t *testing.T) {
	// prompt 是组装后的参考区文本。
	prompt := buildSellerStylePrompt([]string{"在的", "  可以看看阿区礼品卡  "})
	if !strings.Contains(prompt, "卖家本人话术参考") {
		t.Error("参考区应带标题说明")
	}
	if !strings.Contains(prompt, "店主：在的") || !strings.Contains(prompt, "店主：可以看看阿区礼品卡") {
		t.Errorf("参考区应逐条包含去除首尾空白后的店主原话: %q", prompt)
	}
	if !strings.Contains(prompt, "不要照抄原句") {
		t.Error("参考区应说明只借鉴风格、不照抄原句")
	}
}
