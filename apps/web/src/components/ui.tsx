"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
  type ButtonHTMLAttributes,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from "react";

export function cx(...classes: Array<string | false | null | undefined>): string {
  return classes.filter(Boolean).join(" ");
}

export type IconName =
  | "pos"
  | "inventory"
  | "ledger"
  | "reports"
  | "inspector"
  | "search"
  | "plus"
  | "minus"
  | "x"
  | "check"
  | "alert"
  | "arrow"
  | "refresh"
  | "receipt"
  | "clock"
  | "filter"
  | "trash"
  | "cash"
  | "qris"
  | "package"
  | "scale"
  | "play"
  | "power"
  | "book"
  | "download";

const ICON_PATHS: Record<IconName, ReactNode> = {
  pos: (
    <>
      <rect x="3" y="3" width="7" height="7" rx="1" />
      <rect x="14" y="3" width="7" height="7" rx="1" />
      <rect x="3" y="14" width="7" height="7" rx="1" />
      <rect x="14" y="14" width="7" height="7" rx="1" />
    </>
  ),
  inventory: (
    <>
      <path d="M21 8.5 12 3 3 8.5v7L12 21l9-5.5v-7Z" />
      <path d="m3 8.5 9 5.5 9-5.5" />
      <path d="M12 14v7" />
    </>
  ),
  ledger: (
    <>
      <path d="M4 4.5A1.5 1.5 0 0 1 5.5 3H19a1 1 0 0 1 1 1v16a1 1 0 0 1-1 1H5.5A1.5 1.5 0 0 1 4 19.5v-15Z" />
      <path d="M4 17.5A1.5 1.5 0 0 1 5.5 16H20" />
      <path d="M8 7h8M8 11h5" />
    </>
  ),
  reports: (
    <>
      <path d="M4 20V4" />
      <path d="M4 20h16" />
      <path d="M8 16v-4M12 16V8M16 16v-6M20 16v-2" />
    </>
  ),
  inspector: (
    <>
      <path d="M3 12h4l2.5-7 4 14 2.5-7h5" />
    </>
  ),
  search: (
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </>
  ),
  plus: <path d="M12 5v14M5 12h14" />,
  minus: <path d="M5 12h14" />,
  x: <path d="M6 6l12 12M18 6 6 18" />,
  check: <path d="m4 12.5 5 5L20 6.5" />,
  alert: (
    <>
      <path d="M12 3 2.5 20h19L12 3Z" />
      <path d="M12 9v5M12 17.5v.5" />
    </>
  ),
  arrow: <path d="M5 12h14M13 6l6 6-6 6" />,
  refresh: (
    <>
      <path d="M20 11a8 8 0 1 0-2.5 6.5" />
      <path d="M20 4v7h-7" />
    </>
  ),
  receipt: (
    <>
      <path d="M5 3v18l2.5-1.5L10 21l2-1.5L14 21l2.5-1.5L19 21V3l-2.5 1.5L14 3l-2 1.5L10 3 7.5 4.5 5 3Z" />
      <path d="M8.5 8h7M8.5 12h7M8.5 16h4" />
    </>
  ),
  clock: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 2" />
    </>
  ),
  filter: <path d="M3 5h18l-7 8v6l-4 2v-8L3 5Z" />,
  trash: (
    <>
      <path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13" />
      <path d="M10 11v5M14 11v5" />
    </>
  ),
  cash: (
    <>
      <rect x="2.5" y="6" width="19" height="12" rx="1.5" />
      <circle cx="12" cy="12" r="2.5" />
      <path d="M6 9v6M18 9v6" />
    </>
  ),
  qris: (
    <>
      <rect x="3" y="3" width="7" height="7" rx="1" />
      <rect x="14" y="3" width="7" height="7" rx="1" />
      <rect x="3" y="14" width="7" height="7" rx="1" />
      <path d="M14 14h3v3h-3zM20 14v3M14 20h3M20 20h1" />
    </>
  ),
  package: (
    <>
      <path d="M3 7.5 12 3l9 4.5v9L12 21l-9-4.5v-9Z" />
      <path d="M3 7.5 12 12l9-4.5M12 12v9" />
    </>
  ),
  scale: (
    <>
      <path d="M12 3v18M6 21h12" />
      <path d="M4 7h16M4 7l-2.5 6h5L4 7ZM20 7l-2.5 6h5L20 7Z" />
    </>
  ),
  play: <path d="M7 4.5 19 12 7 19.5v-15Z" />,
  power: (
    <>
      <path d="M12 3v9" />
      <path d="M6.5 6.5a8 8 0 1 0 11 0" />
    </>
  ),
  book: (
    <>
      <path d="M4 4.5A1.5 1.5 0 0 1 5.5 3H20v18H5.5A1.5 1.5 0 0 1 4 19.5v-15Z" />
      <path d="M8 7h8M8 11h8" />
    </>
  ),
  download: (
    <>
      <path d="M12 3v12M7 10l5 5 5-5" />
      <path d="M4 20h16" />
    </>
  ),
};

