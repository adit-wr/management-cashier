"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { apiFetch, newClientTxID, query } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { formatDateTime, formatIDR, formatTime } from "@/lib/format";
import type { MenuItem, Shift, Transaction } from "@/lib/types";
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
  Segmented,
  Select,
  Spinner,
  Textarea,
  cx,
  useToast,
} from "@/components/ui";

type PaymentMethod = "CASH" | "QRIS";

interface CartEntry {
  menu: MenuItem;
  qty: number;
}

interface ReceiptState {
  transaction: Transaction;
  idempotent: boolean;
}

export default function PosPage() {
  const { session, outlet } = useAuth();
  const toast = useToast();

  const menu = useQuery<{ outlet_id: string; menu: MenuItem[] }>({
    queryKey: ["pos", "menu", outlet],
    queryFn: ({ signal }) =>
      apiFetch("pos", `/api/v1/menu${query({ outlet_id: outlet })}`, { signal }),
  });
  const shift = useQuery<{ shift: Shift | null; outlet_id: string }>({
    queryKey: ["pos", "shift", outlet],
    queryFn: ({ signal }) =>
      apiFetch("pos", `/api/v1/shifts/current${query({ outlet_id: outlet })}`, { signal }),
  });
  const recent = useQuery<{ transactions: Transaction[] }>({
    queryKey: ["pos", "transactions", outlet, { limit: 10 }],
    queryFn: ({ signal }) =>
      apiFetch("pos", `/api/v1/transactions${query({ outlet_id: outlet, limit: 10 })}`, { signal }),
  });

  const [cart, setCart] = useState<Record<string, CartEntry>>({});
  const [search, setSearch] = useState("");
  const [category, setCategory] = useState("All");
  const [payment, setPayment] = useState<PaymentMethod>("CASH");
  const [discount, setDiscount] = useState(0);
  const [tax, setTax] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [receipt, setReceipt] = useState<ReceiptState | null>(null);
  const [shiftModal, setShiftModal] = useState<"open" | "close" | null>(null);
  const [openingCash, setOpeningCash] = useState(500000);
  const [countedCash, setCountedCash] = useState(0);
  const [shiftNote, setShiftNote] = useState("");
  const [shiftBusy, setShiftBusy] = useState(false);
  const [voidTarget, setVoidTarget] = useState<Transaction | null>(null);
  const [voidReason, setVoidReason] = useState("");
  const clientTxID = useRef<string>(newClientTxID());

  useEffect(() => {
    setCart({});
    setDiscount(0);
    setTax(0);
  }, [outlet]);

  const items = useMemo(() => menu.data?.menu ?? [], [menu.data]);
  const categories = useMemo(() => {
    const set = new Set<string>();
    for (const item of items) set.add(item.category);
    return ["All", ...Array.from(set).sort()];
  }, [items]);

  const visibleItems = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return items.filter((item) => {
      if (category !== "All" && item.category !== category) return false;
      if (!needle) return true;
      return (
        item.name.toLowerCase().includes(needle) ||
        item.category.toLowerCase().includes(needle)
      );
    });
  }, [items, category, search]);

  const cartLines = useMemo(
    () =>
      Object.values(cart)
        .filter((entry) => entry.qty > 0)
        .sort((a, b) => a.menu.sort_order - b.menu.sort_order),
    [cart],
  );

  const subtotal = useMemo(
    () => cartLines.reduce((sum, line) => sum + line.menu.price * line.qty, 0),
    [cartLines],
  );
  const safeDiscount = Math.min(discount, subtotal);
  const total = Math.max(0, subtotal - safeDiscount + tax);
  const itemCount = cartLines.reduce((sum, line) => sum + line.qty, 0);
  const activeShift = shift.data?.shift ?? null;

  function addItem(item: MenuItem) {
    setCart((current) => {
      const existing = current[item.id];
      return {
        ...current,
        [item.id]: { menu: item, qty: (existing?.qty ?? 0) + 1 },
      };
    });
  }

  function changeQty(id: string, delta: number) {
    setCart((current) => {
      const existing = current[id];
      if (!existing) return current;
      const nextQty = existing.qty + delta;
      if (nextQty <= 0) {
        const next = { ...current };
        delete next[id];
        return next;
      }
      return { ...current, [id]: { ...existing, qty: nextQty } };
    });
  }

  function clearCart() {
    setCart({});
    setDiscount(0);
    setTax(0);
    clientTxID.current = newClientTxID();
  }

  async function checkout() {
    if (cartLines.length === 0 || !session) return;
    setSubmitting(true);
    setError(null);
    try {
      const response = await apiFetch<{
        transaction: Transaction;
        idempotent: boolean;
      }>("pos", "/api/v1/transactions", {
        method: "POST",
        body: {
          client_tx_id: clientTxID.current,
          outlet_id: outlet,
          shift_id: activeShift?.id ?? "",
          payment_method: payment,
          items: cartLines.map((line) => ({ menu_id: line.menu.id, qty: line.qty })),
          discount: safeDiscount,
          tax,
          cashier: session.name,
        },
      });
      setReceipt({ transaction: response.transaction, idempotent: response.idempotent });
      clearCart();
      void shift.refetch();
      void recent.refetch();
      toast.push(`Sale ${response.transaction.receipt_number} recorded`);
    } catch (checkoutError) {
      setError(checkoutError instanceof Error ? checkoutError.message : "Checkout failed");
    } finally {
      setSubmitting(false);
    }
  }

  async function submitShift() {
    setShiftBusy(true);
    setError(null);
    try {
      if (shiftModal === "open") {
        await apiFetch("pos", "/api/v1/shifts/open", {
          method: "POST",
          body: {
            outlet_id: outlet,
            opening_cash: openingCash,
            cashier: session?.name ?? "Cashier",
            note: shiftNote,
          },
        });
        toast.push("Shift opened");
      } else if (shiftModal === "close" && activeShift) {
        const response = await apiFetch<{ shift: Shift }>("pos", "/api/v1/shifts/close", {
          method: "POST",
          body: { shift_id: activeShift.id, counted_cash: countedCash, note: shiftNote },
        });
        const variance = response.shift.variance ?? 0;
        toast.push(
          variance === 0
            ? "Shift closed, cash matches"
            : `Shift closed with ${formatIDR(variance)} variance`,
          variance === 0 ? "ok" : "err",
        );
      }
      setShiftModal(null);
      setShiftNote("");
      void shift.refetch();
      void recent.refetch();
    } catch (shiftError) {
      setError(shiftError instanceof Error ? shiftError.message : "Shift action failed");
    } finally {
      setShiftBusy(false);
    }
  }

  async function voidSale() {
    if (!voidTarget) return;
    setShiftBusy(true);
    setError(null);
    try {
      await apiFetch("pos", `/api/v1/transactions/${voidTarget.id}/void`, {
        method: "POST",
        body: { reason: voidReason.trim() },
      });
      toast.push(`Receipt ${voidTarget.receipt_number} voided`);
      setVoidTarget(null);
      setVoidReason("");
      void recent.refetch();
      void shift.refetch();
    } catch (voidError) {
      setError(voidError instanceof Error ? voidError.message : "Void failed");
    } finally {
      setShiftBusy(false);
    }
  }

  const canVoid = session?.role === "OWNER" || session?.role === "FINANCE";

  return (
    <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_360px]">
      <div className="min-w-0 space-y-4">
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <div className="relative flex-1">
            <span className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-muted">
              <Icon name="search" size={14} />
            </span>
            <Input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Search menu"
              aria-label="Search menu"
              className="pl-8"
            />
          </div>
          <div className="flex items-center gap-2">
            <Badge tone={activeShift ? "ok" : "warn"}>
              <span className={cx("h-1.5 w-1.5 rounded-full", activeShift ? "bg-ok" : "bg-warn")} />
              {activeShift ? "Shift open" : "No shift"}
            </Badge>
            <Button
              size="sm"
              variant={activeShift ? "secondary" : "primary"}
              icon={activeShift ? "power" : "clock"}
              onClick={() => {
                setError(null);
                setShiftNote("");
                if (activeShift) {
                  setCountedCash(activeShift.opening_cash);
                  setShiftModal("close");
                } else {
                  setOpeningCash(500000);
                  setShiftModal("open");
                }
              }}
            >
              {activeShift ? "Close shift" : "Open shift"}
            </Button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-1">
          {categories.map((item) => (
            <button
              key={item}
              type="button"
              onClick={() => setCategory(item)}
              className={cx(
                "h-7 rounded-md border px-2.5 text-[12px] transition-colors",
                category === item
                  ? "border-ink bg-ink text-white"
                  : "border-hairline bg-white text-muted hover:border-hairlineStrong hover:text-ink",
              )}
            >
              {item}
            </button>
          ))}
          <span className="ml-auto font-mono text-[11px] tabular-nums text-muted">
            {visibleItems.length} items
          </span>
        </div>

        {menu.isPending ? (
          <Spinner label="Loading menu" />
        ) : menu.error ? (
          <Notice tone="err">{menu.error.message}</Notice>
        ) : visibleItems.length === 0 ? (
          <EmptyState
            icon="pos"
            title="No menu items"
            description="No active menu matches this filter for the selected outlet."
          />
        ) : (
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-4">
            {visibleItems.map((item) => {
              const inCart = cart[item.id]?.qty ?? 0;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => addItem(item)}
                  className={cx(
                    "group relative flex min-h-[92px] flex-col justify-between rounded-md border bg-white p-3 text-left transition-colors",
                    inCart > 0
                      ? "border-ink"
                      : "border-hairline hover:border-hairlineStrong hover:bg-surface/50",
                  )}
                >
                  <div>
                    <p className="text-[10px] uppercase tracking-[0.08em] text-muted">
                      {item.category}
                    </p>
                    <p className="mt-1 text-[13px] font-medium leading-snug text-ink">
                      {item.name}
                    </p>
                  </div>
                  <p className="mt-2 font-mono text-[13px] tabular-nums text-ink">
                    {formatIDR(item.price)}
                  </p>
                  {inCart > 0 ? (
                    <span className="absolute right-2 top-2 flex h-5 min-w-5 items-center justify-center rounded bg-ink px-1 font-mono text-[10px] font-medium text-white">
                      {inCart}
                    </span>
                  ) : null}
                </button>
              );
            })}
          </div>
        )}

        <Card>
          <CardHeader
            title="Recent receipts"
            description={`Latest sales at the selected outlet. ${canVoid ? "Void posts a reversing journal." : "Void requires owner or finance."}`}
            actions={
              <Button size="sm" variant="ghost" icon="refresh" onClick={() => void recent.refetch()}>
                Refresh
              </Button>
            }
          />
          {recent.isPending ? (
            <Spinner label="Loading receipts" />
          ) : recent.error ? (
            <div className="p-4">
              <Notice tone="err">{recent.error.message}</Notice>
            </div>
          ) : (recent.data?.transactions.length ?? 0) === 0 ? (
            <EmptyState icon="receipt" title="No receipts yet" description="Complete a sale to see it here." />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-[12px]">
                <thead>
                  <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                    <th className="px-4 py-2 font-medium">Receipt</th>
                    <th className="px-4 py-2 font-medium">Time</th>
                    <th className="px-4 py-2 font-medium">Cashier</th>
                    <th className="px-4 py-2 font-medium">Method</th>
                    <th className="px-4 py-2 text-right font-medium">Total</th>
                    <th className="px-4 py-2 font-medium">Status</th>
                    <th className="px-4 py-2" />
                  </tr>
                </thead>
                <tbody>
                  {(recent.data?.transactions ?? []).map((transaction) => (
                    <tr
                      key={transaction.id}
                      className="border-b border-hairline last:border-0 hover:bg-surface/60"
                    >
                      <td className="px-4 py-2 font-mono text-[11px] tabular-nums text-ink">
                        {transaction.receipt_number}
                      </td>
                      <td className="px-4 py-2 text-muted">{formatTime(transaction.created_at)}</td>
                      <td className="px-4 py-2 text-ink">{transaction.cashier}</td>
                      <td className="px-4 py-2 text-muted">{transaction.payment_method}</td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums text-ink">
                        {formatIDR(transaction.total_amount)}
                      </td>
                      <td className="px-4 py-2">
                        <Badge tone={transaction.status === "VOIDED" ? "err" : "ok"}>
                          {transaction.status === "VOIDED" ? "Voided" : "Paid"}
                        </Badge>
                      </td>
                      <td className="px-4 py-2 text-right">
                        {canVoid && transaction.status !== "VOIDED" ? (
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => {
                              setVoidReason("");
                              setVoidTarget(transaction);
                            }}
                          >
                            Void
                          </Button>
                        ) : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      </div>

      <div className="lg:sticky lg:top-[60px] lg:self-start">
        <Card>
          <CardHeader
            title="Current sale"
            description={`${itemCount} item${itemCount === 1 ? "" : "s"} · ${session?.name ?? "Cashier"}`}
            actions={
              cartLines.length > 0 ? (
                <Button size="sm" variant="ghost" icon="trash" onClick={clearCart}>
                  Clear
                </Button>
              ) : null
            }
          />
          <div className="max-h-[38vh] overflow-y-auto">
            {cartLines.length === 0 ? (
              <EmptyState
                icon="receipt"
                title="Cart is empty"
                description="Tap a menu item to start a sale."
              />
            ) : (
              <ul className="divide-y divide-hairline">
                {cartLines.map(({ menu: item, qty }) => (
                  <li key={item.id} className="px-4 py-2.5">
                    <div className="flex items-start justify-between gap-3">
                      <div className="min-w-0">
                        <p className="truncate text-[12px] font-medium text-ink">{item.name}</p>
                        <p className="mt-0.5 font-mono text-[11px] tabular-nums text-muted">
                          {formatIDR(item.price)} each
                        </p>
                      </div>
                      <p className="shrink-0 font-mono text-[12px] tabular-nums text-ink">
                        {formatIDR(item.price * qty)}
                      </p>
                    </div>
                    <div className="mt-2 flex items-center justify-between">
                      <div className="inline-flex items-center rounded-md border border-hairlineStrong">
                        <button
                          type="button"
                          onClick={() => changeQty(item.id, -1)}
                          aria-label={`Remove one ${item.name}`}
                          className="flex h-6 w-7 items-center justify-center text-muted hover:bg-surface hover:text-ink"
                        >
                          <Icon name="minus" size={12} />
                        </button>
                        <span className="flex h-6 w-8 items-center justify-center border-x border-hairlineStrong font-mono text-[12px] tabular-nums text-ink">
                          {qty}
                        </span>
                        <button
                          type="button"
                          onClick={() => changeQty(item.id, 1)}
                          aria-label={`Add one ${item.name}`}
                          className="flex h-6 w-7 items-center justify-center text-muted hover:bg-surface hover:text-ink"
                        >
                          <Icon name="plus" size={12} />
                        </button>
                      </div>
                      <button
                        type="button"
                        onClick={() => changeQty(item.id, -qty)}
                        aria-label={`Remove ${item.name}`}
                        className="rounded p-1 text-muted hover:bg-surface hover:text-err"
                      >
                        <Icon name="x" size={13} />
                      </button>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </div>

          <div className="space-y-3 border-t border-hairline p-4">
            {error ? <Notice tone="err">{error}</Notice> : null}

            <div className="grid grid-cols-2 gap-2">
              <Field label="Discount">
                <RupiahInput
                  value={discount}
                  onValueChange={setDiscount}
                  ariaLabel="Discount in rupiah"
                  disabled={cartLines.length === 0}
                />
              </Field>
              <Field label="Tax">
                <RupiahInput
                  value={tax}
                  onValueChange={setTax}
                  ariaLabel="Tax in rupiah"
                  disabled={cartLines.length === 0}
                />
              </Field>
            </div>

            <div className="space-y-1 border-t border-hairline pt-3 font-mono text-[12px] tabular-nums">
              <div className="flex justify-between text-muted">
                <span>Subtotal</span>
                <span className="text-ink">{formatIDR(subtotal)}</span>
              </div>
              {safeDiscount > 0 ? (
                <div className="flex justify-between text-muted">
                  <span>Discount</span>
                  <span className="text-ink">-{formatIDR(safeDiscount)}</span>
                </div>
              ) : null}
              {tax > 0 ? (
                <div className="flex justify-between text-muted">
                  <span>Tax</span>
                  <span className="text-ink">{formatIDR(tax)}</span>
                </div>
              ) : null}
              <div className="flex items-baseline justify-between border-t border-hairline pt-2">
                <span className="font-sans text-[11px] uppercase tracking-[0.08em] text-muted">
                  Total
                </span>
                <span className="text-[20px] font-medium tracking-[-0.02em] text-ink">
                  {formatIDR(total)}
                </span>
              </div>
            </div>

            <Segmented<PaymentMethod>
              value={payment}
              onChange={setPayment}
              options={[
                { value: "CASH", label: "Cash", icon: "cash" },
                { value: "QRIS", label: "QRIS", icon: "qris" },
              ]}
            />

            <Button
              variant="primary"
              className="h-9 w-full justify-between px-3"
              disabled={cartLines.length === 0 || submitting}
              onClick={() => void checkout()}
            >
              <span className="flex items-center gap-1.5">
                <Icon name="check" size={14} />
                {submitting ? "Posting sale" : "Charge"}
              </span>
              <span className="font-mono text-[13px] tabular-nums">{formatIDR(total)}</span>
            </Button>

            <p className="text-center text-[11px] text-muted">
              {activeShift
                ? `Shift opened ${formatDateTime(activeShift.opened_at)} · ${formatIDR(activeShift.opening_cash)} float`
                : "Open a shift to track cash and variance."}
            </p>
          </div>
        </Card>
      </div>

      <Modal
        open={receipt !== null}
        onClose={() => setReceipt(null)}
        title="Receipt"
        description={receipt ? `Posted ${formatDateTime(receipt.transaction.created_at)}` : undefined}
        width="max-w-sm"
        footer={
          <>
            <Button variant="ghost" icon="download" onClick={() => window.print()}>
              Print
            </Button>
            <Button variant="primary" onClick={() => setReceipt(null)}>
              New sale
            </Button>
          </>
        }
      >
        {receipt ? (
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <div>
                <p className="font-mono text-[13px] tabular-nums text-ink">
                  {receipt.transaction.receipt_number}
                </p>
                <p className="mt-0.5 text-[11px] text-muted">
                  {receipt.transaction.cashier} · {receipt.transaction.payment_method}
                </p>
              </div>
              {receipt.idempotent ? <Badge tone="warn">Idempotent replay</Badge> : <Badge tone="ok">Paid</Badge>}
            </div>
            <ul className="divide-y divide-hairline rounded-md border border-hairline">
              {(receipt.transaction.items ?? []).map((item) => (
                <li key={item.menu_id} className="flex justify-between gap-3 px-3 py-2 text-[12px]">
                  <span className="min-w-0">
                    <span className="block truncate text-ink">{item.menu_name}</span>
                    <span className="font-mono text-[11px] tabular-nums text-muted">
                      {item.qty} × {formatIDR(item.unit_price)}
                    </span>
                  </span>
                  <span className="shrink-0 font-mono tabular-nums text-ink">
                    {formatIDR(item.line_total)}
                  </span>
                </li>
              ))}
            </ul>
            <div className="space-y-1 font-mono text-[12px] tabular-nums">
              <div className="flex justify-between text-muted">
                <span>Subtotal</span>
                <span className="text-ink">{formatIDR(receipt.transaction.subtotal)}</span>
              </div>
              {receipt.transaction.discount > 0 ? (
                <div className="flex justify-between text-muted">
                  <span>Discount</span>
                  <span className="text-ink">-{formatIDR(receipt.transaction.discount)}</span>
                </div>
              ) : null}
              {receipt.transaction.tax > 0 ? (
                <div className="flex justify-between text-muted">
                  <span>Tax</span>
                  <span className="text-ink">{formatIDR(receipt.transaction.tax)}</span>
                </div>
              ) : null}
              <div className="flex justify-between border-t border-hairline pt-1.5 text-[14px]">
                <span className="font-sans text-muted">Total</span>
                <span className="text-ink">{formatIDR(receipt.transaction.total_amount)}</span>
              </div>
            </div>
            <p className="break-all font-mono text-[10px] leading-relaxed text-muted">
              trace {receipt.transaction.trace_id}
            </p>
          </div>
        ) : null}
      </Modal>

      <Modal
        open={shiftModal !== null}
        onClose={() => setShiftModal(null)}
        title={shiftModal === "open" ? "Open shift" : "Close shift"}
        description={
          shiftModal === "open"
            ? "Record the opening cash float for this outlet."
            : "Count the drawer. Variance is counted cash minus expected cash."
        }
        footer={
          <>
            <Button variant="ghost" onClick={() => setShiftModal(null)}>
              Cancel
            </Button>
            <Button variant="primary" disabled={shiftBusy} onClick={() => void submitShift()}>
              {shiftBusy ? "Saving" : shiftModal === "open" ? "Open shift" : "Close shift"}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          {shiftModal === "open" ? (
            <Field label="Opening cash">
              <RupiahInput value={openingCash} onValueChange={setOpeningCash} ariaLabel="Opening cash" />
            </Field>
          ) : (
            <>
              <div className="rounded-md border border-hairline bg-surface px-3 py-2 text-[12px]">
                <div className="flex justify-between">
                  <span className="text-muted">Opening float</span>
                  <span className="font-mono tabular-nums text-ink">
                    {formatIDR(activeShift?.opening_cash ?? 0)}
                  </span>
                </div>
                <div className="mt-1 flex justify-between">
                  <span className="text-muted">Cashier</span>
                  <span className="text-ink">{activeShift?.cashier ?? "—"}</span>
                </div>
              </div>
              <Field label="Counted cash">
                <RupiahInput value={countedCash} onValueChange={setCountedCash} ariaLabel="Counted cash" />
              </Field>
            </>
          )}
          <Field label="Note" hint="Optional. Stored with the shift record.">
            <Textarea
              value={shiftNote}
              onChange={(event) => setShiftNote(event.target.value)}
              placeholder="Handover notes"
              rows={2}
            />
          </Field>
        </div>
      </Modal>

      <Modal
        open={voidTarget !== null}
        onClose={() => setVoidTarget(null)}
        title="Void receipt"
        description={
          voidTarget
            ? `${voidTarget.receipt_number} · ${formatIDR(voidTarget.total_amount)}. This posts a reversing journal and restores stock.`
            : undefined
        }
        footer={
          <>
            <Button variant="ghost" onClick={() => setVoidTarget(null)}>
              Cancel
            </Button>
            <Button variant="danger" disabled={shiftBusy} onClick={() => void voidSale()}>
              {shiftBusy ? "Voiding" : "Void receipt"}
            </Button>
          </>
        }
      >
        <Field label="Reason">
          <Textarea
            value={voidReason}
            onChange={(event) => setVoidReason(event.target.value)}
            placeholder="Customer cancelled, wrong payment method, ..."
            rows={3}
          />
        </Field>
      </Modal>
    </div>
  );
}
