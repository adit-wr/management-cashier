"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { type ReactNode } from "react";
import { apiFetch } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import type { Outlet, Role } from "@/lib/types";
import { Badge, Button, Icon, Notice, Select, cx, type IconName } from "./ui";

const NAV: Array<{
  section: string;
  items: Array<{ href: string; label: string; icon: IconName }>;
}> = [
  {
    section: "Operate",
    items: [
      { href: "/pos", label: "Point of sale", icon: "pos" },
      { href: "/inventory", label: "Inventory", icon: "inventory" },
    ],
  },
  {
    section: "Books",
    items: [
      { href: "/ledger", label: "Ledger", icon: "ledger" },
      { href: "/reports", label: "Reports", icon: "reports" },
    ],
  },
  {
    section: "System",
    items: [{ href: "/inspector", label: "Event inspector", icon: "inspector" }],
  },
];

const TITLES: Record<string, { title: string; eyebrow: string }> = {
  "/pos": { title: "Point of sale", eyebrow: "Counter" },
  "/inventory": { title: "Inventory", eyebrow: "Stock and recipes" },
  "/ledger": { title: "Ledger", eyebrow: "Double-entry books" },
  "/reports": { title: "Reports", eyebrow: "Sales performance" },
  "/inspector": { title: "Event inspector", eyebrow: "Event-driven system" },
};

const ROLES: Role[] = ["OWNER", "CASHIER", "INVENTORY", "FINANCE"];

function BrandMark() {
  return (
    <span className="flex h-6 w-6 items-center justify-center rounded bg-ink text-white">
      <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
        <path
          d="M7 4v16M7 12l9-8M7 12l9 8"
          stroke="currentColor"
          strokeWidth="2.4"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
    </span>
  );
}

function NavLinks({ mobile = false }: { mobile?: boolean }) {
  const pathname = usePathname();
  return (
    <>
      {NAV.map((group) => (
        <div key={group.section} className={mobile ? "flex items-center gap-1" : "mt-5 first:mt-0"}>
          {!mobile ? (
            <p className="mb-1.5 px-2 text-[10px] font-semibold uppercase tracking-[0.12em] text-muted">
              {group.section}
            </p>
          ) : null}
          <div className={mobile ? "flex items-center gap-1" : "space-y-0.5"}>
            {group.items.map((item) => {
              const active = pathname === item.href || pathname.startsWith(`${item.href}/`);
              return (
                <Link
                  key={item.href}
                  href={item.href}
                  className={cx(
                    "group flex items-center gap-2 rounded-md text-[13px] transition-colors",
                    mobile ? "h-11 px-2.5" : "h-8 px-2",
                    active
                      ? "bg-surface2 font-medium text-ink"
                      : "text-muted hover:bg-surface hover:text-ink",
                  )}
                >
                  <Icon
                    name={item.icon}
                    size={15}
                    className={active ? "text-ink" : "text-muted group-hover:text-ink"}
                  />
                  <span className="truncate">{item.label}</span>
                  {!mobile && active ? (
                    <span className="ml-auto h-1 w-1 rounded-full bg-ink" />
                  ) : null}
                </Link>
              );
            })}
          </div>
        </div>
      ))}
    </>
  );
}