export function Icon({
  name,
  size = 16,
  className,
}: {
  name: IconName;
  size?: number;
  className?: string;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      {ICON_PATHS[name]}
    </svg>
  );
}

type ButtonVariant = "primary" | "secondary" | "ghost" | "danger";

export function Button({
  variant = "secondary",
  size = "md",
  icon,
  className,
  children,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant;
  size?: "sm" | "md";
  icon?: IconName;
}) {
  const base =
    "inline-flex items-center justify-center gap-1.5 rounded-md border font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-45 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ink focus-visible:ring-offset-1";
  const sizes = {
    sm: "h-11 px-2.5 text-[12px] md:h-7",
    md: "h-11 px-3 text-[13px] md:h-8",
  };
  const variants: Record<ButtonVariant, string> = {
    primary: "border-ink bg-ink text-white hover:bg-black",
    secondary: "border-hairlineStrong bg-white text-ink hover:bg-surface",
    ghost: "border-transparent bg-transparent text-muted hover:bg-surface hover:text-ink",
    danger: "border-err/40 bg-white text-err hover:bg-err/5",
  };
  return (
    <button className={cx(base, sizes[size], variants[variant], className)} {...props}>
      {icon ? <Icon name={icon} size={size === "sm" ? 13 : 14} /> : null}
      {children}
    </button>
  );
}

export function Card({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <section className={cx("min-w-0 rounded-md border border-hairline bg-white", className)}>
      {children}
    </section>
  );
}

export function CardHeader({
  title,
  description,
  actions,
  className,
}: {
  title: string;
  description?: string;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cx(
        "flex items-start justify-between gap-4 border-b border-hairline px-4 py-3",
        className,
      )}
    >
      <div className="min-w-0">
        <h2 className="text-[13px] font-semibold tracking-[-0.01em] text-ink">{title}</h2>
        {description ? (
          <p className="mt-0.5 text-[12px] leading-relaxed text-muted">{description}</p>
        ) : null}
      </div>
      {actions ? <div className="flex shrink-0 items-center gap-1.5">{actions}</div> : null}
    </div>
  );
}

export type BadgeTone = "neutral" | "ok" | "warn" | "err" | "ink";

export function Badge({
  tone = "neutral",
  children,
  className,
}: {
  tone?: BadgeTone;
  children: ReactNode;
  className?: string;
}) {
  const tones: Record<BadgeTone, string> = {
    neutral: "border-hairline bg-surface text-muted",
    ok: "border-ok/25 bg-ok/5 text-ok",
    warn: "border-warn/30 bg-warn/5 text-warn",
    err: "border-err/25 bg-err/5 text-err",
    ink: "border-ink bg-ink text-white",
  };
  return (
    <span
      className={cx(
        "inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[11px] font-medium leading-none",
        tones[tone],
        className,
      )}
    >
      {children}
    </span>
  );
}

export function Dot({ tone = "ok" }: { tone?: "ok" | "warn" | "err" | "muted" }) {
  const tones = {
    ok: "bg-ok",
    warn: "bg-warn",
    err: "bg-err",
    muted: "bg-hairlineStrong",
  };
  return <span className={cx("inline-block h-1.5 w-1.5 rounded-full", tones[tone])} />;
}

