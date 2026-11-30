CREATE SCHEMA IF NOT EXISTS ledger;

CREATE TABLE IF NOT EXISTS accounts (
    code           text PRIMARY KEY,
    name           text NOT NULL,
    type           text NOT NULL CHECK (type IN ('ASSET', 'LIABILITY', 'EQUITY', 'REVENUE', 'EXPENSE')),
    normal_balance text NOT NULL CHECK (normal_balance IN ('DEBIT', 'CREDIT')),
    is_active      boolean NOT NULL DEFAULT true
);

CREATE TABLE IF NOT EXISTS journal_entries (
    id              uuid PRIMARY KEY,
    entry_number    text NOT NULL UNIQUE,
    reference_id    text NOT NULL DEFAULT '',
    description     text NOT NULL,
    entry_date      date NOT NULL,
    reversal_of_id  uuid REFERENCES journal_entries(id),
    source_event_id uuid,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS journal_entries_date_idx ON journal_entries (entry_date DESC, created_at DESC);
CREATE INDEX IF NOT EXISTS journal_entries_reference_idx ON journal_entries (reference_id);
CREATE UNIQUE INDEX IF NOT EXISTS journal_entries_source_event_uq
    ON journal_entries (source_event_id) WHERE source_event_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS journal_entries_reversal_uq
    ON journal_entries (reversal_of_id) WHERE reversal_of_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS journal_lines (
    id               uuid PRIMARY KEY,
    journal_entry_id uuid NOT NULL REFERENCES journal_entries(id),
    account_code     text NOT NULL REFERENCES accounts(code),
    debit            bigint NOT NULL DEFAULT 0 CHECK (debit >= 0),
    credit           bigint NOT NULL DEFAULT 0 CHECK (credit >= 0),
    CONSTRAINT journal_lines_single_side CHECK ((debit > 0) <> (credit > 0))
);
CREATE INDEX IF NOT EXISTS journal_lines_entry_idx ON journal_lines (journal_entry_id);
CREATE INDEX IF NOT EXISTS journal_lines_account_idx ON journal_lines (account_code);

-- Double-entry invariant enforced by the database at COMMIT time: every journal
-- has >= 2 lines and SUM(debit) == SUM(credit). A deferred constraint trigger is
-- used because the balance is only meaningful after all lines are inserted.
CREATE OR REPLACE FUNCTION ledger.assert_journal_balanced() RETURNS trigger AS $$
DECLARE
    total_debit  bigint;
    total_credit bigint;
    line_count   bigint;
BEGIN
    SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0), COUNT(*)
      INTO total_debit, total_credit, line_count
      FROM ledger.journal_lines
     WHERE journal_entry_id = NEW.journal_entry_id;

    IF line_count < 2 THEN
        RAISE EXCEPTION 'journal % has % lines, minimum is 2', NEW.journal_entry_id, line_count;
    END IF;
    IF total_debit <> total_credit THEN
        RAISE EXCEPTION 'journal % is unbalanced: debit=% credit=%',
            NEW.journal_entry_id, total_debit, total_credit;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS journal_lines_balanced ON journal_lines;
CREATE CONSTRAINT TRIGGER journal_lines_balanced
    AFTER INSERT ON journal_lines
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION ledger.assert_journal_balanced();

-- Posted journals are append-only. Corrections happen through reversal entries.
CREATE OR REPLACE FUNCTION ledger.forbid_journal_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'posted journals are immutable';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS journal_entries_immutable ON journal_entries;
CREATE TRIGGER journal_entries_immutable
    BEFORE UPDATE OR DELETE ON journal_entries
    FOR EACH ROW EXECUTE FUNCTION ledger.forbid_journal_mutation();

DROP TRIGGER IF EXISTS journal_lines_immutable ON journal_lines;
CREATE TRIGGER journal_lines_immutable
    BEFORE UPDATE OR DELETE ON journal_lines
    FOR EACH ROW EXECUTE FUNCTION ledger.forbid_journal_mutation();

CREATE TABLE IF NOT EXISTS processed_events (
    event_id     uuid PRIMARY KEY,
    event_type   text NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now()
);
