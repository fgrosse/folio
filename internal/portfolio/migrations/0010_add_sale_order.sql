-- +migrate Up
ALTER TABLE sales ADD COLUMN order_number TEXT NOT NULL DEFAULT '';

-- +migrate Down
ALTER TABLE sales DROP COLUMN order_number;
