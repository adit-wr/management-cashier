-- 12 raw ingredients (base units only) and the BOM for 8 menus.
INSERT INTO ingredients (id, sku, name, unit, current_stock, min_stock, avg_unit_cost) VALUES
    ('ing-kopi-arabika',  'RAW-KOPI-01', 'Kopi Arabika Gayo',      'g',   12000, 3000, 220),
    ('ing-susu-fresh',    'RAW-SUSU-01', 'Susu Fresh',             'ml',  30000, 8000, 22),
    ('ing-gula-aren',     'RAW-GULA-01', 'Gula Aren Cair',         'g',    8000, 2000, 30),
    ('ing-es-batu',       'RAW-ES-01',   'Es Batu',                'g',   20000, 5000, 1),
    ('ing-matcha',        'RAW-MATC-01', 'Matcha Powder',          'g',    2000,  500, 450),
    ('ing-cokelat',       'RAW-COKL-01', 'Cokelat Bubuk',          'g',    4000, 1000, 220),
    ('ing-teh-hitam',     'RAW-TEH-01',  'Teh Hitam',              'g',    3000,  800, 120),
    ('ing-susu-kental',   'RAW-SUSU-02', 'Susu Kental Manis',      'ml',   6000, 1500, 35),
    ('ing-tepung',        'RAW-TEPU-01', 'Tepung Terigu',          'g',   15000, 4000, 14),
    ('ing-mentega',       'RAW-MENT-01', 'Mentega',                'g',    5000, 1200, 95),
    ('ing-beras',         'RAW-BERA-01', 'Beras Pandan Wangi',     'g',   25000, 6000, 15),
    ('ing-telur',         'RAW-TELU-01', 'Telur Ayam',             'pcs',    180,   48, 2500)
ON CONFLICT (id) DO NOTHING;

INSERT INTO recipes (menu_id, ingredient_id, qty_required) VALUES
    ('menu-es-kopi-susu', 'ing-kopi-arabika', 18),
    ('menu-es-kopi-susu', 'ing-susu-fresh',  120),
    ('menu-es-kopi-susu', 'ing-gula-aren',    20),
    ('menu-es-kopi-susu', 'ing-es-batu',     100),
    ('menu-americano',    'ing-kopi-arabika', 18),
    ('menu-americano',    'ing-es-batu',     150),
    ('menu-cappuccino',   'ing-kopi-arabika', 18),
    ('menu-cappuccino',   'ing-susu-fresh',  150),
    ('menu-matcha-latte', 'ing-matcha',        8),
    ('menu-matcha-latte', 'ing-susu-fresh',  150),
    ('menu-chocolate',    'ing-cokelat',      25),
    ('menu-chocolate',    'ing-susu-fresh',  150),
    ('menu-teh-tarik',    'ing-teh-hitam',    10),
    ('menu-teh-tarik',    'ing-susu-kental',  60),
    ('menu-croissant',    'ing-tepung',       80),
    ('menu-croissant',    'ing-mentega',      40),
    ('menu-nasi-goreng',  'ing-beras',       120),
    ('menu-nasi-goreng',  'ing-telur',         1),
    ('menu-nasi-goreng',  'ing-mentega',      10)
ON CONFLICT (menu_id, ingredient_id) DO NOTHING;

-- Opening balance movements keep the immutable ledger consistent with stock.
INSERT INTO stock_movements (id, ingredient_id, movement_type, reference_id, qty_delta, unit_cost, balance_after, note, created_at)
SELECT gen_random_uuid(), i.id, 'IN_PURCHASE', 'seed-opening', i.current_stock, i.avg_unit_cost, i.current_stock, 'Opening balance', now() - interval '14 days'
FROM ingredients i
WHERE NOT EXISTS (
    SELECT 1 FROM stock_movements m WHERE m.ingredient_id = i.id AND m.reference_id = 'seed-opening'
);
