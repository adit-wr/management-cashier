-- 14 days of historical sales aligned with the ledger seed formulas.
-- tx_count = 38 + ((day * 7) % 25)
-- unit     = 52000 + ((day * 1300) % 9000)
INSERT INTO daily_sales_summary (summary_date, outlet_id, tx_count, gross_revenue, net_revenue, total_cogs, gross_profit)
SELECT d::date,
       'outlet-main-01',
       calc.tx_count,
       calc.gross,
       calc.net,
       calc.cogs,
       calc.net - calc.cogs
FROM generate_series(current_date - interval '13 days', current_date, interval '1 day') AS d
CROSS JOIN LATERAL (
    SELECT 38 + ((EXTRACT(DAY FROM d)::bigint * 7) % 25) AS tx_count,
           52000 + ((EXTRACT(DAY FROM d)::bigint * 1300) % 9000) AS unit
) seed
CROSS JOIN LATERAL (
    SELECT seed.tx_count,
           seed.tx_count * seed.unit AS gross,
           (seed.tx_count * seed.unit) * 96 / 100 AS net,
           (seed.tx_count * seed.unit) * 25 / 100 AS cogs
) calc
ON CONFLICT (summary_date, outlet_id) DO NOTHING;

INSERT INTO menu_performance (menu_id, menu_name, qty_sold, revenue, cogs) VALUES
    ('menu-es-kopi-susu', 'Es Kopi Susu Gula Aren', 440, 11000000, 3212000),
    ('menu-americano',    'Americano',              270,  5400000, 1109700),
    ('menu-cappuccino',   'Cappuccino',             210,  5880000, 1524600),
    ('menu-matcha-latte', 'Matcha Latte',           150,  4500000, 1035000),
    ('menu-chocolate',    'Chocolate',              120,  3240000, 1056000),
    ('menu-teh-tarik',    'Teh Tarik',              240,  4320000,  792000),
    ('menu-croissant',    'Croissant Butter',       100,  2200000,  492000),
    ('menu-nasi-goreng',  'Nasi Goreng Kampung',     90,  3150000,  472500)
ON CONFLICT (menu_id) DO NOTHING;
