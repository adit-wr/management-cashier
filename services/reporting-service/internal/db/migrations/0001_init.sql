CREATE SCHEMA IF NOT EXISTS reporting;

CREATE TABLE IF NOT EXISTS daily_sales_summary (
    summary_date  date NOT NULL,
    outlet_id     text NOT NULL,
    tx_count      bigint NOT NULL DEFAULT 0,
    gross_revenue bigint NOT NULL DEFAULT 0,
    net_revenue   bigint NOT NULL DEFAULT 0,
    total_cogs    bigint NOT NULL DEFAULT 0,
    gross_profit  bigint NOT NULL DEFAULT 0,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (summary_date, outlet_id)
);
CREATE INDEX IF NOT EXISTS daily_sales_summary_date_idx ON daily_sales_summary (summary_date DESC);

CREATE TABLE IF NOT EXISTS menu_performance (
    menu_id    text PRIMARY KEY,
    menu_name  text NOT NULL,
    qty_sold   bigint NOT NULL DEFAULT 0,
    revenue    bigint NOT NULL DEFAULT 0,
    cogs       bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS event_traces (
    id               uuid PRIMARY KEY,
    event_id         uuid NOT NULL,
    trace_id         uuid NOT NULL,
    event_type       text NOT NULL,
    consumer_service text NOT NULL,
    status           text NOT NULL CHECK (status IN ('RECEIVED', 'PROCESSED', 'FAILED', 'REPLAYED')),
    latency_ms       bigint NOT NULL DEFAULT 0,
    error_message    text NOT NULL DEFAULT '',
    payload          jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS event_traces_trace_idx ON event_traces (trace_id, created_at DESC);
CREATE INDEX IF NOT EXISTS event_traces_created_idx ON event_traces (created_at DESC);
CREATE INDEX IF NOT EXISTS event_traces_event_idx ON event_traces (event_id);

CREATE TABLE IF NOT EXISTS processed_events (
    event_id     uuid PRIMARY KEY,
    event_type   text NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now()
);

-- Tracks which sales were projected so a void can subtract exactly once.
CREATE TABLE IF NOT EXISTS projected_transactions (
    transaction_id text PRIMARY KEY,
    outlet_id      text NOT NULL,
    summary_date   date NOT NULL,
    voided         boolean NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now()
);
