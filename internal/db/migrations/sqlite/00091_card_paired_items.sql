-- +goose NO TRANSACTION
-- +goose Up
-- 新增“卡密+照片”卡密组类型（paired）：每条库存条目绑定密钥文本、卡面照片（资源库图片，业务层必填）与小票照片（可选），
-- 自动发货时按 密钥文字 → 卡面照片 → 小票照片 顺序发送；售出台账仍写 card_sale_records，本表通过 sale_record_id 关联。
-- SQLite 不支持修改 CHECK 约束，只能在关闭外键检查后重建 cards 表；旧数据与自增主键原样保留。
PRAGMA foreign_keys=OFF;
CREATE TABLE cards_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('api', 'text', 'data', 'image', 'paired')),
    api_config TEXT,
    text_content TEXT,
    data_content TEXT,
    image_url TEXT,
    description TEXT,
    enabled BOOLEAN DEFAULT TRUE,
    delay_seconds INTEGER DEFAULT 0,
    is_multi_spec BOOLEAN DEFAULT FALSE,
    spec_name TEXT,
    spec_value TEXT,
    user_id INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    library_image_id INTEGER NOT NULL DEFAULT 0,
    unit_cost_cents INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (user_id) REFERENCES users (id)
);
INSERT INTO cards_new (id, name, type, api_config, text_content, data_content, image_url, description, enabled, delay_seconds,
                       is_multi_spec, spec_name, spec_value, user_id, created_at, updated_at, library_image_id, unit_cost_cents)
SELECT id, name, type, api_config, text_content, data_content, image_url, description, enabled, delay_seconds,
       is_multi_spec, spec_name, spec_value, user_id, created_at, updated_at, library_image_id, unit_cost_cents FROM cards;
DROP TABLE cards;
ALTER TABLE cards_new RENAME TO cards;
CREATE INDEX IF NOT EXISTS idx_cards_user_id ON cards(user_id);
PRAGMA foreign_keys=ON;

-- 卡密+照片组的逐条库存：status 取值 unsold（未售）/ reserved（已扣减待发送确认）/ sold（已确认售出）。
CREATE TABLE IF NOT EXISTS card_paired_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    card_id INTEGER NOT NULL,
    code TEXT NOT NULL,
    key_image_id INTEGER NOT NULL DEFAULT 0,
    receipt_image_id INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'unsold' CHECK (status IN ('unsold', 'reserved', 'sold')),
    sale_record_id INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    sold_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_card_paired_items_card ON card_paired_items(user_id, card_id, status, id);
CREATE INDEX IF NOT EXISTS idx_card_paired_items_sale ON card_paired_items(sale_record_id);

-- +goose Down
-- 回滚前先移除 paired 卡密组及其库存条目，避免旧 CHECK 约束导致数据复制失败；仍在重建表并保留其余数据。
PRAGMA foreign_keys=OFF;
DELETE FROM card_paired_items WHERE card_id IN (SELECT id FROM cards WHERE type = 'paired');
DELETE FROM cards WHERE type = 'paired';
CREATE TABLE cards_rollback (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('api', 'text', 'data', 'image')),
    api_config TEXT,
    text_content TEXT,
    data_content TEXT,
    image_url TEXT,
    description TEXT,
    enabled BOOLEAN DEFAULT TRUE,
    delay_seconds INTEGER DEFAULT 0,
    is_multi_spec BOOLEAN DEFAULT FALSE,
    spec_name TEXT,
    spec_value TEXT,
    user_id INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    library_image_id INTEGER NOT NULL DEFAULT 0,
    unit_cost_cents INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (user_id) REFERENCES users (id)
);
INSERT INTO cards_rollback (id, name, type, api_config, text_content, data_content, image_url, description, enabled, delay_seconds,
                            is_multi_spec, spec_name, spec_value, user_id, created_at, updated_at, library_image_id, unit_cost_cents)
SELECT id, name, type, api_config, text_content, data_content, image_url, description, enabled, delay_seconds,
       is_multi_spec, spec_name, spec_value, user_id, created_at, updated_at, library_image_id, unit_cost_cents FROM cards;
DROP TABLE cards;
ALTER TABLE cards_rollback RENAME TO cards;
CREATE INDEX IF NOT EXISTS idx_cards_user_id ON cards(user_id);
DROP TABLE IF EXISTS card_paired_items;
PRAGMA foreign_keys=ON;