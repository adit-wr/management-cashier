export type Role = "OWNER" | "CASHIER" | "INVENTORY" | "FINANCE";

export interface Session {
  token: string;
  role: Role;
  name: string;
  expiresIn: number;
}

export interface Outlet {
  id: string;
  name: string;
  address: string;
  timezone: string;
}

export interface MenuItem {
  id: string;
  outlet_id: string;
  name: string;
  category: string;
  price: number;
  unit_cogs: number;
  active: boolean;
  sort_order: number;
}

export interface TransactionItem {
  menu_id: string;
  menu_name: string;
  qty: number;
  unit_price: number;
  unit_cogs_snapshot: number;
  line_total: number;
}

export interface Transaction {
  id: string;
  client_tx_id: string;
  receipt_number: string;
  outlet_id: string;
  shift_id?: string;
  cashier: string;
  payment_method: "CASH" | "QRIS";
  subtotal: number;
  discount: number;
  tax: number;
  total_amount: number;
  estimated_cogs: number;
  status: "COMPLETED" | "VOIDED";
  trace_id: string;
  created_at: string;
  voided_at?: string;
  void_reason?: string;
  items?: TransactionItem[];
}

export interface Shift {
  id: string;
  outlet_id: string;
  cashier: string;
  opening_cash: number;
  counted_cash?: number | null;
  expected_cash?: number | null;
  variance?: number | null;
  status: "OPEN" | "CLOSED";
  opened_at: string;
  closed_at?: string | null;
  note: string;
}

export interface Ingredient {
  id: string;
  sku: string;
  name: string;
  unit: string;
  current_stock: number;
  min_stock: number;
  avg_unit_cost: number;
  low_stock: boolean;
  updated_at: string;
}

export interface RecipeLine {
  ingredient_id: string;
  ingredient_name: string;
  unit: string;
  qty_required: number;
  avg_unit_cost: number;
  line_cost: number;
}

export interface Recipe {
  menu_id: string;
  unit_cost: number;
  items: RecipeLine[];
}

export interface StockMovement {
  id: string;
  ingredient_id: string;
  ingredient_name: string;
  movement_type: string;
  reference_id: string;
  qty_delta: number;
  unit_cost: number;
  balance_after: number;
  note: string;
  created_at: string;
}

export interface MenuCost {
  menu_id: string;
  unit_cogs: number;
}

export interface Account {
  code: string;
  name: string;
  type: string;
  normal_balance: string;
  is_active: boolean;
}

export interface JournalLine {
  account_code: string;
  debit: number;
  credit: number;
}

export interface Journal {
  id: string;
  entry_number: string;
  reference_id: string;
  description: string;
  entry_date: string;
  reversal_of_id?: string;
  source_event_id?: string;
  created_at: string;
  lines: JournalLine[];
  total_debit: number;
  total_credit: number;
}

export interface TrialRow {
  code: string;
  name: string;
  type: string;
  normal_balance: string;
  debit: number;
  credit: number;
  balance: number;
}

export interface TrialBalance {
  as_of: string;
  rows: TrialRow[];
  total_debit: number;
  total_credit: number;
  balanced: boolean;
}

export interface StatementLine {
  code: string;
  name: string;
  amount: number;
}

export interface IncomeStatement {
  from: string;
  to: string;
  revenue: StatementLine[];
  expenses: StatementLine[];
  total_revenue: number;
  total_discounts: number;
  net_revenue: number;
  total_cogs: number;
  gross_profit: number;
  total_expenses: number;
  net_income: number;
}

export interface BalanceSheet {
  as_of: string;
  assets: StatementLine[];
  liabilities: StatementLine[];
  equity: StatementLine[];
  total_assets: number;
  total_liabilities: number;
  total_equity: number;
  retained_earnings: number;
  total_liabilities_and_equity: number;
  balanced: boolean;
}

export interface DailyRow {
  date: string;
  tx_count: number;
  gross_revenue: number;
  net_revenue: number;
  total_cogs: number;
  gross_profit: number;
}

export interface ReportSummary {
  days: number;
  tx_count: number;
  gross_revenue: number;
  net_revenue: number;
  total_cogs: number;
  gross_profit: number;
  avg_ticket: number;
  margin_bps: number;
}

export interface MenuMargin {
  menu_id: string;
  menu_name: string;
  qty_sold: number;
  revenue: number;
  cogs: number;
  gross_profit: number;
  margin_bps: number;
}

export interface Trace {
  id: string;
  event_id: string;
  trace_id: string;
  event_type: string;
  consumer_service: string;
  status: "RECEIVED" | "PROCESSED" | "FAILED" | "REPLAYED";
  latency_ms: number;
  error_message?: string;
  payload: unknown;
  created_at: string;
}

export interface ChaosFlags {
  [service: string]: boolean;
}

export interface OutboxEvent {
  id: string;
  event_id: string;
  event_type: string;
  status: string;
  retry_count: number;
  last_error: string;
  created_at: string;
  published_at?: string;
}

export interface CartLine {
  menu: MenuItem;
  qty: number;
}
