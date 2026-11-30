-- Realistic Indonesian coffee-shop catalogue (8 menus, 2 outlets).
INSERT INTO outlets (id, name, address, timezone) VALUES
    ('outlet-main-01', 'Kasa Senopati', 'Jl. Senopati No. 41, Kebayoran Baru, Jakarta Selatan', 'Asia/Jakarta'),
    ('outlet-branch-02', 'Kasa Kemang', 'Jl. Kemang Raya No. 18, Mampang Prapatan, Jakarta Selatan', 'Asia/Jakarta')
ON CONFLICT (id) DO NOTHING;

INSERT INTO menu_items (id, outlet_id, name, category, price, unit_cogs_snapshot, active, sort_order) VALUES
    ('menu-es-kopi-susu',   'outlet-main-01', 'Es Kopi Susu Gula Aren', 'Coffee',    25000, 7300,  true, 10),
    ('menu-americano',      'outlet-main-01', 'Americano',              'Coffee',    20000, 4110,  true, 20),
    ('menu-cappuccino',     'outlet-main-01', 'Cappuccino',             'Coffee',    28000, 7260,  true, 30),
    ('menu-matcha-latte',   'outlet-main-01', 'Matcha Latte',           'Non-Coffee',30000, 6900, true, 40),
    ('menu-chocolate',      'outlet-main-01', 'Chocolate',              'Non-Coffee',27000, 8800,  true, 50),
    ('menu-teh-tarik',      'outlet-main-01', 'Teh Tarik',              'Tea',       18000, 3300,  true, 60),
    ('menu-croissant',      'outlet-main-01', 'Croissant Butter',       'Pastry',    22000, 4920, true, 70),
    ('menu-nasi-goreng',    'outlet-main-01', 'Nasi Goreng Kampung',    'Food',      35000, 5250, true, 80),
    ('menu-es-kopi-susu',   'outlet-branch-02', 'Es Kopi Susu Gula Aren', 'Coffee',    25000, 7300,  true, 10),
    ('menu-americano',      'outlet-branch-02', 'Americano',              'Coffee',    20000, 4110,  true, 20),
    ('menu-cappuccino',     'outlet-branch-02', 'Cappuccino',             'Coffee',    28000, 7260,  true, 30),
    ('menu-matcha-latte',   'outlet-branch-02', 'Matcha Latte',           'Non-Coffee',30000, 6900, true, 40),
    ('menu-chocolate',      'outlet-branch-02', 'Chocolate',              'Non-Coffee',27000, 8800,  true, 50),
    ('menu-teh-tarik',      'outlet-branch-02', 'Teh Tarik',              'Tea',       18000, 3300,  true, 60),
    ('menu-croissant',      'outlet-branch-02', 'Croissant Butter',       'Pastry',    22000, 4920, true, 70),
    ('menu-nasi-goreng',    'outlet-branch-02', 'Nasi Goreng Kampung',    'Food',      35000, 5250, true, 80)
ON CONFLICT (outlet_id, id) DO NOTHING;
