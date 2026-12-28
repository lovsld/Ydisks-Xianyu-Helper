-- +goose Up
-- 新增“卡密+照片”卡密组类型（paired）的逐条库存表；MySQL 的 cards.type 为无约束 VARCHAR(32)，无需变更。
-- 每条库存绑定密钥文本、卡面照片（资源库图片，业务层必填）与小票照片（可选），发货时按顺序发送。
CREATE TABLE IF NOT EXISTS card_paired_items (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    user_id BIGINT NOT NULL,
    card_id BIGINT NOT NULL,
    code TEXT NOT NULL,
    key_image_id BIGINT NOT NULL DEFAULT 0,
    receipt_image_id BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(16) NOT NULL DEFAULT 'unsold',
    sale_record_id BIGINT NOT NULL DEFAULT 0,
    created_at BIGINT NOT NULL,
    sold_at BIGINT NOT NULL DEFAULT 0,
    CONSTRAINT chk_card_paired_items_status CHECK (status IN ('unsold', 'reserved', 'sold')),
    INDEX idx_card_paired_items_card (user_id, card_id, status, id),
    INDEX idx_card_paired_items_sale (sale_record_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- +goose Down
DROP TABLE IF EXISTS card_paired_items;