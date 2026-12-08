"use client";

import { useQuery } from "@tanstack/react-query";
import { Fragment, useMemo, useState } from "react";
import { apiFetch } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { formatDateTime, relativeTime } from "@/lib/format";
import type { ChaosFlags, Trace } from "@/lib/types";
import {
  Badge,
  Button,
  Card,
  CardHeader,
  EmptyState,
  Icon,
  Input,
  Modal,
  Notice,
  Spinner,
  cx,
  useToast,
} from "@/components/ui";

const SERVICES = ["inventory-service", "ledger-service", "reporting-service"];

const SERVICE_LABELS: Record<string, string> = {
  "inventory-service": "Inventory",
  "ledger-service": "Ledger",
  "reporting-service": "Reporting",
};

function statusTone(status: Trace["status"]): "ok" | "err" | "warn" | "neutral" {
  switch (status) {
    case "PROCESSED":
      return "ok";
    case "FAILED":
      return "err";
    case "REPLAYED":
      return "warn";
    default:
      return "neutral";
  }
}

interface ReplayResult {
  service: string;
  ok: boolean;
  status: number;
  error?: string;
}

export default function InspectorPage() {
  const { session } = useAuth();
  const toast = useToast();
  const canChaos = session?.role === "OWNER";
  const canReplay = session?.role === "OWNER" || session?.role === "FINANCE";

  const [auto, setAuto] = useState(true);

  const chaos = useQuery<{ chaos: ChaosFlags }>({
    queryKey: ["reporting", "chaos"],
    queryFn: ({ signal }) => apiFetch("reporting", "/api/v1/chaos", { signal }),
  });
  const traces = useQuery<{ traces: Trace[] }>({
    queryKey: ["reporting", "traces", { limit: 120 }],
    queryFn: ({ signal }) =>
      apiFetch("reporting", "/api/v1/inspector/traces?limit=120", { signal }),
    refetchInterval: auto ? 5000 : false,
  });

  const [statusFilter, setStatusFilter] = useState("ALL");
  const [traceFilter, setTraceFilter] = useState("");
  const [expanded, setExpanded] = useState<string | null>(null);
  const [replayTarget, setReplayTarget] = useState<Trace | null>(null);
  const [replayResults, setReplayResults] = useState<ReplayResult[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const filtered = useMemo(() => {
    const needle = traceFilter.trim().toLowerCase();
    return (traces.data?.traces ?? []).filter((trace) => {
      if (statusFilter !== "ALL" && trace.status !== statusFilter) return false;
      if (!needle) return true;
      return (
        trace.trace_id.toLowerCase().includes(needle) ||
        trace.event_type.toLowerCase().includes(needle) ||
        trace.consumer_service.toLowerCase().includes(needle)
      );
    });
  }, [traces.data, statusFilter, traceFilter]);

  async function toggleChaos(service: string, down: boolean) {
    setBusy(true);
    setError(null);
    try {
      await apiFetch("reporting", "/api/v1/chaos", {
        method: "POST",
        body: { service, down },
      });
      toast.push(`${SERVICE_LABELS[service] ?? service} ${down ? "failing" : "recovered"}`, down ? "err" : "ok");
      void chaos.refetch();
    } catch (toggleError) {
      setError(toggleError instanceof Error ? toggleError.message : "Cannot toggle chaos switch");
    } finally {
      setBusy(false);
    }
  }

  async function replay() {
    if (!replayTarget) return;
    setBusy(true);
    setError(null);
    setReplayResults(null);
    try {
      const response = await apiFetch<{ results: ReplayResult[] }>(
        "reporting",
        `/api/v1/inspector/replay/${replayTarget.trace_id}`,
        { method: "POST" },
      );
      setReplayResults(response.results);
      toast.push("Replay dispatched to all consumers");
      void traces.refetch();
    } catch (replayError) {
      setError(replayError instanceof Error ? replayError.message : "Replay failed");
    } finally {
      setBusy(false);
    }
  }

  const failedCount = (traces.data?.traces ?? []).filter((trace) => trace.status === "FAILED").length;

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="Chaos switches"
          description="Force a consumer to fail its next event. Used to demonstrate outbox retry, tracing, and replay."
          actions={
            <Badge tone={failedCount > 0 ? "err" : "ok"}>
              {failedCount} failed trace{failedCount === 1 ? "" : "s"}
            </Badge>
          }
        />
        <div className="grid gap-px bg-hairline sm:grid-cols-3">
          {SERVICES.map((service) => {
            const down = chaos.data?.chaos?.[service] ?? false;
            return (
              <div key={service} className="flex items-center justify-between gap-3 bg-white px-4 py-3">
                <div>
                  <p className="text-[12px] font-medium text-ink">{SERVICE_LABELS[service] ?? service}</p>
                  <p className="mt-0.5 font-mono text-[10px] text-muted">{service}</p>
                </div>
                <button
                  type="button"
                  role="switch"
                  aria-checked={down}
                  aria-label={`Toggle failure for ${service}`}
                  disabled={!canChaos || busy || chaos.isPending}
                  onClick={() => void toggleChaos(service, !down)}
                  className="flex h-11 w-11 items-center justify-center disabled:opacity-40"
                >
                  <span
                    className={cx(
                      "relative h-5 w-9 rounded-full border transition-colors",
                      down ? "border-err bg-err" : "border-hairlineStrong bg-surface2",
                    )}
                  >
                    <span
                      className={cx(
                        "absolute top-0.5 h-3.5 w-3.5 rounded-full bg-white transition-transform",
                        down ? "translate-x-[18px]" : "translate-x-0.5",
                      )}
                    />
                  </span>
                </button>
              </div>
            );
          })}
        </div>
        {!canChaos ? (
          <p className="border-t border-hairline px-4 py-2 text-[11px] text-muted">
            Switch to the owner role to change chaos switches.
          </p>
        ) : null}
      </Card>

      {error ? <Notice tone="err">{error}</Notice> : null}

      <Card>
        <CardHeader
          title="Event traces"
          description="Every consumer records an outcome for each transaction event."
          actions={
            <div className="flex items-center gap-1.5">
              <label className="flex items-center gap-1.5 text-[11px] text-muted">
                <input
                  type="checkbox"
                  checked={auto}
                  onChange={(event) => setAuto(event.target.checked)}
                  className="h-3 w-3 accent-ink"
                />
                Auto
              </label>
              <Button size="sm" variant="ghost" icon="refresh" onClick={() => void traces.refetch()}>
                Refresh
              </Button>
            </div>
          }
        />
        <div className="flex flex-wrap items-center gap-1.5 border-b border-hairline px-4 py-2">
          <div className="relative w-full sm:w-64">
            <span className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-muted">
              <Icon name="search" size={13} />
            </span>
            <Input
              value={traceFilter}
              onChange={(event) => setTraceFilter(event.target.value)}
              placeholder="Filter trace id, event, service"
              aria-label="Filter traces"
              className="h-7 pl-8 text-[12px]"
            />
          </div>
          <div className="flex items-center gap-1">
            {["ALL", "PROCESSED", "FAILED", "REPLAYED"].map((status) => (
              <button
                key={status}
                type="button"
                onClick={() => setStatusFilter(status)}
                className={cx(
                  "h-7 rounded border px-2 text-[11px] transition-colors",
                  statusFilter === status
                    ? "border-ink bg-ink text-white"
                    : "border-hairline bg-white text-muted hover:border-hairlineStrong hover:text-ink",
                )}
              >
                {status === "ALL" ? "All" : status.charAt(0) + status.slice(1).toLowerCase()}
              </button>
            ))}
          </div>
          <span className="ml-auto font-mono text-[11px] tabular-nums text-muted">
            {filtered.length} traces
          </span>
        </div>

        {traces.isPending ? (
          <Spinner label="Loading traces" />
        ) : traces.error ? (
          <div className="p-4">
            <Notice tone="err">{traces.error.message}</Notice>
          </div>
        ) : filtered.length === 0 ? (
          <EmptyState
            icon="inspector"
            title="No traces"
            description="Complete a sale, then watch inventory, ledger, and reporting acknowledge it."
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-[12px]">
              <thead>
                <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                  <th className="px-4 py-2 font-medium">Time</th>
                  <th className="px-4 py-2 font-medium">Trace</th>
                  <th className="px-4 py-2 font-medium">Event</th>
                  <th className="px-4 py-2 font-medium">Consumer</th>
                  <th className="px-4 py-2 font-medium">Status</th>
                  <th className="px-4 py-2 text-right font-medium">Latency</th>
                  <th className="px-4 py-2 font-medium">Error</th>
                  <th className="px-4 py-2" />
                </tr>
              </thead>
              <tbody>
                {filtered.map((trace) => {
                  const open = expanded === trace.id;
                  return (
                    <Fragment key={trace.id}>
                      <tr
                        className="cursor-pointer border-b border-hairline hover:bg-surface/60"
                        onClick={() => setExpanded(open ? null : trace.id)}
                      >
                        <td className="whitespace-nowrap px-4 py-2 text-muted">
                          <span title={formatDateTime(trace.created_at)}>
                            {relativeTime(trace.created_at)}
                          </span>
                        </td>
                        <td className="px-4 py-2 font-mono text-[10px] text-muted">
                          {trace.trace_id.slice(0, 8)}
                        </td>
                        <td className="px-4 py-2 text-ink">{trace.event_type}</td>
                        <td className="px-4 py-2 text-muted">{SERVICE_LABELS[trace.consumer_service] ?? trace.consumer_service}</td>
                        <td className="px-4 py-2">
                          <Badge tone={statusTone(trace.status)}>{trace.status}</Badge>
                        </td>
                        <td className="px-4 py-2 text-right font-mono tabular-nums text-muted">
                          {trace.latency_ms}ms
                        </td>
                        <td className="max-w-[200px] truncate px-4 py-2 text-[11px] text-err">
                          {trace.error_message || "—"}
                        </td>
                        <td className="px-4 py-2 text-right">
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={!canReplay || busy}
                            onClick={(event) => {
                              event.stopPropagation();
                              setReplayResults(null);
                              setReplayTarget(trace);
                            }}
                          >
                            Replay
                          </Button>
                        </td>
                      </tr>
                      {open ? (
                        <tr className="border-b border-hairline bg-surface/40">
                          <td colSpan={8} className="px-4 py-2">
                            <p className="mb-1 text-[10px] uppercase tracking-[0.08em] text-muted">
                              Event payload
                            </p>
                            <pre className="max-h-52 overflow-auto rounded border border-hairline bg-white p-2 font-mono text-[10px] leading-relaxed text-ink">
                              {JSON.stringify(trace.payload, null, 2)}
                            </pre>
                          </td>
                        </tr>
                      ) : null}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal
        open={replayTarget !== null}
        onClose={() => {
          setReplayTarget(null);
          setReplayResults(null);
        }}
        title="Replay event"
        description={
          replayTarget
            ? `${replayTarget.event_type} · trace ${replayTarget.trace_id.slice(0, 8)}. Consumers that already applied it will ignore the duplicate.`
            : undefined
        }
        footer={
          <>
            <Button
              variant="ghost"
              onClick={() => {
                setReplayTarget(null);
                setReplayResults(null);
              }}
            >
              Close
            </Button>
            <Button variant="primary" icon="play" disabled={busy} onClick={() => void replay()}>
              {busy ? "Dispatching" : "Dispatch replay"}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          {error ? <Notice tone="err">{error}</Notice> : null}
          {replayResults ? (
            <ul className="divide-y divide-hairline rounded-md border border-hairline">
              {replayResults.map((result) => (
                <li key={result.service} className="flex items-center justify-between gap-3 px-3 py-2 text-[12px]">
                  <span className="text-ink">{SERVICE_LABELS[result.service] ?? result.service}</span>
                  <span className="flex items-center gap-2">
                    {result.error ? (
                      <span className="max-w-[180px] truncate text-[11px] text-err">{result.error}</span>
                    ) : null}
                    <Badge tone={result.ok ? "ok" : "err"}>
                      {result.ok ? `HTTP ${result.status}` : "Failed"}
                    </Badge>
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-[12px] leading-relaxed text-muted">
              The original envelope is re-sent to inventory, ledger, and reporting with the same
              event id. Idempotent consumers skip work they already committed.
            </p>
          )}
        </div>
      </Modal>
    </div>
  );
}
