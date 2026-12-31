-- +goose Up
-- 订单改价标记：卖家（含本系统的手动改价、拍下改价规则与 AI 议价）修改未付款订单价格后写入 1。
-- 付款后自动发货门禁读取它：已改价订单不再自动发货，转由人工完整发货或仅修改闲鱼发货状态处理。
ALTER TABLE orders ADD COLUMN price_adjusted INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE orders DROP COLUMN price_adjusted;