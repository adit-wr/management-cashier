"use client";

import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { apiFetch, query } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import {
  firstOfMonthISO,
  formatDate,
  formatIDR,
  formatPercentFromBPS,
  todayISO,
} from "@/lib/format";
import type {
  Account,
  BalanceSheet,
  IncomeStatement,
  Journal,
  TrialBalance,
} from "@/lib/types";
import {
  Badge,
  Button,
  Card,
  CardHeader,
  EmptyState,
  Field,
  Icon,
  Input,
  Modal,
  Notice,
  RupiahInput,
  Select,
  Spinner,
  Stat,
  cx,
  useToast,
} from "@/components/ui";

type Tab = "journals" | "trial" | "income" | "balance";

interface DraftLine {
  account_code: string;
  debit: number;
  credit: number;
}

export default function LedgerPage() {
  const { session } = useAuth();
  const toast = useToast();
  const canPost = session?.role === "OWNER" || session?.role === "FINANCE";

  const [tab, setTab] = useState<Tab>("journals");
  const [asOf, setAsOf] = useState(todayISO());
  const [from, setFrom] = useState(firstOfMonthISO());
  const [to, setTo] = useState(todayISO());

  const accounts = useQuery<{ accounts: Account[] }>({
    queryKey: ["ledger", "accounts"],
    queryFn: ({ signal }) => apiFetch("ledger", "/api/v1/accounts", { signal }),
  });
  const journals = useQuery<{ journals: Journal[] }>({
    queryKey: ["ledger", "journals", { limit: 50 }],
    queryFn: ({ signal }) => apiFetch("ledger", "/api/v1/journals?limit=50", { signal }),
  });
  const trial = useQuery<TrialBalance>({
    queryKey: ["ledger", "trial-balance", asOf],
    queryFn: ({ signal }) =>
      apiFetch("ledger", `/api/v1/trial-balance${query({ as_of: asOf })}`, { signal }),
  });
  const income = useQuery<IncomeStatement>({
    queryKey: ["ledger", "income-statement", from, to],
    queryFn: ({ signal }) =>
      apiFetch("ledger", `/api/v1/income-statement${query({ from, to })}`, { signal }),
  });
  const balance = useQuery<BalanceSheet>({
    queryKey: ["ledger", "balance-sheet", asOf],
    queryFn: ({ signal }) =>
      apiFetch("ledger", `/api/v1/balance-sheet${query({ as_of: asOf })}`, { signal }),
  });

  const accountMap = useMemo(() => {
    const map = new Map<string, Account>();
    for (const account of accounts.data?.accounts ?? []) map.set(account.code, account);
    return map;
  }, [accounts.data]);

  const [expanded, setExpanded] = useState<string | null>(null);
  const [journalOpen, setJournalOpen] = useState(false);
  const [description, setDescription] = useState("");
  const [reference, setReference] = useState("");
  const [entryDate, setEntryDate] = useState(todayISO());
  const [draft, setDraft] = useState<DraftLine[]>([
    { account_code: "", debit: 0, credit: 0 },
    { account_code: "", debit: 0, credit: 0 },
  ]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const draftDebit = draft.reduce((sum, line) => sum + line.debit, 0);
  const draftCredit = draft.reduce((sum, line) => sum + line.credit, 0);
  const draftBalanced = draftDebit === draftCredit && draftDebit > 0;

  function reloadAll() {
    void journals.refetch();
    void trial.refetch();
    void income.refetch();
    void balance.refetch();
  }

  async function postJournal() {
    setBusy(true);
    setError(null);
    try {
      await apiFetch("ledger", "/api/v1/journals", {
        method: "POST",
        body: {
          description,
          reference_id: reference,
          entry_date: entryDate,
          lines: draft
            .filter((line) => line.account_code && (line.debit > 0 || line.credit > 0))
            .map((line) => ({
              account_code: line.account_code,
              debit: line.debit,
              credit: line.credit,
            })),
        },
      });
      toast.push("Journal posted");
      setJournalOpen(false);
      setDescription("");
      setReference("");
      setDraft([
        { account_code: "", debit: 0, credit: 0 },
        { account_code: "", debit: 0, credit: 0 },
      ]);
      reloadAll();
    } catch (postError) {
      setError(postError instanceof Error ? postError.message : "Cannot post journal");
    } finally {
      setBusy(false);
    }
  }

  const tabs: Array<{ id: Tab; label: string }> = [
    { id: "journals", label: "Journals" },
    { id: "trial", label: "Trial balance" },
    { id: "income", label: "Income statement" },
    { id: "balance", label: "Balance sheet" },
  ];

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1">
          {tabs.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => setTab(item.id)}
              className={cx(
                "h-8 rounded-md border px-2.5 text-[12px] transition-colors",
                tab === item.id
                  ? "border-ink bg-ink text-white"
                  : "border-hairline bg-white text-muted hover:border-hairlineStrong hover:text-ink",
              )}
            >
              {item.label}
            </button>
          ))}
        </div>
        <div className="flex items-center gap-1.5">
          <Button size="sm" variant="ghost" icon="refresh" onClick={reloadAll}>
            Refresh
          </Button>
          {canPost ? (
            <Button size="sm" variant="primary" icon="plus" onClick={() => setJournalOpen(true)}>
              Journal
            </Button>
          ) : null}
        </div>
      </div>

      {tab === "journals" ? (
        <Card>
          <CardHeader
            title="General journal"
            description="Append-only double-entry entries. Reversals reference the original entry."
            actions={<Badge tone="neutral">{journals.data?.journals.length ?? 0} entries</Badge>}
          />
          {journals.isPending ? (
            <Spinner label="Loading journals" />
          ) : journals.error ? (
            <div className="p-4">
              <Notice tone="err">{journals.error.message}</Notice>
            </div>
          ) : (journals.data?.journals.length ?? 0) === 0 ? (
            <EmptyState icon="book" title="No journals yet" description="Complete a sale to auto-post revenue and COGS." />
          ) : (
            <ul className="divide-y divide-hairline">
              {(journals.data?.journals ?? []).map((journal) => {
                const open = expanded === journal.id;
                return (
                  <li key={journal.id}>
                    <button
                      type="button"
                      onClick={() => setExpanded(open ? null : journal.id)}
                      className="flex w-full items-center gap-3 px-4 py-2.5 text-left hover:bg-surface/60"
                    >
                      <Icon
                        name="arrow"
                        size={13}
                        className={cx("shrink-0 text-muted transition-transform", open && "rotate-90")}
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-mono text-[11px] tabular-nums text-ink">
                            {journal.entry_number}
                          </span>
                          <span className="text-[12px] text-ink">{journal.description}</span>
                          {journal.reversal_of_id ? <Badge tone="warn">Reversal</Badge> : null}
                        </div>
                        <p className="mt-0.5 text-[11px] text-muted">
                          {formatDate(journal.entry_date)} · ref {journal.reference_id || "—"}
                        </p>
                      </div>
                      <span className="shrink-0 font-mono text-[12px] tabular-nums text-ink">
                        {formatIDR(journal.total_debit)}
                      </span>
                    </button>
                    {open ? (
                      <div className="border-t border-hairline bg-surface/40 px-4 py-2">
                        <table className="w-full text-left text-[12px]">
                          <thead>
                            <tr className="text-[10px] uppercase tracking-[0.08em] text-muted">
                              <th className="py-1 font-medium">Account</th>
                              <th className="py-1 text-right font-medium">Debit</th>
                              <th className="py-1 text-right font-medium">Credit</th>
                            </tr>
                          </thead>
                          <tbody>
                            {journal.lines.map((line, index) => (
                              <tr key={`${line.account_code}-${index}`}>
                                <td className="py-1 text-ink">
                                  <span className="font-mono text-[11px] text-muted">
                                    {line.account_code}
                                  </span>{" "}
                                  {accountMap.get(line.account_code)?.name ?? "Unknown account"}
                                </td>
                                <td className="py-1 text-right font-mono tabular-nums text-ink">
                                  {line.debit > 0 ? formatIDR(line.debit) : "—"}
                                </td>
                                <td className="py-1 text-right font-mono tabular-nums text-ink">
                                  {line.credit > 0 ? formatIDR(line.credit) : "—"}
                                </td>
                              </tr>
                            ))}
                          </tbody>
                          <tfoot>
                            <tr className="border-t border-hairlineStrong">
                              <td className="py-1 text-[11px] uppercase tracking-[0.08em] text-muted">
                                Total
                              </td>
                              <td className="py-1 text-right font-mono tabular-nums text-ink">
                                {formatIDR(journal.total_debit)}
                              </td>
                              <td className="py-1 text-right font-mono tabular-nums text-ink">
                                {formatIDR(journal.total_credit)}
                              </td>
                            </tr>
                          </tfoot>
                        </table>
                        {journal.source_event_id ? (
                          <p className="mt-1.5 break-all font-mono text-[10px] text-muted">
                            source event {journal.source_event_id}
                          </p>
                        ) : null}
                      </div>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          )}
        </Card>
      ) : null}

      {tab === "trial" ? (
        <Card>
          <CardHeader
            title="Trial balance"
            description="Debits must equal credits across all accounts."
            actions={
              <div className="flex items-center gap-1.5">
                <Input
                  type="date"
                  value={asOf}
                  onChange={(event) => setAsOf(event.target.value)}
                  className="h-7 w-[136px] text-[12px]"
                  aria-label="As of date"
                />
                <Badge tone={trial.data?.balanced ? "ok" : "err"}>
                  {trial.data?.balanced ? "Balanced" : "Out of balance"}
                </Badge>
              </div>
            }
          />
          {trial.isPending ? (
            <Spinner label="Building trial balance" />
          ) : trial.error ? (
            <div className="p-4">
              <Notice tone="err">{trial.error.message}</Notice>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-[12px]">
                <thead>
                  <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                    <th className="px-4 py-2 font-medium">Code</th>
                    <th className="px-4 py-2 font-medium">Account</th>
                    <th className="px-4 py-2 font-medium">Type</th>
                    <th className="px-4 py-2 text-right font-medium">Debit</th>
                    <th className="px-4 py-2 text-right font-medium">Credit</th>
                    <th className="px-4 py-2 text-right font-medium">Balance</th>
                  </tr>
                </thead>
                <tbody>
                  {(trial.data?.rows ?? []).map((row) => (
                    <tr key={row.code} className="border-b border-hairline last:border-0 hover:bg-surface/60">
                      <td className="px-4 py-1.5 font-mono text-[11px] text-muted">{row.code}</td>
                      <td className="px-4 py-1.5 text-ink">{row.name}</td>
                      <td className="px-4 py-1.5 text-[11px] text-muted">{row.type}</td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-ink">
                        {row.debit > 0 ? formatIDR(row.debit) : "—"}
                      </td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-ink">
                        {row.credit > 0 ? formatIDR(row.credit) : "—"}
                      </td>
                      <td
                        className={cx(
                          "px-4 py-1.5 text-right font-mono tabular-nums",
                          row.balance < 0 ? "text-muted" : "text-ink",
                        )}
                      >
                        {formatIDR(row.balance)}
                      </td>
                    </tr>
                  ))}
                </tbody>
                <tfoot>
                  <tr className="border-t border-hairlineStrong">
                    <td className="px-4 py-2 text-[11px] uppercase tracking-[0.08em] text-muted" colSpan={3}>
                      Total
                    </td>
                    <td className="px-4 py-2 text-right font-mono tabular-nums text-ink">
                      {formatIDR(trial.data?.total_debit ?? 0)}
                    </td>
                    <td className="px-4 py-2 text-right font-mono tabular-nums text-ink">
                      {formatIDR(trial.data?.total_credit ?? 0)}
                    </td>
                    <td className="px-4 py-2 text-right font-mono tabular-nums text-muted">
                      {formatIDR((trial.data?.total_debit ?? 0) - (trial.data?.total_credit ?? 0))}
                    </td>
                  </tr>
                </tfoot>
              </table>
            </div>
          )}
        </Card>
      ) : null}

      {tab === "income" ? (
        <div className="space-y-4">
          <Card>
            <div className="flex flex-wrap items-end gap-2 px-4 py-3">
              <Field label="From" className="w-[150px]">
                <Input type="date" value={from} onChange={(event) => setFrom(event.target.value)} />
              </Field>
              <Field label="To" className="w-[150px]">
                <Input type="date" value={to} onChange={(event) => setTo(event.target.value)} />
              </Field>
              <div className="ml-auto">
                <Badge tone="neutral">{income.data ? `${income.data.from} to ${income.data.to}` : "—"}</Badge>
              </div>
            </div>
            <div className="grid grid-cols-2 divide-hairline border-t border-hairline sm:grid-cols-4 sm:divide-x">
              <Stat label="Net revenue" value={formatIDR(income.data?.net_revenue ?? 0)} />
              <Stat label="COGS" value={formatIDR(income.data?.total_cogs ?? 0)} />
              <Stat label="Gross profit" value={formatIDR(income.data?.gross_profit ?? 0)} />
              <Stat
                label="Net income"
                value={formatIDR(income.data?.net_income ?? 0)}
                tone={(income.data?.net_income ?? 0) >= 0 ? "ok" : "err"}
              />
            </div>
          </Card>

          {income.isPending ? (
            <Spinner label="Building income statement" />
          ) : income.error ? (
            <Notice tone="err">{income.error.message}</Notice>
          ) : (
            <div className="grid gap-4 lg:grid-cols-2">
              <Card>
                <CardHeader title="Revenue" description="Credits net of discounts." />
                <StatementRows lines={income.data?.revenue ?? []} />
                <div className="flex justify-between border-t border-hairline px-4 py-2 text-[12px]">
                  <span className="text-muted">Gross revenue</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(income.data?.total_revenue ?? 0)}
                  </span>
                </div>
                <div className="flex justify-between px-4 py-2 text-[12px]">
                  <span className="text-muted">Discounts</span>
                  <span className="font-mono tabular-nums text-ink">
                    -{formatIDR(income.data?.total_discounts ?? 0)}
                  </span>
                </div>
                <div className="flex justify-between border-t border-hairline px-4 py-2 text-[12px]">
                  <span className="font-medium text-ink">Net revenue</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(income.data?.net_revenue ?? 0)}
                  </span>
                </div>
              </Card>

              <Card>
                <CardHeader title="Expenses" description="Cost of goods sold and operating costs." />
                <StatementRows lines={income.data?.expenses ?? []} />
                <div className="flex justify-between border-t border-hairline px-4 py-2 text-[12px]">
                  <span className="text-muted">Total expenses</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(income.data?.total_expenses ?? 0)}
                  </span>
                </div>
                <div className="flex justify-between border-t border-hairline px-4 py-2 text-[12px]">
                  <span className="font-medium text-ink">Net income</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(income.data?.net_income ?? 0)}
                  </span>
                </div>
                <p className="px-4 py-2 text-[11px] text-muted">
                  Gross margin{" "}
                  {formatPercentFromBPS(
                    income.data && income.data.net_revenue > 0
                      ? Math.round((income.data.gross_profit * 10000) / income.data.net_revenue)
                      : 0,
                  )}
                </p>
              </Card>
            </div>
          )}
        </div>
      ) : null}

      {tab === "balance" ? (
        <div className="space-y-4">
          <Card>
            <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3">
              <div className="flex items-center gap-2">
                <Field label="As of" className="w-[150px]">
                  <Input type="date" value={asOf} onChange={(event) => setAsOf(event.target.value)} />
                </Field>
                <Badge tone={balance.data?.balanced ? "ok" : "err"} className="mt-4">
                  {balance.data?.balanced ? "Balanced" : "Out of balance"}
                </Badge>
              </div>
              <div className="grid grid-cols-3 gap-4 text-right">
                <div>
                  <p className="text-[10px] uppercase tracking-[0.08em] text-muted">Assets</p>
                  <p className="font-mono text-[13px] tabular-nums text-ink">
                    {formatIDR(balance.data?.total_assets ?? 0)}
                  </p>
                </div>
                <div>
                  <p className="text-[10px] uppercase tracking-[0.08em] text-muted">Liabilities</p>
                  <p className="font-mono text-[13px] tabular-nums text-ink">
                    {formatIDR(balance.data?.total_liabilities ?? 0)}
                  </p>
                </div>
                <div>
                  <p className="text-[10px] uppercase tracking-[0.08em] text-muted">Equity</p>
                  <p className="font-mono text-[13px] tabular-nums text-ink">
                    {formatIDR(balance.data?.total_equity ?? 0)}
                  </p>
                </div>
              </div>
            </div>
          </Card>

          {balance.isPending ? (
            <Spinner label="Building balance sheet" />
          ) : balance.error ? (
            <Notice tone="err">{balance.error.message}</Notice>
          ) : (
            <div className="grid gap-4 lg:grid-cols-2">
              <Card>
                <CardHeader title="Assets" />
                <StatementRows lines={balance.data?.assets ?? []} />
                <div className="flex justify-between border-t border-hairline px-4 py-2 text-[12px]">
                  <span className="font-medium text-ink">Total assets</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(balance.data?.total_assets ?? 0)}
                  </span>
                </div>
              </Card>
              <Card>
                <CardHeader title="Liabilities and equity" />
                <StatementRows lines={balance.data?.liabilities ?? []} />
                <StatementRows lines={balance.data?.equity ?? []} />
                <div className="flex justify-between border-t border-hairline px-4 py-2 text-[12px]">
                  <span className="text-muted">Retained earnings</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(balance.data?.retained_earnings ?? 0)}
                  </span>
                </div>
                <div className="flex justify-between border-t border-hairline px-4 py-2 text-[12px]">
                  <span className="font-medium text-ink">Total liabilities and equity</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(balance.data?.total_liabilities_and_equity ?? 0)}
                  </span>
                </div>
              </Card>
            </div>
          )}
        </div>
      ) : null}

      <Modal
        open={journalOpen}
        onClose={() => setJournalOpen(false)}
        title="Post manual journal"
        description="At least two lines. Debits must equal credits. Entries are immutable."
        width="max-w-2xl"
        footer={
          <>
            <span
              className={cx(
                "mr-auto font-mono text-[11px] tabular-nums",
                draftBalanced ? "text-ok" : "text-muted",
              )}
            >
              Dr {formatIDR(draftDebit)} · Cr {formatIDR(draftCredit)}
            </span>
            <Button variant="ghost" onClick={() => setJournalOpen(false)}>
              Cancel
            </Button>
            <Button
              variant="primary"
              disabled={busy || !draftBalanced}
              onClick={() => void postJournal()}
            >
              {busy ? "Posting" : "Post journal"}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          {error ? <Notice tone="err">{error}</Notice> : null}
          <div className="grid grid-cols-2 gap-2">
            <Field label="Description">
              <Input
                value={description}
                onChange={(event) => setDescription(event.target.value)}
                placeholder="Petty cash top up"
              />
            </Field>
            <Field label="Reference">
              <Input
                value={reference}
                onChange={(event) => setReference(event.target.value)}
                placeholder="Optional external reference"
              />
            </Field>
          </div>
          <Field label="Entry date" className="w-[170px]">
            <Input type="date" value={entryDate} onChange={(event) => setEntryDate(event.target.value)} />
          </Field>

          <div className="rounded-md border border-hairline">
            <table className="w-full text-left text-[12px]">
              <thead>
                <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                  <th className="px-2 py-1.5 font-medium">Account</th>
                  <th className="w-32 px-2 py-1.5 font-medium">Debit</th>
                  <th className="w-32 px-2 py-1.5 font-medium">Credit</th>
                  <th className="w-9 px-2 py-1.5" />
                </tr>
              </thead>
              <tbody>
                {draft.map((line, index) => (
                  <tr key={index} className="border-b border-hairline last:border-0">
                    <td className="px-2 py-1.5">
                      <Select
                        value={line.account_code}
                        onChange={(event) =>
                          setDraft((current) =>
                            current.map((item, itemIndex) =>
                              itemIndex === index
                                ? { ...item, account_code: event.target.value }
                                : item,
                            ),
                          )
                        }
                        className="h-7 text-[12px]"
                      >
                        <option value="">Select account</option>
                        {(accounts.data?.accounts ?? []).map((account) => (
                          <option key={account.code} value={account.code}>
                            {account.code} · {account.name}
                          </option>
                        ))}
                      </Select>
                    </td>
                    <td className="px-2 py-1.5">
                      <RupiahInput
                        value={line.debit}
                        onValueChange={(value) =>
                          setDraft((current) =>
                            current.map((item, itemIndex) =>
                              itemIndex === index
                                ? { ...item, debit: value, credit: value > 0 ? 0 : item.credit }
                                : item,
                            ),
                          )
                        }
                        ariaLabel={`Debit line ${index + 1}`}
                      />
                    </td>
                    <td className="px-2 py-1.5">
                      <RupiahInput
                        value={line.credit}
                        onValueChange={(value) =>
                          setDraft((current) =>
                            current.map((item, itemIndex) =>
                              itemIndex === index
                                ? { ...item, credit: value, debit: value > 0 ? 0 : item.debit }
                                : item,
                            ),
                          )
                        }
                        ariaLabel={`Credit line ${index + 1}`}
                      />
                    </td>
                    <td className="px-2 py-1.5">
                      <button
                        type="button"
                        aria-label="Remove line"
                        disabled={draft.length <= 2}
                        onClick={() => setDraft((current) => current.filter((_, i) => i !== index))}
                        className="rounded p-1 text-muted hover:bg-surface hover:text-err disabled:opacity-30"
                      >
                        <Icon name="x" size={13} />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <Button
            size="sm"
            variant="secondary"
            icon="plus"
            onClick={() =>
              setDraft((current) => [...current, { account_code: "", debit: 0, credit: 0 }])
            }
          >
            Add line
          </Button>
        </div>
      </Modal>
    </div>
  );
}

function StatementRows({ lines }: { lines: Array<{ code: string; name: string; amount: number }> }) {
  if (lines.length === 0) {
    return <p className="px-4 py-3 text-[12px] text-muted">No activity in this period.</p>;
  }
  return (
    <ul className="divide-y divide-hairline">
      {lines.map((line) => (
        <li key={line.code} className="flex items-center justify-between gap-3 px-4 py-1.5 text-[12px]">
          <span className="min-w-0 truncate text-ink">
            <span className="mr-1.5 font-mono text-[11px] text-muted">{line.code}</span>
            {line.name}
          </span>
          <span className="shrink-0 font-mono tabular-nums text-ink">{formatIDR(line.amount)}</span>
        </li>
      ))}
    </ul>
  );
}