export function Shell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const queryClient = useQueryClient();
  const { ready, session, outlet, setOutlet, switchRole, switching, error } = useAuth();
  const outlets = useQuery<{ outlets: Outlet[] }>({
    queryKey: ["pos", "outlets"],
    queryFn: ({ signal }) => apiFetch("pos", "/api/v1/outlets", { signal }),
    enabled: ready && Boolean(session),
  });

  const meta = TITLES[pathname] ?? { title: "Kasa", eyebrow: "Operations" };
  const initials = (session?.name ?? "Kasa")
    .split(" ")
    .slice(0, 2)
    .map((part) => part[0])
    .join("")
    .toUpperCase();

  return (
    <div className="min-h-screen bg-canvas">
      <aside className="fixed inset-y-0 left-0 z-40 hidden w-52 flex-col border-r border-hairline bg-white md:flex">
        <div className="flex h-11 items-center gap-2 border-b border-hairline px-4">
          <BrandMark />
          <div className="leading-none">
            <p className="text-[14px] font-semibold tracking-[-0.02em] text-ink">Kasa</p>
            <p className="mt-0.5 text-[10px] uppercase tracking-[0.1em] text-muted">
              Multi-outlet POS
            </p>
          </div>
        </div>
        <nav className="flex-1 overflow-y-auto px-2 py-3">
          <NavLinks />
        </nav>
        <div className="border-t border-hairline p-3">
          <div className="rounded-md border border-hairline bg-surface px-2.5 py-2">
            <p className="text-[10px] font-semibold uppercase tracking-[0.1em] text-muted">
              Environment
            </p>
            <p className="mt-1 flex items-center gap-1.5 text-[12px] text-ink">
              <span className="h-1.5 w-1.5 rounded-full bg-ok" />
              Local stack
            </p>
            <p className="mt-1 text-[11px] leading-relaxed text-muted">
              4 services, one Postgres, QStash fan-out.
            </p>
          </div>
        </div>
      </aside>

      <div className="md:pl-52">
        <header className="sticky top-0 z-30 flex h-11 items-center gap-3 border-b border-hairline bg-white px-4 md:px-6">
          <div className="min-w-0">
            <p className="truncate text-[10px] uppercase tracking-[0.1em] text-muted">
              {meta.eyebrow}
            </p>
            <h1 className="truncate text-[15px] font-semibold leading-tight tracking-[-0.01em] text-ink">
              {meta.title}
            </h1>
          </div>

          <div className="ml-auto flex items-center gap-2">
            <div className="hidden items-center gap-1.5 sm:flex">
              <span className="text-[11px] text-muted">Outlet</span>
              <Select
                aria-label="Active outlet"
                value={outlet}
                onChange={(event) => setOutlet(event.target.value)}
                className="h-7 w-[150px] text-[12px]"
              >
                {(outlets.data?.outlets ?? [{ id: "outlet-main-01", name: "Kasa Senopati" } as Outlet]).map(
                  (item) => (
                    <option key={item.id} value={item.id}>
                      {item.name}
                    </option>
                  ),
                )}
              </Select>
            </div>

            <div className="hidden h-5 w-px bg-hairline sm:block" />

            <Select
              aria-label="Demo role"
              value={session?.role ?? "OWNER"}
              disabled={!session || switching}
              onChange={(event) => {
                void switchRole(event.target.value as Role).then(() =>
                  queryClient.invalidateQueries(),
                );
              }}
              className="h-7 w-[104px] text-[12px]"
            >
              {ROLES.map((role) => (
                <option key={role} value={role}>
                  {role.charAt(0) + role.slice(1).toLowerCase()}
                </option>
              ))}
            </Select>

            <div
              className="flex h-7 w-7 items-center justify-center rounded border border-hairlineStrong bg-surface font-mono text-[10px] font-medium text-ink"
              title={session?.name ?? "Demo session"}
            >
              {initials}
            </div>
          </div>
        </header>

        <div className="border-b border-hairline bg-white px-2 py-1.5 md:hidden">
          <nav className="flex items-center gap-1 overflow-x-auto">
            <NavLinks mobile />
          </nav>
        </div>

        <main className="mx-auto w-full max-w-[1440px] px-4 py-5 md:px-6 md:py-6">
          {!ready ? (
            <div className="flex min-h-[60vh] items-center justify-center">
              <div className="flex items-center gap-2 text-[12px] text-muted">
                <span className="h-3.5 w-3.5 animate-spin rounded-full border border-hairlineStrong border-t-ink" />
                Starting demo session
              </div>
            </div>
          ) : !session ? (
            <div className="mx-auto mt-10 max-w-md space-y-3">
              <Notice tone="err">
                {error ?? "No session. Start pos-service and reload."}
              </Notice>
              <Button variant="primary" icon="refresh" onClick={() => window.location.reload()}>
                Retry
              </Button>
            </div>
          ) : (
            children
          )}
        </main>
      </div>
    </div>
  );
}
