-- Chart of Accounts for a coffee shop / F&B operator.
INSERT INTO accounts (code, name, type, normal_balance) VALUES
    ('1010', 'Cash on Hand',             'ASSET',     'DEBIT'),
    ('1020', 'QRIS / Digital Clearing',  'ASSET',     'DEBIT'),
    ('1200', 'Raw Material Inventory',   'ASSET',     'DEBIT'),
    ('2010', 'Sales Tax Payable',        'LIABILITY', 'CREDIT'),
    ('3010', 'Owner Equity',             'EQUITY',    'CREDIT'),
    ('4010', 'Sales Revenue',            'REVENUE',   'CREDIT'),
    ('4020', 'Sales Discounts',          'REVENUE',   'DEBIT'),
    ('5010', 'Cost of Goods Sold',       'EXPENSE',   'DEBIT'),
    ('5020', 'Inventory Shrinkage',      'EXPENSE',   'DEBIT')
ON CONFLICT (code) DO NOTHING;
