"use client";

import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { apiFetch, query } from "@/lib/api";
import { formatCompact, formatIDR, formatNumber, formatPercentFromBPS } from "@/lib/format";
import type { DailyRow, MenuMargin, ReportSummary } from "@/lib/types";
import {
  Badge,
  Button,
  Card,
  CardHeader,
  EmptyState,
  Notice,
  Spinner,
  Stat,
  cx,
} from "@/components/ui";

const RANGES = [7, 14, 30];

export default function ReportsPage() {
  const [days, setDays] = useState(14);

  const summary = useQuery<ReportSummary>({
    queryKey: ["reporting", "summary", days],
    queryFn: ({ signal }) =>
      apiFetch("reporting", `/api/v1/reports/summary${query({ days })}`, { signal }),
  });
  const daily = useQuery<{ days: number; rows: DailyRow[] }>({
    queryKey: ["reporting", "daily", days],
    queryFn: ({ signal }) =>
      apiFetch("reporting", `/api/v1/reports/daily${query({ days })}`, { signal }),
  });
  const margins = useQuery<{ menus: MenuMargin[] }>({
    queryKey: ["reporting", "menu-margins"],
    queryFn: ({ signal }) => apiFetch("reporting", "/api/v1/reports/menu-margins", { signal }),
  });

  const rows = useMemo(() => daily.data?.rows ?? [], [daily.data]);
  const maxRevenue = useMemo(
    () => Math.max(1, ...rows.map((row) => row.net_revenue)),
    [rows],
  );
  const totalTransactions = summary.data?.tx_count ?? 0;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1 rounded-md border border-hairlineStrong p-0.5">
          {RANGES.map((range) => (
            <button
              key={range}
              type="button"
              onClick={() => setDays(range)}
              className={cx(
                "h-7 rounded px-3 text-[12px] font-medium transition-colors",
                days === range ? "bg-ink text-white" : "text-muted hover:bg-surface hover:text-ink",
              )}
            >
              {range} days
            </button>
          ))}
        </div>
        <Button
          size="sm"
          variant="ghost"
          icon="refresh"
          onClick={() => {
            void summary.refetch();
            void daily.refetch();
            void margins.refetch();
          }}
        >
          Refresh
        </Button>
      </div>

      {summary.error ? <Notice tone="err">{summary.error.message}</Notice> : null}

      <Card>
        <div className="grid grid-cols-2 divide-hairline sm:grid-cols-5 sm:divide-x">
          <Stat label="Transactions" value={formatNumber(totalTransactions)} hint={`Last ${days} days`} />
          <Stat label="Gross revenue" value={formatIDR(summary.data?.gross_revenue ?? 0)} />
          <Stat label="Net revenue" value={formatIDR(summary.data?.net_revenue ?? 0)} />
          <Stat
            label="Gross profit"
            value={formatIDR(summary.data?.gross_profit ?? 0)}
            tone={(summary.data?.gross_profit ?? 0) >= 0 ? "ok" : "err"}
          />
          <Stat
            label="Avg ticket"
            value={formatIDR(summary.data?.avg_ticket ?? 0)}
            hint={`Margin ${formatPercentFromBPS(summary.data?.margin_bps ?? 0)}`}
          />
        </div>
      </Card>

      <Card>
        <CardHeader
          title="Daily net revenue"
          description="Projected from transaction events by the reporting consumer."
          actions={<Badge tone="neutral">IDR</Badge>}
        />
        {daily.isPending ? (
          <Spinner label="Loading daily series" />
        ) : daily.error ? (
          <div className="p-4">
            <Notice tone="err">{daily.error.message}</Notice>
          </div>
        ) : rows.length === 0 ? (
          <EmptyState icon="reports" title="No sales in this range" />
        ) : (
          <div className="px-4 py-4">
            <div className="relative h-[200px]">
              <div className="absolute inset-0 flex flex-col justify-between">
                {[100, 75, 50, 25, 0].map((tick) => (
                  <div key={tick} className="flex items-center gap-2">
                    <span className="w-10 text-right font-mono text-[10px] tabular-nums text-muted">
                      {tick === 0 ? "0" : formatCompact(Math.round((maxRevenue * tick) / 100))}
                    </span>
                    <span className="h-px flex-1 bg-hairline" />
                  </div>
                ))}
              </div>
              <div className="absolute bottom-0 left-12 right-0 top-0 flex items-end gap-[3px]">
                {rows.map((row) => {
                  const height = Math.max(2, (row.net_revenue / maxRevenue) * 100);
                  return (
                    <div
                      key={row.date}
                      className="group relative flex h-full flex-1 items-end"
                      title={`${row.date}\nNet ${formatIDR(row.net_revenue)}\nGross ${formatIDR(row.gross_revenue)}\nCOGS ${formatIDR(row.total_cogs)}\n${row.tx_count} transactions`}
                    >
                      <div
                        className="w-full rounded-t bg-ink transition-colors group-hover:bg-ink/70"
                        style={{ height: `${height}%` }}
                      />
                    </div>
                  );
                })}
              </div>
            </div>
            <div className="mt-2 flex justify-between pl-12 text-[10px] text-muted">
              <span>{rows[0]?.date.slice(5)}</span>
              <span>{rows[Math.floor(rows.length / 2)]?.date.slice(5)}</span>
              <span>{rows[rows.length - 1]?.date.slice(5)}</span>
            </div>
          </div>
        )}
      </Card>

      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
        <Card>
          <CardHeader title="Daily detail" description="Revenue, cost of goods, and profit per day." />
          {daily.isPending ? (
            <Spinner label="Loading" />
          ) : rows.length === 0 ? (
            <EmptyState icon="reports" title="No daily rows" />
          ) : (
            <div className="max-h-[360px] overflow-x-auto overflow-y-auto">
              <table className="w-full text-left text-[12px]">
                <thead className="sticky top-0 bg-white">
                  <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                    <th className="px-4 py-2 font-medium">Date</th>
                    <th className="px-4 py-2 text-right font-medium">Tx</th>
                    <th className="px-4 py-2 text-right font-medium">Gross</th>
                    <th className="px-4 py-2 text-right font-medium">Net</th>
                    <th className="px-4 py-2 text-right font-medium">COGS</th>
                    <th className="px-4 py-2 text-right font-medium">Profit</th>
                  </tr>
                </thead>
                <tbody>
                  {[...rows].reverse().map((row) => (
                    <tr key={row.date} className="border-b border-hairline last:border-0 hover:bg-surface/60">
                      <td className="px-4 py-1.5 font-mono text-[11px] tabular-nums text-ink">{row.date}</td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-muted">
                        {formatNumber(row.tx_count)}
                      </td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-muted">
                        {formatIDR(row.gross_revenue)}
                      </td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-ink">
                        {formatIDR(row.net_revenue)}
                      </td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-muted">
                        {formatIDR(row.total_cogs)}
                      </td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-ink">
                        {formatIDR(row.gross_profit)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>

        <Card>
          <CardHeader
            title="Menu margins"
            description="Projected quantity, revenue, and COGS per menu."
          />
          {margins.isPending ? (
            <Spinner label="Loading menu margins" />
          ) : margins.error ? (
            <div className="p-4">
              <Notice tone="err">{margins.error.message}</Notice>
            </div>
          ) : (margins.data?.menus.length ?? 0) === 0 ? (
            <EmptyState icon="scale" title="No menu data" />
          ) : (
            <div className="max-h-[360px] overflow-x-auto overflow-y-auto">
              <table className="w-full text-left text-[12px]">
                <thead className="sticky top-0 bg-white">
                  <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                    <th className="px-4 py-2 font-medium">Menu</th>
                    <th className="px-4 py-2 text-right font-medium">Qty</th>
                    <th className="px-4 py-2 text-right font-medium">Revenue</th>
                    <th className="px-4 py-2 text-right font-medium">Profit</th>
                    <th className="px-4 py-2 text-right font-medium">Margin</th>
                  </tr>
                </thead>
                <tbody>
                  {(margins.data?.menus ?? []).map((menu) => (
                    <tr key={menu.menu_id} className="border-b border-hairline last:border-0 hover:bg-surface/60">
                      <td className="px-4 py-1.5 text-ink">{menu.menu_name}</td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-muted">
                        {formatNumber(menu.qty_sold)}
                      </td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-muted">
                        {formatIDR(menu.revenue)}
                      </td>
                      <td className="px-4 py-1.5 text-right font-mono tabular-nums text-ink">
                        {formatIDR(menu.gross_profit)}
                      </td>
                      <td className="px-4 py-1.5">
                        <div className="flex items-center justify-end gap-2">
                          <span className="h-1.5 w-16 overflow-hidden rounded bg-surface2">
                            <span
                              className="block h-full rounded bg-ink"
                              style={{ width: `${Math.max(0, Math.min(100, menu.margin_bps / 100))}%` }}
                            />
                          </span>
                          <span className="w-12 text-right font-mono text-[11px] tabular-nums text-ink">
                            {formatPercentFromBPS(menu.margin_bps)}
                          </span>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}
