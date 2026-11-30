-- Opening capital + 14 days of balanced historical sale journals.
-- The formulas mirror reporting-service 0002_seed.sql so the P&L, balance
-- sheet and CQRS dashboard tell the same story.
INSERT INTO journal_entries (id, entry_number, reference_id, description, entry_date)
SELECT gen_random_uuid(), 'JE-OPENING-0001', 'seed-opening', 'Opening capital and raw material inventory', (current_date - interval '14 days')::date
WHERE NOT EXISTS (SELECT 1 FROM journal_entries WHERE reference_id = 'seed-opening');

INSERT INTO journal_lines (id, journal_entry_id, account_code, debit, credit)
SELECT gen_random_uuid(), e.id, v.code, v.debit, v.credit
FROM journal_entries e
CROSS JOIN (VALUES
    ('1200', 20000000::bigint, 0::bigint),
    ('3010', 0::bigint, 20000000::bigint)
) AS v(code, debit, credit)
WHERE e.reference_id = 'seed-opening'
  AND NOT EXISTS (SELECT 1 FROM journal_lines l WHERE l.journal_entry_id = e.id);

INSERT INTO journal_entries (id, entry_number, reference_id, description, entry_date)
SELECT gen_random_uuid(),
       'JE-' || to_char(d, 'YYYYMMDD') || '-9001',
       'seed-' || to_char(d, 'YYYYMMDD'),
       'Historical daily sales ' || to_char(d, 'YYYY-MM-DD'),
       d::date
FROM generate_series(current_date - interval '13 days', current_date, interval '1 day') AS d
WHERE NOT EXISTS (
    SELECT 1 FROM journal_entries e WHERE e.reference_id = 'seed-' || to_char(d, 'YYYYMMDD')
);

WITH seed AS (
    SELECT e.id AS entry_id,
           EXTRACT(DAY FROM e.entry_date)::bigint AS day_of_month
    FROM journal_entries e
    WHERE e.reference_id ~ '^seed-[0-9]{8}$'
      AND NOT EXISTS (SELECT 1 FROM journal_lines l WHERE l.journal_entry_id = e.id)
),
calc AS (
    SELECT entry_id,
           (38 + ((day_of_month * 7) % 25)) AS tx_count,
           (52000 + ((day_of_month * 1300) % 9000)) AS unit
    FROM seed
),
amounts AS (
    SELECT entry_id,
           tx_count * unit AS gross,
           (tx_count * unit) * 96 / 100 AS net,
           (tx_count * unit) * 25 / 100 AS cogs
    FROM calc
)
INSERT INTO journal_lines (id, journal_entry_id, account_code, debit, credit)
SELECT gen_random_uuid(), a.entry_id, v.code, v.debit, v.credit
FROM amounts a
CROSS JOIN LATERAL (VALUES
    ('1010', a.net, 0::bigint),
    ('4020', a.gross - a.net, 0::bigint),
    ('4010', 0::bigint, a.gross),
    ('5010', a.cogs, 0::bigint),
    ('1200', 0::bigint, a.cogs)
) AS v(code, debit, credit);
