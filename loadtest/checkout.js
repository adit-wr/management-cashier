// Kasa checkout load test.
//
//   k6 run loadtest/checkout.js
//   BASE_URL=http://localhost:8081 k6 run loadtest/checkout.js
//
// The script authenticates with the demo token endpoint, loads the menu for the
// demo outlet, then posts realistic two-to-four line cash and QRIS sales. Each
// iteration uses a fresh client_tx_id so the server exercises the full
// idempotency, outbox, and fan-out path rather than the duplicate fast path.

import http from "k6/http";
import { check, fail, sleep } from "k6";
import { randomBytes } from "k6/crypto";
import { Rate, Trend } from "k6/metrics";

const BASE_URL = (__ENV.BASE_URL || "http://localhost:8081").replace(/\/$/, "");
const OUTLET_ID = __ENV.OUTLET_ID || "outlet-main-01";
const ROLE = __ENV.ROLE || "CASHIER";

const checkoutLatency = new Trend("checkout_latency", true);
const checkoutFailures = new Rate("checkout_failures");

export const options = {
  scenarios: {
    checkout: {
      executor: "ramping-vus",
      startVUs: 1,
      stages: [
        { duration: "20s", target: 10 },
        { duration: "40s", target: 25 },
        { duration: "20s", target: 25 },
        { duration: "10s", target: 0 },
      ],
      gracefulRampDown: "10s",
    },
  },
  thresholds: {
    http_req_failed: ["rate<0.02"],
    http_req_duration: ["p(95)<900", "p(99)<1800"],
    checkout_failures: ["rate<0.02"],
    checkout_latency: ["p(95)<900"],
  },
};

function uuidv4() {
  const bytes = randomBytes(16);
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = [];
  for (let i = 0; i < 16; i += 1) {
    hex.push((bytes[i] + 0x100).toString(16).slice(1));
  }
  return `${hex.slice(0, 4).join("")}-${hex.slice(4, 6).join("")}-${hex
    .slice(6, 8)
    .join("")}-${hex.slice(8, 10).join("")}-${hex.slice(10, 16).join("")}`;
}

export function setup() {
  const tokenResponse = http.post(
    `${BASE_URL}/api/v1/auth/demo-token`,
    JSON.stringify({ role: ROLE, name: "Load Test Cashier" }),
    { headers: { "Content-Type": "application/json" } },
  );
  if (tokenResponse.status !== 200) {
    fail(`demo-token failed: ${tokenResponse.status} ${tokenResponse.body}`);
  }
  const token = tokenResponse.json("token");

  const headers = { Authorization: `Bearer ${token}` };
  const menuResponse = http.get(
    `${BASE_URL}/api/v1/menu?outlet_id=${OUTLET_ID}`,
    { headers },
  );
  if (menuResponse.status !== 200) {
    fail(`menu failed: ${menuResponse.status} ${menuResponse.body}`);
  }
  const menu = menuResponse.json("menu") || [];
  if (menu.length === 0) fail("menu is empty; seed the database first");

  return {
    token,
    headers,
    menu: menu.map((item) => ({ id: item.id, price: item.price })),
  };
}

export default function checkout(data) {
  const picks = Math.min(data.menu.length, 2 + Math.floor(Math.random() * 3));
  const lines = new Map();
  for (let i = 0; i < picks; i += 1) {
    const item = data.menu[Math.floor(Math.random() * data.menu.length)];
    lines.set(item.id, (lines.get(item.id) || 0) + 1 + Math.floor(Math.random() * 2));
  }

  const items = Array.from(lines, ([menuId, qty]) => ({ menu_id: menuId, qty }));
  const subtotal = items.reduce((sum, item) => {
    const found = data.menu.find((menu) => menu.id === item.menu_id);
    return sum + (found ? found.price * item.qty : 0);
  }, 0);

  const body = {
    client_tx_id: uuidv4(),
    outlet_id: OUTLET_ID,
    payment_method: Math.random() < 0.65 ? "CASH" : "QRIS",
    items,
    discount: Math.random() < 0.15 ? Math.min(subtotal, 5000) : 0,
    tax: 0,
    cashier: "Load Test Cashier",
  };

  const response = http.post(`${BASE_URL}/api/v1/transactions`, JSON.stringify(body), {
    headers: { ...data.headers, "Content-Type": "application/json" },
    tags: { name: "checkout" },
  });

  checkoutLatency.add(response.timings.duration);
  const ok = check(response, {
    "checkout accepted": (res) => res.status === 201 || res.status === 200,
    "receipt returned": (res) => {
      try {
        const parsed = res.json();
        return Boolean(parsed && parsed.transaction && parsed.transaction.receipt_number);
      } catch {
        return false;
      }
    },
    "total matches server pricing": (res) => {
      try {
        const parsed = res.json();
        return parsed.transaction.total_amount ===
          parsed.transaction.subtotal -
            parsed.transaction.discount +
            parsed.transaction.tax;
      } catch {
        return false;
      }
    },
  });
  checkoutFailures.add(!ok);

  sleep(0.2 + Math.random() * 0.4);
}
