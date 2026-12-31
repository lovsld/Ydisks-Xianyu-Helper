package automation

import (
	"context"
	"errors"
	"fmt"

	"xianyu-go/internal/db"
)

// settleNonActionTriggers 收口不产生发货动作的触发器与付款发货门禁：买家确认收货和卖家改价只更新本地订单事实，
// 付款事件在账号自动发货开启时核对订单改价标记，已改价订单不再自动发货并通知用户人工发货。
// executed 与 handleTask 的返回值语义一致（是否真正取得执行权）；stopped 为 true 表示本次事件已收口，调用方必须停止执行规则；
// err 非空表示门禁核对失败，调用方应延期重试而不是放行。
func (c *Center) settleNonActionTriggers(ctx context.Context, task Task) (executed bool, stopped bool, err error) {
	if task.TriggerType == TriggerOrderCompleted {
		// 买家确认收货事件只更新本地订单完成事实，自动评价由账号任务扫描该事实后独立执行。
		return true, true, nil
	}
	if task.TriggerType == TriggerPriceModified {
		// 卖家改价事件只更新本地订单改价事实（由 facts.record 写入）；付款后自动发货门禁读取该事实决定转人工发货。
		c.logger.Info("订单改价事实已记录，付款后不再自动发货", "account", task.AccountID, "order_id", task.OrderID)
		return true, true, nil
	}
	// 携带运行 ID 的续跑或延期重放任务不在此拦截：改价原因交给运行协调器的 blockedReason 分支取消或转人工核对，
	// 避免已建运行被门禁反复跳过而耗尽恢复次数。
	if task.TriggerType != TriggerOrderPaid || task.ForceConfirmShipment || taskAutomationRunID(task) != 0 {
		return false, false, nil
	}
	// autoDelivery、autoDeliveryErr 分别保存账号自动发货总开关（auto_confirm）和读取错误。
	autoDelivery, autoDeliveryErr := c.autoDeliveryEnabled(ctx, task.AccountID)
	if autoDeliveryErr != nil {
		return false, true, autoDeliveryErr
	}
	if !autoDelivery {
		c.logger.Info("账号未开启自动发货，跳过付款自动发货", "account", task.AccountID, "order_id", task.OrderID)
		c.audit.skipped(ctx, task, "账号未开启自动发货")
		return false, true, nil
	}
	// 改价门禁：订单在付款前被改过价时不再自动发货，改为通知用户人工发货；人工完整发货不受此门禁影响。
	blocked, blockErr := c.paidPriceAdjustedBlocked(ctx, task)
	if blockErr != nil {
		return false, true, blockErr
	}
	return false, blocked, nil
}

// paidPriceAdjustedBlocked 核对付款发货订单是否已被改价：改价订单不再自动发货，记录跳过审计并通知用户人工发货。
// blocked 为 true 表示本次付款事件已被门禁拦截，调用方必须停止执行规则；blockErr 表示订单读取失败，调用方应延期重试而不是放行。
func (c *Center) paidPriceAdjustedBlocked(ctx context.Context, task Task) (blocked bool, blockErr error) {
	if task.OrderID == "" {
		return false, nil
	}
	// order、orderErr 保存门禁核对用的最新本地订单事实。
	order, orderErr := c.store.Orders.Get(ctx, task.OrderID)
	if orderErr != nil && !errors.Is(orderErr, db.ErrNotFound) {
		return false, fmt.Errorf("核对付款发货改价门禁: %w", orderErr)
	}
	if orderErr != nil || order == nil || !order.PriceAdjusted {
		return false, nil
	}
	c.logger.Info("订单经过改价，跳过付款自动发货，等待人工发货", "account", task.AccountID, "order_id", task.OrderID)
	c.audit.skipped(ctx, task, "订单经过改价，付款后不自动发货，需人工发货")
	// notifyCtx 保证人工处理通知在原始请求取消后仍有独立的短时入队预算。
	notifyCtx, notifyCancel := newAutomationRunCompensationContext(ctx)
	c.notifications.notifyManualIntervention(notifyCtx, task, "改价订单人工发货", "订单经过改价，买家付款后不再自动发货，请人工发货", priceAdjustedManualInterventionKey(task))
	notifyCancel()
	return true, nil
}

// priceAdjustedManualInterventionKey 返回同一账号、订单的改价人工发货通知幂等键；重复付款事件不会制造重复告警。
func priceAdjustedManualInterventionKey(task Task) string {
	return fmt.Sprintf("manual-intervention:price-adjusted:%s:%s", task.AccountID, task.OrderID)
}
