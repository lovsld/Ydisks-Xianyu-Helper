package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"xianyu-go/internal/db"
	"xianyu-go/internal/money"
	"xianyu-go/internal/xianyu/mtop"
)

// adjustOrderPrice 把买家已拍下未付款订单的价格修改为动作配置的目标价格。
// 成功返回 1 作为外部结果数量，供运行统计与结果通知使用。
func (e *automationActionExecutor) adjustOrderPrice(ctx context.Context, task Task, action db.AutomationAction) (int, error) {
	if task.OrderID == "" {
		return 0, fmt.Errorf("%w: 订单改价缺少订单ID", errActionNotPerformed)
	}
	// priceCents 是目标价格的整数分表示；parseErr 表示动作配置缺失或金额格式非法。
	priceCents, parseErr := adjustPriceCentsFromConfig(action.ConfigJSON)
	if parseErr != nil {
		return 0, fmt.Errorf("%w: %v", errActionNotPerformed, parseErr)
	}
	// adjustErr 表示包含暂时性平台繁忙重试后的最终改价结果。
	if adjustErr := e.adjustOrderPriceWithRetry(ctx, task, priceCents); adjustErr != nil {
		return 0, adjustErr
	}
	return 1, nil
}

// adjustOrderPriceWithRetry 为规则改价和 AI 报价共用平台暂忙重试；不可确认的传输结果和终态业务拒绝不得自动重放。
func (e *automationActionExecutor) adjustOrderPriceWithRetry(ctx context.Context, task Task, priceCents int64) error {
	// attempt 是当前已发送的改价请求次数，最多执行预设次数以避免无限占用自动化工作线程。
	for attempt := 1; attempt <= adjustPriceTransientRetryLimit; attempt++ {
		// attemptErr 是本次请求、凭证恢复和 Cookie 条件写回后的最终结果。
		attemptErr := e.adjustOrderPriceAttempt(ctx, task, priceCents, true)
		if attemptErr == nil {
			return nil
		}
		// uncertain 表示请求可能已被平台执行，重复提交会造成价格状态无法判定，必须交由人工核对。
		var uncertain *uncertainActionError
		if errors.As(attemptErr, &uncertain) || !isAdjustPriceTransientBusy(attemptErr) || attempt == adjustPriceTransientRetryLimit {
			return attemptErr
		}
		e.logger.Info("订单改价暂时不可用，稍后重试", "account", task.AccountID, "order_id", task.OrderID, "attempt", attempt, "limit", adjustPriceTransientRetryLimit)
		// retryTimer 控制下一次平台请求的最小间隔，并在上下文取消时立即释放本次自动化任务。
		retryTimer := time.NewTimer(adjustPriceTransientRetryGap)
		select {
		case <-ctx.Done():
			if !retryTimer.Stop() {
				select {
				case <-retryTimer.C:
				default:
				}
			}
			return fmt.Errorf("%w: 订单改价重试等待被取消: %v", errActionNotPerformed, ctx.Err())
		case <-retryTimer.C:
		}
	}
	return fmt.Errorf("%w: 订单改价重试次数耗尽", errActionNotPerformed)
}

// isAdjustPriceTransientBusy 判断平台是否明确返回订单状态尚未同步完成的暂时性改价失败。
func isAdjustPriceTransientBusy(err error) bool {
	if err == nil {
		return false
	}
	// message 是不含凭证明文的远端业务错误文本，只匹配已验证的暂时性返回而不重试订单关闭等终态错误。
	message := err.Error()
	return strings.Contains(message, "CANNOT_MODIFY_FEE") || strings.Contains(message, "稍后重试") || strings.Contains(message, "稍后再试")
}

