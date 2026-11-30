CREATE SCHEMA IF NOT EXISTS inventory;

CREATE TABLE IF NOT EXISTS ingredients (
    id              text PRIMARY KEY,
    sku             text NOT NULL UNIQUE,
    name            text NOT NULL,
    unit            text NOT NULL CHECK (unit IN ('g', 'ml', 'pcs')),
    current_stock   bigint NOT NULL DEFAULT 0,
    min_stock       bigint NOT NULL DEFAULT 0 CHECK (min_stock >= 0),
    avg_unit_cost   bigint NOT NULL DEFAULT 0 CHECK (avg_unit_cost >= 0),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ingredients_low_stock_idx ON ingredients (current_stock, min_stock);

CREATE TABLE IF NOT EXISTS recipes (
    menu_id        text NOT NULL,
    ingredient_id  text NOT NULL REFERENCES ingredients(id) ON DELETE RESTRICT,
    qty_required   bigint NOT NULL CHECK (qty_required > 0),
    PRIMARY KEY (menu_id, ingredient_id)
);
CREATE INDEX IF NOT EXISTS recipes_ingredient_idx ON recipes (ingredient_id);

CREATE TABLE IF NOT EXISTS stock_movements (
    id            uuid PRIMARY KEY,
    ingredient_id text NOT NULL REFERENCES ingredients(id),
    movement_type text NOT NULL CHECK (movement_type IN ('IN_PURCHASE', 'OUT_SALE', 'IN_VOID', 'ADJUSTMENT')),
    reference_id  text NOT NULL DEFAULT '',
    qty_delta     bigint NOT NULL,
    unit_cost     bigint NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
    balance_after bigint NOT NULL,
    note          text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS stock_movements_ingredient_idx ON stock_movements (ingredient_id, created_at DESC);
CREATE INDEX IF NOT EXISTS stock_movements_reference_idx ON stock_movements (reference_id);

-- Ledger of stock is append-only.
CREATE OR REPLACE FUNCTION inventory.forbid_movement_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'stock_movements are immutable';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS stock_movements_immutable ON stock_movements;
CREATE TRIGGER stock_movements_immutable
    BEFORE UPDATE OR DELETE ON stock_movements
    FOR EACH ROW EXECUTE FUNCTION inventory.forbid_movement_mutation();

CREATE TABLE IF NOT EXISTS processed_events (
    event_id     uuid PRIMARY KEY,
    event_type   text NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now()
);
