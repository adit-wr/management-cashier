export type ServiceName = "pos" | "inventory" | "ledger" | "reporting";

const BASE_URLS: Record<ServiceName, string> = {
  pos: process.env.NEXT_PUBLIC_POS_URL ?? "http://localhost:8081",
  inventory: process.env.NEXT_PUBLIC_INVENTORY_URL ?? "http://localhost:8082",
  ledger: process.env.NEXT_PUBLIC_LEDGER_URL ?? "http://localhost:8083",
  reporting: process.env.NEXT_PUBLIC_REPORTING_URL ?? "http://localhost:8084",
};

export const TOKEN_KEY = "kasa.token";
export const ROLE_KEY = "kasa.role";
export const NAME_KEY = "kasa.name";
export const OUTLET_KEY = "kasa.outlet";

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

export function getToken(): string | null {
  if (typeof window === "undefined") return null;
  return window.localStorage.getItem(TOKEN_KEY);
}

export function setSession(token: string, role: string, name: string) {
  window.localStorage.setItem(TOKEN_KEY, token);
  window.localStorage.setItem(ROLE_KEY, role);
  window.localStorage.setItem(NAME_KEY, name);
}

export function clearSession() {
  window.localStorage.removeItem(TOKEN_KEY);
  window.localStorage.removeItem(ROLE_KEY);
  window.localStorage.removeItem(NAME_KEY);
}

export function getOutlet(): string {
  if (typeof window === "undefined") return "outlet-main-01";
  return window.localStorage.getItem(OUTLET_KEY) ?? "outlet-main-01";
}

export function setOutlet(id: string) {
  window.localStorage.setItem(OUTLET_KEY, id);
}

export function baseURL(service: ServiceName): string {
  return BASE_URLS[service].replace(/\/$/, "");
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  headers?: Record<string, string>;
  signal?: AbortSignal;
  auth?: boolean;
}

export async function apiFetch<T>(
  service: ServiceName,
  path: string,
  options: RequestOptions = {},
): Promise<T> {
  const { method = "GET", body, headers = {}, signal, auth = true } = options;
  const requestHeaders: Record<string, string> = {
    Accept: "application/json",
    ...headers,
  };
  if (body !== undefined) {
    requestHeaders["Content-Type"] = "application/json";
  }
  if (auth) {
    const token = getToken();
    if (token) requestHeaders.Authorization = `Bearer ${token}`;
  }

  let response: Response;
  try {
    response = await fetch(`${baseURL(service)}${path}`, {
      method,
      headers: requestHeaders,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
      cache: "no-store",
    });
  } catch (error) {
    if (error instanceof DOMException && error.name === "AbortError") throw error;
    throw new ApiError(
      `Cannot reach the ${service} service. Check that it is running.`,
      0,
    );
  }

  const text = await response.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }

  if (!response.ok) {
    const message =
      data && typeof data === "object" && "error" in data
        ? String((data as { error: unknown }).error)
        : `Request failed with status ${response.status}`;
    throw new ApiError(message, response.status);
  }

  return data as T;
}

export function query(params: Record<string, string | number | undefined>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") search.set(key, String(value));
  }
  const encoded = search.toString();
  return encoded ? `?${encoded}` : "";
}

export function newClientTxID(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) {
    return crypto.randomUUID();
  }
  return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, (char) => {
    const random = (Math.random() * 16) | 0;
    const value = char === "x" ? random : (random & 0x3) | 0x8;
    return value.toString(16);
  });
}