export function Stat({
  label,
  value,
  hint,
  tone,
}: {
  label: string;
  value: string;
  hint?: string;
  tone?: "ok" | "err";
}) {
  return (
    <div className="border-hairline px-4 py-3 first:pl-0 last:pr-0 [&:not(:first-child)]:border-l">
      <p className="text-[11px] font-medium uppercase tracking-[0.08em] text-muted">{label}</p>
      <p
        className={cx(
          "mt-1 font-mono text-[18px] font-medium tabular-nums tracking-[-0.02em]",
          tone === "ok" ? "text-ok" : tone === "err" ? "text-err" : "text-ink",
        )}
      >
        {value}
      </p>
      {hint ? <p className="mt-0.5 text-[11px] text-muted">{hint}</p> : null}
    </div>
  );
}

export function Field({
  label,
  hint,
  children,
  className,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
  className?: string;
}) {
  return (
    <label className={cx("block", className)}>
      <span className="mb-1 block text-[11px] font-medium uppercase tracking-[0.06em] text-muted">
        {label}
      </span>
      {children}
      {hint ? <span className="mt-1 block text-[11px] text-muted">{hint}</span> : null}
    </label>
  );
}

const controlClass =
  "h-8 w-full rounded-md border border-hairlineStrong bg-white px-2.5 text-[13px] text-ink placeholder:text-muted transition-colors focus:border-ink focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ink disabled:bg-surface disabled:text-muted";

export function Input({ className, ...props }: InputHTMLAttributes<HTMLInputElement>) {
  return <input className={cx(controlClass, className)} {...props} />;
}

export function Select({ className, children, ...props }: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select className={cx(controlClass, "pr-7", className)} {...props}>
      {children}
    </select>
  );
}

export function Textarea({ className, ...props }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      className={cx(controlClass, "h-auto min-h-[64px] resize-y py-2", className)}
      {...props}
    />
  );
}

export function parseDigits(value: string): number {
  const digits = value.replace(/[^\d]/g, "");
  if (!digits) return 0;
  const parsed = Number.parseInt(digits, 10);
  return Number.isFinite(parsed) ? parsed : 0;
}

export function RupiahInput({
  value,
  onValueChange,
  className,
  disabled,
  placeholder = "0",
  ariaLabel,
}: {
  value: number;
  onValueChange: (value: number) => void;
  className?: string;
  disabled?: boolean;
  placeholder?: string;
  ariaLabel?: string;
}) {
  const display = value > 0 ? new Intl.NumberFormat("id-ID").format(value) : "";
  return (
    <div className={cx("relative", className)}>
      <span className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-[12px] text-muted">
        Rp
      </span>
      <input
        aria-label={ariaLabel}
        inputMode="numeric"
        autoComplete="off"
        disabled={disabled}
        value={display}
        placeholder={placeholder}
        onChange={(event) => onValueChange(parseDigits(event.target.value))}
        className={cx(controlClass, "pl-8 font-mono tabular-nums")}
      />
    </div>
  );
}

export function Segmented<T extends string>({
  value,
  options,
  onChange,
  className,
}: {
  value: T;
  options: Array<{ value: T; label: string; icon?: IconName }>;
  onChange: (value: T) => void;
  className?: string;
}) {
  return (
    <div className={cx("grid grid-flow-col auto-cols-fr gap-0 rounded-md border border-hairlineStrong p-0.5", className)}>
      {options.map((option) => {
        const active = option.value === value;
        return (
          <button
            key={option.value}
            type="button"
            onClick={() => onChange(option.value)}
            aria-pressed={active}
            className={cx(
              "flex h-7 items-center justify-center gap-1.5 rounded text-[12px] font-medium transition-colors",
              active ? "bg-ink text-white" : "text-muted hover:bg-surface hover:text-ink",
            )}
          >
            {option.icon ? <Icon name={option.icon} size={13} /> : null}
            {option.label}
          </button>
        );
      })}
    </div>
  );
}

