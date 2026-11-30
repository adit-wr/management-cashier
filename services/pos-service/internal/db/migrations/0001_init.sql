CREATE SCHEMA IF NOT EXISTS pos;

CREATE TABLE IF NOT EXISTS outlets (
    id          text PRIMARY KEY,
    name        text NOT NULL,
    address     text NOT NULL DEFAULT '',
    timezone    text NOT NULL DEFAULT 'Asia/Jakarta',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS menu_items (
    id                  text NOT NULL,
    outlet_id           text NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    PRIMARY KEY (outlet_id, id),
    name                text NOT NULL,
    category            text NOT NULL,
    price               bigint NOT NULL CHECK (price >= 0),
    unit_cogs_snapshot  bigint NOT NULL DEFAULT 0 CHECK (unit_cogs_snapshot >= 0),
    active              boolean NOT NULL DEFAULT true,
    sort_order          integer NOT NULL DEFAULT 0,
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS menu_items_outlet_idx ON menu_items (outlet_id, category, sort_order);

CREATE TABLE IF NOT EXISTS shifts (
    id              uuid PRIMARY KEY,
    outlet_id       text NOT NULL REFERENCES outlets(id),
    cashier         text NOT NULL,
    opening_cash    bigint NOT NULL CHECK (opening_cash >= 0),
    counted_cash    bigint,
    expected_cash   bigint,
    variance        bigint,
    status          text NOT NULL CHECK (status IN ('OPEN', 'CLOSED')),
    opened_at       timestamptz NOT NULL DEFAULT now(),
    closed_at       timestamptz,
    note            text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS shifts_outlet_status_idx ON shifts (outlet_id, status);
-- at most one open shift per outlet
CREATE UNIQUE INDEX IF NOT EXISTS shifts_one_open_per_outlet
    ON shifts (outlet_id) WHERE status = 'OPEN';

CREATE TABLE IF NOT EXISTS transactions (
    id                  uuid PRIMARY KEY,
    client_tx_id        uuid NOT NULL UNIQUE,
    receipt_number      text NOT NULL UNIQUE,
    outlet_id           text NOT NULL REFERENCES outlets(id),
    shift_id            uuid REFERENCES shifts(id),
    cashier             text NOT NULL DEFAULT '',
    payment_method      text NOT NULL CHECK (payment_method IN ('CASH', 'QRIS')),
    subtotal            bigint NOT NULL CHECK (subtotal >= 0),
    discount            bigint NOT NULL DEFAULT 0 CHECK (discount >= 0),
    tax                 bigint NOT NULL DEFAULT 0 CHECK (tax >= 0),
    total_amount        bigint NOT NULL CHECK (total_amount >= 0),
    estimated_cogs      bigint NOT NULL DEFAULT 0 CHECK (estimated_cogs >= 0),
    status              text NOT NULL CHECK (status IN ('COMPLETED', 'VOIDED')),
    trace_id            uuid NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    voided_at           timestamptz,
    void_reason         text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS transactions_outlet_created_idx ON transactions (outlet_id, created_at DESC);
CREATE INDEX IF NOT EXISTS transactions_shift_idx ON transactions (shift_id);

CREATE TABLE IF NOT EXISTS transaction_items (
    id                   uuid PRIMARY KEY,
    transaction_id       uuid NOT NULL REFERENCES transactions(id) ON DELETE CASCADE,
    menu_id              text NOT NULL,
    menu_name            text NOT NULL,
    qty                  integer NOT NULL CHECK (qty > 0),
    unit_price           bigint NOT NULL CHECK (unit_price >= 0),
    unit_cogs_snapshot   bigint NOT NULL CHECK (unit_cogs_snapshot >= 0),
    line_total           bigint NOT NULL CHECK (line_total >= 0)
);
CREATE INDEX IF NOT EXISTS transaction_items_tx_idx ON transaction_items (transaction_id);

CREATE TABLE IF NOT EXISTS outbox_events (
    id            uuid PRIMARY KEY,
    event_id      uuid NOT NULL UNIQUE,
    event_type    text NOT NULL,
    trace_id      uuid NOT NULL,
    payload       jsonb NOT NULL,
    status        text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'PUBLISHED', 'FAILED')),
    retry_count   integer NOT NULL DEFAULT 0,
    last_error    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    published_at  timestamptz
);
CREATE INDEX IF NOT EXISTS outbox_events_pending_idx ON outbox_events (status, created_at);

CREATE TABLE IF NOT EXISTS processed_commands (
    command_id  text PRIMARY KEY,
    created_at  timestamptz NOT NULL DEFAULT now()
);
