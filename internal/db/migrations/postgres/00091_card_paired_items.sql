-- +goose Up
-- 新增“卡密+照片”卡密组类型（paired）：扩展 cards.type 约束，并建立逐条库存表；
-- 每条库存绑定密钥文本、卡面照片（资源库图片，业务层必填）与小票照片（可选），发货时按顺序发送。
ALTER TABLE cards DROP CONSTRAINT IF EXISTS cards_type_check;
ALTER TABLE cards ADD CONSTRAINT cards_type_check CHECK (type IN ('api', 'text', 'data', 'image', 'paired'));

-- 卡密+照片组的逐条库存：status 取值 unsold（未售）/ reserved（已扣减待发送确认）/ sold（已确认售出）。
CREATE TABLE IF NOT EXISTS card_paired_items (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    card_id BIGINT NOT NULL,
    code TEXT NOT NULL,
    key_image_id BIGINT NOT NULL DEFAULT 0,
    receipt_image_id BIGINT NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'unsold' CHECK (status IN ('unsold', 'reserved', 'sold')),
    sale_record_id BIGINT NOT NULL DEFAULT 0,
    created_at BIGINT NOT NULL,
    sold_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_card_paired_items_card ON card_paired_items(user_id, card_id, status, id);
CREATE INDEX IF NOT EXISTS idx_card_paired_items_sale ON card_paired_items(sale_record_id);

-- +goose Down
-- 回滚前先移除 paired 卡密组及其库存条目，再恢复旧约束。
DELETE FROM card_paired_items WHERE card_id IN (SELECT id FROM cards WHERE type = 'paired');
DELETE FROM cards WHERE type = 'paired';
ALTER TABLE cards DROP CONSTRAINT IF EXISTS cards_type_check;
ALTER TABLE cards ADD CONSTRAINT cards_type_check CHECK (type IN ('api', 'text', 'data', 'image'));
DROP TABLE IF EXISTS card_paired_items;