package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// 卡密+照片组（paired 类型）的库存条目状态：条目行本身就是库存，扣减与回补都通过状态迁移完成，
// 已发出的历史仍由 card_sale_records 台账独立保存，卡密组删除后台账可读。
const (
	// PairedStatusUnsold 表示密钥尚未被自动发货消费，仍可编辑图片或删除。
	PairedStatusUnsold = "unsold"
	// PairedStatusReserved 表示密钥已扣减但买家是否收齐尚未确认，对应一条 reserved 台账。
	PairedStatusReserved = "reserved"
	// PairedStatusSold 表示密钥及其照片已确认发给买家，对应台账已转为 sold。
	PairedStatusSold = "sold"
)

// ErrPairedCodeDuplicate 表示同一卡密组内已存在相同密钥（无论是否已售出），拒绝重复录入以避免同码二次发货。
var ErrPairedCodeDuplicate = errors.New("该密钥已存在于本卡密组，请勿重复录入")

// ErrPairedNotType 表示操作目标不是卡密+照片（paired）类型卡密组。
var ErrPairedNotType = errors.New("只有卡密+照片类型支持该操作")

// ErrPairedItemLocked 表示库存条目已发出或待核对，不允许再编辑图片或删除。
var ErrPairedItemLocked = errors.New("该密钥已发出或待核对，不能修改或删除")

// ErrPairedStockEmpty 表示卡密组没有未售密钥；自动发货遇到该错误按确定失败转人工，不会重复取卡。
var ErrPairedStockEmpty = errors.New("卡密+照片组没有未售密钥，请补货或停用规则")

// PairedItem 是卡密+照片组的一条库存条目：密钥文本加卡面照片、小票照片两张资源库图片。
// 图片只保存资源库图片主键，发货时由执行器按 密钥文字 → 卡面照片 → 小票照片 顺序发送。
type PairedItem struct {
	// ID 是库存条目主键。
	ID int64
	// UserID 是卡密组所有者；所有查询和写入都必须按它隔离，防止跨用户读取或扣减。
	UserID int64
	// CardID 是所属卡密组标识。
	CardID int64
	// Code 是实际发给买家的密钥文本，录入时已去除首尾空白且非空。
	Code string
	// KeyImageID 是卡面照片的资源库图片主键，业务规则要求必填（大于 0）。
	KeyImageID int64
	// ReceiptImageID 是小票照片的资源库图片主键，0 表示未配置小票照片。
	ReceiptImageID int64
	// Status 取 PairedStatusUnsold、PairedStatusReserved 或 PairedStatusSold 之一。
	Status string
	// SaleRecordID 是扣减时写入的 card_sale_records 台账主键；未售时为 0。
	SaleRecordID int64
	// CreatedAt 是录入时间（Unix 秒）；SoldAt 是确认发出时间（Unix 秒），未确认售出时为 0。
	CreatedAt int64
	SoldAt    int64
}

// pairedItemColumns 是读取库存条目时统一使用的列顺序，必须与 scanPairedItem 保持一致。
const pairedItemColumns = `id,user_id,card_id,code,key_image_id,receipt_image_id,status,sale_record_id,created_at,sold_at`

// scanPairedItem 按 pairedItemColumns 的顺序解析一行库存条目；scan 是 Rows.Scan 或 Row.Scan。
func scanPairedItem(scan func(dest ...any) error) (PairedItem, error) {
	// item 保存解析出的库存条目。
	var item PairedItem
	// scanErr 保存行解析错误。
	scanErr := scan(&item.ID, &item.UserID, &item.CardID, &item.Code, &item.KeyImageID, &item.ReceiptImageID,
		&item.Status, &item.SaleRecordID, &item.CreatedAt, &item.SoldAt)
	return item, scanErr
}