export function Modal({
  open,
  title,
  description,
  onClose,
  children,
  footer,
  width = "max-w-md",
}: {
  open: boolean;
  title: string;
  description?: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  width?: string;
}) {
  useEffect(() => {
    if (!open) return;
    const handler = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [open, onClose]);

  if (!open) return null;
  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-ink/20 p-4 pt-[8vh]"
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div className={cx("w-full rounded-md border border-hairline bg-white", width)}>
        <div className="flex items-start justify-between gap-4 border-b border-hairline px-4 py-3">
          <div>
            <h2 className="text-[13px] font-semibold text-ink">{title}</h2>
            {description ? (
              <p className="mt-0.5 text-[12px] leading-relaxed text-muted">{description}</p>
            ) : null}
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="-mr-1 rounded p-1 text-muted hover:bg-surface hover:text-ink"
          >
            <Icon name="x" size={15} />
          </button>
        </div>
        <div className="px-4 py-4">{children}</div>
        {footer ? (
          <div className="flex items-center justify-end gap-1.5 border-t border-hairline bg-surface/60 px-4 py-3">
            {footer}
          </div>
        ) : null}
      </div>
    </div>
  );
}

export function EmptyState({
  icon = "package",
  title,
  description,
  action,
}: {
  icon?: IconName;
  title: string;
  description?: string;
  action?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center px-6 py-12 text-center">
      <div className="mb-3 flex h-9 w-9 items-center justify-center rounded-md border border-hairline bg-surface text-muted">
        <Icon name={icon} size={16} />
      </div>
      <p className="text-[13px] font-medium text-ink">{title}</p>
      {description ? (
        <p className="mt-1 max-w-sm text-[12px] leading-relaxed text-muted">{description}</p>
      ) : null}
      {action ? <div className="mt-3">{action}</div> : null}
    </div>
  );
}

export function Spinner({ label = "Loading" }: { label?: string }) {
  return (
    <div className="flex items-center justify-center gap-2 px-4 py-10 text-[12px] text-muted">
      <span className="h-3.5 w-3.5 animate-spin rounded-full border border-hairlineStrong border-t-ink" />
      {label}
    </div>
  );
}

export function Notice({
  tone = "err",
  children,
  action,
}: {
  tone?: "err" | "warn" | "ok" | "info";
  children: ReactNode;
  action?: ReactNode;
}) {
  const tones = {
    err: "border-err/25 bg-err/5 text-err",
    warn: "border-warn/30 bg-warn/5 text-warn",
    ok: "border-ok/25 bg-ok/5 text-ok",
    info: "border-hairlineStrong bg-surface text-muted",
  };
  return (
    <div
      className={cx(
        "flex items-start justify-between gap-3 rounded-md border px-3 py-2 text-[12px] leading-relaxed",
        tones[tone],
      )}
    >
      <span>{children}</span>
      {action}
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Toasts                                                              */
/* ------------------------------------------------------------------ */

interface ToastItem {
  id: number;
  message: string;
  tone: "ok" | "err" | "info";
}

interface ToastContextValue {
  push: (message: string, tone?: ToastItem["tone"]) => void;
}

const ToastContext = createContext<ToastContextValue | null>(null);

let toastCounter = 0;

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<ToastItem[]>([]);

  const push = useCallback((message: string, tone: ToastItem["tone"] = "ok") => {
    const id = ++toastCounter;
    setToasts((current) => [...current.slice(-3), { id, message, tone }]);
    window.setTimeout(() => {
      setToasts((current) => current.filter((toast) => toast.id !== id));
    }, 4200);
  }, []);

  return (
    <ToastContext.Provider value={{ push }}>
      {children}
      <div className="pointer-events-none fixed bottom-4 right-4 z-[60] flex w-full max-w-xs flex-col gap-1.5">
        {toasts.map((toast) => (
          <div
            key={toast.id}
            className={cx(
              "pointer-events-auto rounded-md border bg-white px-3 py-2 text-[12px] shadow-none",
              toast.tone === "err"
                ? "border-err/30 text-err"
                : toast.tone === "info"
                  ? "border-hairlineStrong text-ink"
                  : "border-ok/30 text-ok",
            )}
          >
            {toast.message}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast(): ToastContextValue {
  const context = useContext(ToastContext);
  if (!context) throw new Error("useToast must be used inside ToastProvider");
  return context;
}