// adjustOrderPriceAttempt 使用凭证快照调用订单改价，并以指纹条件写回响应 Cookie；仅 Session 失效时最多执行一次账号恢复后重试。
func (e *automationActionExecutor) adjustOrderPriceAttempt(ctx context.Context, task Task, priceCents int64, allowCredentialRecovery bool) error {
	// session 固定本次 MTOP 请求的最小凭证视图，外部调用期间不持有账号凭证锁。
	session, err := e.openShipmentConsignSession(ctx, task.AccountID)
	if err != nil {
		return err
	}
	// succeeded、returns、updatedCookie、callErr 分别是改价的业务成功标记、业务返回、扁平 Cookie 更新和调用错误。
	succeeded, returns, updatedCookie, callErr := e.mtop().AdjustOrderPriceContext(session.requestContext, session.cookieStr, task.OrderID, priceCents)
	// result 归并 MTOP 远端结果，Cookie 写回随后独立处理。
	result := shipmentConsignResult{succeeded: succeeded, returns: returns, updatedCookie: updatedCookie, callErr: callErr}
	// cookiePersistence 收集响应 Cookie 的条件写回结果，并在锁外同步在线运行时。
	cookiePersistence := e.persistShipmentConsignCookies(ctx, task.AccountID, session, result)
	// persistenceErrs 收集本地 Cookie 写回失败；改价结果本身不依赖本地事实写入。
	persistenceErrs := cookiePersistence.errors
	// sessionErr 将请求层错误和远端业务失败统一为凭证状态判断输入。
	sessionErr := result.callErr
	if sessionErr == nil && !result.succeeded {
		sessionErr = errors.New(strings.Join(result.returns, "; "))
	}
	if mtop.IsSessionExpiredErr(sessionErr) {
		// credentialLabel 标识唯一允许调用账号恢复器的 Session 失效；Token 已由 MTOP 内部处理。
		credentialLabel := "Session"
		if len(persistenceErrs) > 0 {
			return errors.Join(fmt.Errorf("订单改价 %s 已失效: %w", credentialLabel, sessionErr), errors.Join(persistenceErrs...))
		}
		// recoverer 是当前生效的凭证恢复器快照，避免一次判断期间被替换两次。
		recoverer := e.recoverer()
		if allowCredentialRecovery && recoverer != nil && recoverer.RecoverExpiredCredential(ctx, task.AccountID) {
			e.logger.Info("订单改价凭证恢复成功，重新执行改价", "account", task.AccountID, "order_id", task.OrderID)
			return e.adjustOrderPriceAttempt(ctx, task, priceCents, false)
		}
		if !allowCredentialRecovery {
			return fmt.Errorf("%w: 订单改价在凭证恢复后仍返回 %s 失效: %v", errActionNotPerformed, credentialLabel, sessionErr)
		}
		return fmt.Errorf("%w: 订单改价 %s 已失效且凭证恢复失败: %v", errActionNotPerformed, credentialLabel, sessionErr)
	}
	if result.callErr != nil {
		// errorKind、hasErrorKind 保存 MTOP 错误分类；明确业务拒绝终止重试，平台系统错误保留为可恢复失败。
		errorKind, hasErrorKind := mtop.MTopErrorKindOf(result.callErr)
		if hasErrorKind && errorKind == mtop.MTopErrorBusiness {
			// failure 标记平台已经明确拒绝的改价，防止零成功动作被通用恢复队列再次提交。
			failure := noRetryAction(result.callErr)
			if len(persistenceErrs) > 0 {
				return errors.Join(failure, errors.Join(persistenceErrs...))
			}
			return failure
		}
		if hasErrorKind && errorKind == mtop.MTopErrorSystem {
			if len(persistenceErrs) > 0 {
				return errors.Join(result.callErr, errors.Join(persistenceErrs...))
			}
			return result.callErr
		}
		if len(persistenceErrs) > 0 {
			result.callErr = errors.Join(result.callErr, errors.Join(persistenceErrs...))
		}
		return uncertainAction(result.callErr)
	}
	if !result.succeeded {
		// failure 是远端拒绝改价的业务错误，例如订单已付款或已关闭；平台已明确未执行时禁止运行级自动重放。
		failure := noRetryAction(fmt.Errorf("订单改价失败: %s", strings.Join(result.returns, "; ")))
		if len(persistenceErrs) > 0 {
			return errors.Join(failure, errors.Join(persistenceErrs...))
		}
		return failure
	}
	if len(persistenceErrs) > 0 {
		// 平台已明确返回改价成功，响应 Cookie 未写回只影响本地凭证，不改变已完成的改价；
		// 判为结果未知会让运行进入人工核对，却无任何订单侧风险。
		e.logger.Warn("订单改价已成功，但响应 Cookie 未写回，按成功处理", "account", task.AccountID, "order_id", task.OrderID, "err", errors.Join(persistenceErrs...))
	}
	// 改价成功后写回本地订单金额与改价标记：付款后自动发货门禁读取标记，把改价订单转为人工发货。
	// 标记写回失败只告警，不改变已完成的平台改价结果。
	e.markOrderPriceAdjusted(ctx, task, priceCents)
	return nil
}

// markOrderPriceAdjusted 把改价事实写回本地订单：金额改为平台确认的目标价，并置位改价标记。
// ctx 控制数据库写入；写回失败只记录告警，绝不影响调用方已成功的改价结果。
func (e *automationActionExecutor) markOrderPriceAdjusted(ctx context.Context, task Task, priceCents int64) {
	// adjusted 是订单改价标记，恒为 true。
	adjusted := true
	// amount 是改价后的本地金额文本，单位为元、固定两位小数。
	amount := fmt.Sprintf("%d.%02d", priceCents/100, priceCents%100)
	// markErr 保存改价标记与金额写回本地订单的错误；失败只告警，不改变已成功的平台改价。
	markErr := e.store.Orders.Upsert(ctx, task.OrderID, db.OrderUpsertOpts{
		CookieID: task.AccountID, Amount: amount, PriceAdjusted: &adjusted,
	})
	if markErr != nil {
		e.logger.Warn("订单改价成功但本地金额与改价标记写回失败", "account", task.AccountID, "order_id", task.OrderID, "err", markErr)
	}
}

// adjustPriceCentsFromConfig 从动作配置解析目标价格并转换为整数分。
// 金额使用十进制字符串解析，最多两位小数，禁止浮点运算引入误差。
func adjustPriceCentsFromConfig(configJSON string) (int64, error) {
	// cfg 保存改价动作的目标价格配置；target_price 以元为单位的字符串。
	var cfg struct {
		TargetPrice string `json:"target_price"`
	}
	if // err 是动作配置 JSON 的解析错误。
	err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return 0, fmt.Errorf("解析改价动作配置: %w", err)
	}
	return parseYuanToCents(cfg.TargetPrice)
}

// parseYuanToCents 把以元为单位的十进制金额文本转换为整数分。
// 允许 0.01 到 1000000 元、至多两位小数；非法格式返回错误。
func parseYuanToCents(raw string) (int64, error) {
	// cents 是统一金额解析器返回的整数分结果。
	cents, parseErr := money.ParseYuanToCents(raw)
	if parseErr != nil {
		return 0, fmt.Errorf("目标价格格式非法: %q", raw)
	}
	if cents <= 0 || cents > 100000000 {
		return 0, fmt.Errorf("目标价格必须在 0.01 到 1000000 元之间: %q", raw)
	}
	return cents, nil
}