// ListPairedItems 按状态过滤读取卡密组的库存条目，按 id 升序（录入顺序）；userID 与 cardID 都必须匹配。
// status 为空时返回全部状态，否则必须是三种状态之一。
func (c *Cards) ListPairedItems(ctx context.Context, userID, cardID int64, status string) ([]PairedItem, error) {
	// clauses、args 依次保存过滤片段和对应参数，值一律走占位符。
	clauses := []string{"user_id=?", "card_id=?"}
	// args 保存与 clauses 一一对应的占位符参数。
	args := []any{userID, cardID}
	if status != "" {
		clauses = append(clauses, "status=?")
		args = append(args, status)
	}
	// rows、queryErr 保存查询结果集及错误。
	rows, queryErr := c.DB.QueryContext(ctx,
		`SELECT `+pairedItemColumns+` FROM card_paired_items WHERE `+strings.Join(clauses, " AND ")+` ORDER BY id`, args...)
	if queryErr != nil {
		return nil, queryErr
	}
	defer rows.Close()
	// out 保存解析后的条目列表。
	var out []PairedItem
	for rows.Next() {
		// item、scanErr 保存当前行解析出的条目及解析错误。
		item, scanErr := scanPairedItem(rows.Scan)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AddPairedItem 校验卡密组归属和类型后录入一条未售密钥，返回新条目主键。
// code 去除首尾空白后不能为空；同组内已存在相同密钥（任何状态）时返回 ErrPairedCodeDuplicate。
func (c *Cards) AddPairedItem(ctx context.Context, userID, cardID int64, code string, keyImageID, receiptImageID int64) (int64, error) {
	// normalized 是去除首尾空白后的密钥文本。
	normalized := trimPairedCode(code)
	if normalized == "" {
		return 0, errors.New("密钥内容不能为空")
	}
	// tx、beginErr 保存归属校验、去重与录入共用的事务及开启错误。
	tx, beginErr := c.DB.BeginTx(ctx, nil)
	if beginErr != nil {
		return 0, beginErr
	}
	defer func() { _ = tx.Rollback() }()
	// cardType 保存卡密组当前类型快照；无行或所有者不符时映射为 ErrNotFound。
	var cardType string
	// scanErr 保存读取卡密组的错误。
	if scanErr := tx.QueryRowContext(ctx, `SELECT type FROM cards WHERE id=? AND user_id=?`, cardID, userID).Scan(&cardType); scanErr != nil {
		if errors.Is(scanErr, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, scanErr
	}
	if cardType != "paired" {
		return 0, ErrPairedNotType
	}
	// duplicate 保存同组内已存在相同密钥的条数；重复录入会导致同码二次发货，必须拒绝。
	var duplicate int64
	// dupErr 保存去重查询错误。
	if dupErr := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM card_paired_items WHERE card_id=? AND code=?`, cardID, normalized).Scan(&duplicate); dupErr != nil {
		return 0, dupErr
	}
	if duplicate > 0 {
		return 0, ErrPairedCodeDuplicate
	}
	// id、insertErr 保存新条目主键及写入错误。
	id, insertErr := insertReturningID(ctx, tx, c.Dialect,
		`INSERT INTO card_paired_items (user_id,card_id,code,key_image_id,receipt_image_id,status,sale_record_id,created_at,sold_at)
		 VALUES (?,?,?,?,?,?,?,?,?)`,
		userID, cardID, normalized, keyImageID, receiptImageID, PairedStatusUnsold, 0, time.Now().UTC().Unix(), 0)
	if insertErr != nil {
		return 0, insertErr
	}
	// commitErr 保存事务提交错误。
	if commitErr := tx.Commit(); commitErr != nil {
		return 0, commitErr
	}
	return id, nil
}

// UpdatePairedItem 替换一条未售密钥的卡面照片与小票照片；条目不存在或已发出时返回 ErrPairedItemLocked。
// 两个图片主键的归属校验由适配器层完成，本方法只维护库存状态。
func (c *Cards) UpdatePairedItem(ctx context.Context, userID, cardID, itemID int64, keyImageID, receiptImageID int64) error {
	// res、execErr 保存带未售状态守卫的更新结果。
	res, execErr := c.DB.ExecContext(ctx,
		`UPDATE card_paired_items SET key_image_id=?,receipt_image_id=? WHERE id=? AND user_id=? AND card_id=? AND status=?`,
		keyImageID, receiptImageID, itemID, userID, cardID, PairedStatusUnsold)
	if execErr != nil {
		return execErr
	}
	// affected、affectedErr 保存守卫更新命中行数；未命中说明条目不存在或已发出。
	affected, affectedErr := res.RowsAffected()
	if affectedErr != nil {
		return affectedErr
	}
	if affected != 1 {
		return ErrPairedItemLocked
	}
	return nil
}

// DeletePairedItem 删除一条未售密钥；条目不存在或已发出时返回 ErrPairedItemLocked，不影响售出台账。
func (c *Cards) DeletePairedItem(ctx context.Context, userID, cardID, itemID int64) error {
	// res、execErr 保存带未售状态守卫的删除结果。
	res, execErr := c.DB.ExecContext(ctx,
		`DELETE FROM card_paired_items WHERE id=? AND user_id=? AND card_id=? AND status=?`,
		itemID, userID, cardID, PairedStatusUnsold)
	if execErr != nil {
		return execErr
	}
	// affected、affectedErr 保存守卫删除命中行数；未命中说明条目不存在或已发出。
	affected, affectedErr := res.RowsAffected()
	if affectedErr != nil {
		return affectedErr
	}
	if affected != 1 {
		return ErrPairedItemLocked
	}
	return nil
}

// DeletePairedItemsForCard 删除卡密组的全部库存条目；卡密组删除时调用，已售出台账不受影响。
func (c *Cards) DeletePairedItemsForCard(ctx context.Context, cardID int64) error {
	// _, err 丢弃删除行数，只保留数据库错误。
	_, err := c.DB.ExecContext(ctx, `DELETE FROM card_paired_items WHERE card_id=?`, cardID)
	return err
}

// ReservePairedItem 原子扣减卡密+照片组的第一条未售密钥（按录入顺序），并在同一事务中写入 reserved 台账、
// 回填条目与台账的关联。meta 是订单上下文；返回扣出的条目和台账记录标识。
// 发送确定失败时必须调用 ReleasePairedItem 回补，台账确认售出时条目同步转为 sold；结果不确定时保持 reserved 由人工核对。
// 并发追加或消费造成的状态冲突最多重试 20 次。
func (c *Cards) ReservePairedItem(ctx context.Context, cardID int64, meta CardSaleMeta) (PairedItem, int64, error) {
	for /* attempts 是并发冲突重试次数 */ attempts := 0; attempts < 20; attempts++ {
		// item、recordID、retry、err 分别是扣出的条目、台账标识、是否因并发冲突需重试以及错误。
		item, recordID, retry, err := c.tryReservePairedItem(ctx, cardID, meta)
		if err != nil || !retry {
			return item, recordID, err
		}
	}
	return PairedItem{}, 0, errors.New("卡密+照片库存并发修改过于频繁，请稍后重试")
}

// tryReservePairedItem 执行一次事务内的扣库存加记账；retry 为 true 表示条目已被并发消费，调用方应重试。
func (c *Cards) tryReservePairedItem(ctx context.Context, cardID int64, meta CardSaleMeta) (item PairedItem, recordID int64, retry bool, err error) {
	// tx、beginErr 保存扣库存与记账共用的事务及开启错误。
	tx, beginErr := c.DB.BeginTx(ctx, nil)
	if beginErr != nil {
		return PairedItem{}, 0, false, beginErr
	}
	defer func() { _ = tx.Rollback() }()
	// name、cardType 保存台账需要的卡密组名称与类型快照。
	var name, cardType string
	// userID、costCents 保存卡密组所有者（台账按所有者隔离）与当前单位成本快照（分）。
	var userID, costCents int64
	// scanErr 保存读取卡密组快照或库存条目的错误，无行时分别映射为 ErrNotFound 与 ErrPairedStockEmpty。
	var scanErr error
	if scanErr = tx.QueryRowContext(ctx, `SELECT name,type,user_id,unit_cost_cents FROM cards WHERE id=?`, cardID).Scan(&name, &cardType, &userID, &costCents); scanErr != nil {
		if errors.Is(scanErr, sql.ErrNoRows) {
			return PairedItem{}, 0, false, ErrNotFound
		}
		return PairedItem{}, 0, false, scanErr
	}
	if cardType != "paired" {
		return PairedItem{}, 0, false, ErrPairedNotType
	}
	// item 是当前录入顺序下第一条未售密钥。
	item, scanErr = scanPairedItem(tx.QueryRowContext(ctx,
		`SELECT `+pairedItemColumns+` FROM card_paired_items WHERE card_id=? AND user_id=? AND status=? ORDER BY id LIMIT 1`,
		cardID, userID, PairedStatusUnsold).Scan)
	if scanErr != nil {
		if errors.Is(scanErr, sql.ErrNoRows) {
			return PairedItem{}, 0, false, ErrPairedStockEmpty
		}
		return PairedItem{}, 0, false, scanErr
	}
	// id、insertErr 保存 reserved 台账主键及写入错误；失败时整个事务回滚，库存不被扣减。
	id, insertErr := insertReturningID(ctx, tx, c.Dialect,
		`INSERT INTO card_sale_records (user_id,card_id,card_name,card_type,content,status,run_id,cookie_id,order_id,item_id,buyer_id,created_at,sold_at,cost_cents,source)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		userID, cardID, name, cardType, item.Code, SaleStatusReserved,
		meta.RunID, meta.CookieID, meta.OrderID, meta.ItemID, meta.BuyerID,
		time.Now().UTC().Unix(), 0, costCents, SaleSourceAuto)
	if insertErr != nil {
		return PairedItem{}, 0, false, insertErr
	}
	// res、casErr 保存带未售状态守卫的条目扣减结果。
	res, casErr := tx.ExecContext(ctx,
		`UPDATE card_paired_items SET status=?,sale_record_id=? WHERE id=? AND status=?`,
		PairedStatusReserved, id, item.ID, PairedStatusUnsold)
	if casErr != nil {
		return PairedItem{}, 0, false, casErr
	}
	// affected、affectedErr 保存守卫更新命中行数及读取错误；未命中说明条目已被并发消费，回滚后重试。
	affected, affectedErr := res.RowsAffected()
	if affectedErr != nil {
		return PairedItem{}, 0, false, affectedErr
	}
	if affected != 1 {
		return PairedItem{}, 0, true, nil
	}
	// commitErr 保存事务提交错误，提交失败时库存与台账一并回滚。
	if commitErr := tx.Commit(); commitErr != nil {
		return PairedItem{}, 0, false, commitErr
	}
	// 扣减成功后条目状态与台账关联在返回值中同步，供执行器发送与人工核对使用。
	item.Status = PairedStatusReserved
	item.SaleRecordID = id
	return item, id, false, nil
}

// ReleasePairedItem 把确定未发送的密钥放回未售库存并删除对应 reserved 台账，两者在同一事务内完成。
// recordID 是扣减时返回的台账标识，必须大于 0；台账已不是 reserved（已售出或不存在）时返回
// ErrSaleRecordNotReserved，库存保持不变并应转人工核对，不能重复取卡。
func (c *Cards) ReleasePairedItem(ctx context.Context, cardID, itemID, recordID int64) error {
	if recordID <= 0 {
		return errors.New("恢复卡密+照片库存缺少台账标识")
	}
	// tx、beginErr 保存回补库存与删除台账共用的事务及开启错误。
	tx, beginErr := c.DB.BeginTx(ctx, nil)
	if beginErr != nil {
		return beginErr
	}
	defer func() { _ = tx.Rollback() }()
	// deleted、deleteErr 保存删除 reserved 台账的结果；先确认台账仍未售出，避免把已发出的码放回库存。
	deleted, deleteErr := tx.ExecContext(ctx, `DELETE FROM card_sale_records WHERE id=? AND status=?`, recordID, SaleStatusReserved)
	if deleteErr != nil {
		return deleteErr
	}
	// removed、removedErr 确认台账确实被删除；未删除说明台账状态已变化。
	removed, removedErr := deleted.RowsAffected()
	if removedErr != nil {
		return removedErr
	}
	if removed != 1 {
		return ErrSaleRecordNotReserved
	}
	// res、restoreErr 保存带 reserved 状态守卫的条目回补结果。
	res, restoreErr := tx.ExecContext(ctx,
		`UPDATE card_paired_items SET status=?,sale_record_id=0 WHERE id=? AND card_id=? AND status=?`,
		PairedStatusUnsold, itemID, cardID, PairedStatusReserved)
	if restoreErr != nil {
		return restoreErr
	}
	// affected、affectedErr 保存守卫更新命中行数；未命中说明条目已被运行收口结算，回滚整个事务。
	affected, affectedErr := res.RowsAffected()
	if affectedErr != nil {
		return affectedErr
	}
	if affected != 1 {
		return ErrPairedItemLocked
	}
	// commitErr 保存事务提交错误。
	return tx.Commit()
}

// SettlePairedItemsForSaleRecords 把指定台账关联的 reserved 库存条目确认为已售；已结算或不存在的条目被忽略，
// 因此可安全重复调用。exec 是台账状态迁移所在连接或事务，保证条目与 card_sale_records 同原子性结算。
func (c *Cards) SettlePairedItemsForSaleRecords(ctx context.Context, exec DBTX, ids ...int64) error {
	// placeholders 保存 IN 子句占位符。
	placeholders := make([]string, 0, len(ids))
	// args 保存与占位符顺序一致的参数：sold 状态、结算时间、台账标识列表和 reserved 守卫。
	args := []any{PairedStatusSold, time.Now().UTC().Unix()}
	for /* id 是调用方传入的台账标识 */ _, id := range ids {
		if id > 0 {
			placeholders = append(placeholders, "?")
			args = append(args, id)
		}
	}
	if len(placeholders) == 0 {
		return nil
	}
	args = append(args, PairedStatusReserved)
	// _, err 丢弃更新行数，只保留数据库错误。
	_, err := exec.ExecContext(ctx,
		`UPDATE card_paired_items SET status=?,sold_at=? WHERE sale_record_id IN (`+strings.Join(placeholders, ",")+`) AND status=?`,
		args...)
	return err
}

// trimPairedCode 去除密钥文本首尾空白；密钥不应包含换行，制表符与换行统一替换为空格，避免与按行导入的
// data 卡密语义混淆。空内容调用方必须拒绝。
func trimPairedCode(code string) string {
	// normalized 是去除首尾空白并把内部换行替换为空格后的密钥文本。
	normalized := strings.TrimSpace(code)
	// 内部换行与回车统一替换为单个空格，保持一行一码的录入语义。
	normalized = strings.ReplaceAll(normalized, "\r\n", " ")
	return strings.ReplaceAll(normalized, "\n", " ")
}
