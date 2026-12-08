# Kasa

Kasa is a multi-outlet cloud point-of-sale system with bill-of-materials inventory and double-entry accounting. It is built as four independent Go services and one Next.js PWA, designed to run on Vercel's free tier with Supabase Postgres and Upstash QStash/Redis, and to run entirely offline with Docker Compose.

The core promise: every sale is a single transaction that moves stock, posts a balanced journal, and updates reporting projections — with idempotency, an outbox, per-consumer traces, and replay built in.

---

## Architecture

```mermaid
flowchart LR
    subgraph Client
        PWA["Next.js 15 PWA<br/>POS · Inventory · Ledger · Reports · Inspector"]
    end

    subgraph Edge["Vercel Functions"]
        POS["pos-service<br/>:8081"]
        INV["inventory-service<br/>:8082"]
        LED["ledger-service<br/>:8083"]
        REP["reporting-service<br/>:8084"]
    end

    subgraph Data
        PG[("Supabase Postgres<br/>pos · inventory · ledger · reporting")]
        REDIS[("Upstash Redis<br/>idempotency · chaos flags")]
    end

    subgraph Broker
        QS["Upstash QStash<br/>URL group fan-out"]
        RMQ["RabbitMQ (local)<br/>kasa.transactions fanout"]
    end

    PWA -->|JWT| POS
    PWA -->|JWT| INV
    PWA -->|JWT| LED
    PWA -->|JWT| REP

    POS -->|checkout + outbox| PG
    POS -->|idem:tx| REDIS
    POS -->|publish TransactionCompleted / Voided| QS
    POS -.->|local fallback| RMQ

    QS -->|POST /api/v1/events| INV
    QS -->|POST /api/v1/events| LED
    QS -->|POST /api/v1/events| REP
    RMQ --> INV
    RMQ --> LED
    RMQ --> REP

    INV -->|BOM explosion + WMA| PG
    LED -->|balanced immutable journals| PG
    REP -->|CQRS projections + traces| PG

    INV -->|POST /internal/menu-cogs| POS
    INV -->|POST /internal/traces| REP
    LED -->|POST /internal/traces| REP
    REP -->|replay /api/v1/events| INV
    REP -->|replay /api/v1/events| LED
```

### Services

| Service | Port | Schema | Responsibility |
| --- | --- | --- | --- |
| `pos-service` | 8081 | `pos` | Outlets, menu catalogue, checkout, receipts, shifts, void, transactional outbox, demo JWT issuer |
| `inventory-service` | 8082 | `inventory` | Ingredients, BOM recipes, weighted-average cost, stock movements, low-stock, COGS push to POS |
| `ledger-service` | 8083 | `ledger` | Chart of accounts, immutable journals, sale/void auto-posting, trial balance, P&L, balance sheet |
| `reporting-service` | 8084 | `reporting` | CQRS projections, daily/menu reports, event traces, chaos switches, replay |
| `apps/web` | 3000 | — | Next.js App Router PWA for all five operational surfaces |

Each Go service is self-contained: its own `go.mod`, its own embedded migrations, its own Postgres schema, and a single Vercel entrypoint at `api/index.go` exposing `func Handler`.

---

## Design rules

- **Money is `int64` rupiah.** No floats anywhere in the money path. Quantities are integer base units (`g`, `ml`, `pcs`).
- **The database is the last line of defence.** Journals enforce `SUM(debit) = SUM(credit)`, at least two lines, non-negative amounts, and reject `UPDATE`/`DELETE` at trigger level.
- **Idempotency is layered.** `client_tx_id` is unique in Postgres; Redis `idem:tx:<uuid>` is a 24-hour fast path; consumers claim `processed_events` in the same transaction as their work.
- **Events are delivered at least once.** The outbox row is written in the checkout transaction, then published. Consumers must tolerate duplicates, and do.
- **Costs flow from inventory to POS.** Inventory is the source of truth for BOM cost. After any recipe or cost change it pushes recomputed menu COGS to POS. The POS cache is advisory.
- **No AI-slop UI.** Monochrome palette, hairline borders, 4–6px radii, no gradients, no glassmorphism, no emojis. Inter for text, JetBrains Mono with tabular numerals for money.

---

## Repository layout

```
apps/web/                     Next.js 15 App Router PWA
services/pos-service/         Go service (api/index.go + cmd/server)
services/inventory-service/   Go service
services/ledger-service/      Go service
services/reporting-service/   Go service
infrastructure/postgres/      Schema bootstrap for local Postgres
loadtest/checkout.js          k6 checkout load test
docker-compose.yml            Full local stack
.env.example                  Canonical environment template
```

---

## Local development

### Prerequisites

- Docker Desktop (or Docker Engine + Compose)
- Node.js 22+ (only if you want to run the web app outside Docker)
- Go 1.23+ (only if you want to run a service outside Docker)
- k6 (optional, for load testing)

### Start the stack

```bash
cp .env.example .env
docker compose up --build
```

Then open:

- Web app: <http://localhost:3000>
- POS service: <http://localhost:8081/health>
- Inventory service: <http://localhost:8082/health>
- Ledger service: <http://localhost:8083/health>
- Reporting service: <http://localhost:8084/health>
- RabbitMQ management: <http://localhost:15672> (`kasa` / `kasa`)

The web app starts with a demo owner session. Use the role selector in the top bar to switch between `OWNER`, `CASHIER`, `INVENTORY`, and `FINANCE`; each role gets a freshly signed JWT from `POST /api/v1/auth/demo-token`.

The database is seeded with:

- 2 outlets: `Kasa Senopati`, `Kasa Kemang`
- 8 menus per outlet with COGS aligned to their BOM
- 12 ingredients with opening stock and weighted-average cost
- 8 recipes (BOM lines)
- 14 days of historical sales in both the ledger and reporting projections

### Run a service outside Docker

```bash
cd services/ledger-service
export DATABASE_URL="postgres://kasa:kasa@localhost:5432/kasa?sslmode=disable"
export REDIS_REST_URL="http://localhost:8079"
export REDIS_REST_TOKEN="local-token"
export BROKER_MODE="local"
export AMQP_URL="amqp://kasa:kasa@localhost:5672/"
go run ./cmd/server
```

### Verify a service

```bash
cd services/<service>
go mod tidy
go vet ./...
go test -race ./...
```

### Verify the web app

```bash
cd apps/web
npm install
npx tsc --noEmit
npm run lint
npm run build
```

---

## Environment variables

| Variable | Used by | Purpose |
| --- | --- | --- |
| `DATABASE_URL` | all Go services | Postgres connection string. Use Supabase **Session Pooler** (IPv4, port 5432, `pooler.supabase.com`, `sslmode=require`) in production. |
| `REDIS_REST_URL` / `REDIS_REST_TOKEN` | all Go services | Upstash Redis REST, or `serverless-redis-http` locally. Empty URL falls back to an in-process TTL map. |
| `BROKER_MODE` | pos | `qstash` on Vercel, `local` for RabbitMQ/HTTP fan-out. |
| `QSTASH_URL_GROUP` / `QSTASH_TOKEN` | pos | QStash URL group and publish token. |
| `QSTASH_CURRENT_SIGNING_KEY` / `QSTASH_NEXT_SIGNING_KEY` | all | Signature verification for QStash deliveries and schedules. |
| `AMQP_URL` | all | Local RabbitMQ URL. Empty falls back to HTTP fan-out. |
| `JWT_SECRET` | all | HS256 secret for demo-role tokens. |
| `INTERNAL_SECRET` | all | Shared secret for service-to-service calls (`X-Internal-Secret`). |
| `CORS_ORIGINS` | all | Comma-separated browser origins. |
| `POS_SERVICE_URL`, `INVENTORY_SERVICE_URL`, `LEDGER_SERVICE_URL`, `REPORTING_SERVICE_URL` | services | Service discovery for fan-out, trace emission, replay, and COGS push. |
| `DEMO_OUTLET_ID` | pos | Default outlet when a request omits `outlet_id`. |
| `NEXT_PUBLIC_POS_URL` etc. | web | Public service base URLs used by the browser. |

Never commit real secrets. `.env.example` contains local-only defaults.

---

## API surface

All protected endpoints expect `Authorization: Bearer <jwt>`. Internal endpoints accept either `X-Internal-Secret` or a valid `Upstash-Signature`.

### pos-service

```
GET  /health
POST /api/v1/auth/demo-token              { role, name }
GET  /api/v1/outlets
GET  /api/v1/menu?outlet_id=
GET  /api/v1/transactions?outlet_id=&limit=
GET  /api/v1/transactions/{id}
POST /api/v1/transactions                 { client_tx_id, outlet_id, shift_id, payment_method, items, discount, tax, cashier }
POST /api/v1/transactions/{id}/void       { reason }
GET  /api/v1/shifts/current?outlet_id=
GET  /api/v1/shifts?outlet_id=
POST /api/v1/shifts/open                  { outlet_id, opening_cash, cashier, note }
POST /api/v1/shifts/close                 { shift_id, counted_cash, note }
POST /api/v1/internal/outbox/flush        { limit }
POST /api/v1/internal/menu-cogs           { items: [{ menu_id, unit_cogs }] }
```

### inventory-service

```
GET   /health
GET   /api/v1/ingredients
POST  /api/v1/ingredients                 { sku, name, unit, current_stock, min_stock, avg_unit_cost }
PATCH /api/v1/ingredients/{id}            { name?, sku?, min_stock? }
POST  /api/v1/ingredients/{id}/restock    { qty, unit_cost, note }
POST  /api/v1/ingredients/{id}/adjust     { qty_delta, note }
GET   /api/v1/recipes
PUT   /api/v1/recipes/{menuID}            { items: [{ ingredient_id, qty_required }] }
GET   /api/v1/stock-movements?ingredient_id=&limit=
GET   /api/v1/low-stock
GET   /api/v1/menu-costs
```

### ledger-service

```
GET  /health
GET  /api/v1/accounts
GET  /api/v1/journals?reference_id=&limit=
GET  /api/v1/journals/{id}
POST /api/v1/journals                    { description, reference_id, entry_date, lines }
GET  /api/v1/trial-balance?as_of=
GET  /api/v1/income-statement?from=&to=
GET  /api/v1/balance-sheet?as_of=
```

### reporting-service

```
GET  /health
GET  /api/v1/reports/daily?days=&outlet_id=
GET  /api/v1/reports/summary?days=&outlet_id=
GET  /api/v1/reports/menu-margins
GET  /api/v1/inspector/traces?limit=&trace_id=
POST /api/v1/inspector/replay/{traceID}
GET  /api/v1/chaos
POST /api/v1/chaos                       { service, down }
POST /api/v1/internal/traces             trace ingest
```

---

## Accounting model

Chart of accounts:

| Code | Account | Type | Normal |
| --- | --- | --- | --- |
| 1010 | Cash | ASSET | DEBIT |
| 1020 | Digital clearing | ASSET | DEBIT |
| 1200 | Inventory | ASSET | DEBIT |
| 2010 | Tax payable | LIABILITY | CREDIT |
| 3010 | Owner equity | EQUITY | CREDIT |
| 4010 | Sales revenue | REVENUE | CREDIT |
| 4020 | Sales discounts | REVENUE | DEBIT |
| 5010 | Cost of goods sold | EXPENSE | DEBIT |
| 5020 | Inventory shrinkage | EXPENSE | DEBIT |

A completed sale posts:

```
Dr  Cash / Digital clearing      total_amount
Dr  Sales discounts              discount
Dr  Cost of goods sold           estimated_cogs
    Cr  Sales revenue                    subtotal
    Cr  Tax payable                      tax
    Cr  Inventory                        estimated_cogs
```

Zero-value lines are filtered before posting. A void loads the original entry and posts the exact reverse, linked by `reversal_of_id`, with a new `source_event_id`. Manual journals are accepted only if they are balanced and at least two lines; the UI shows a live debit/credit total and disables posting until they match.

The database rejects mutation:

- `journal_lines` and `journal_entries` have `BEFORE UPDATE OR DELETE` triggers.
- A deferred constraint trigger checks `SUM(debit) = SUM(credit)` at commit.
- A check trigger requires at least two lines and exactly one side per line.

---

## Inventory and BOM

Stock is tracked per ingredient in base units. Movements are append-only (`OPENING`, `RESTOCK`, `ADJUSTMENT`, `OUT_SALE`, `IN_VOID`). Weighted-average cost is recomputed on every restock:

```
new_avg = (current_stock * avg_cost + qty * unit_cost) / (current_stock + qty)
```

On `TransactionCompleted`, inventory explodes each menu item through its recipe, deducts the required ingredient quantities, writes a movement per ingredient, and emits a trace. On `TransactionVoided`, it restores exactly those quantities. After a recipe or cost change, inventory recomputes each menu's unit COGS and pushes it to the POS catalogue cache.

---

## Events, idempotency, and the inspector

`pos-service` writes an outbox row in the same transaction as the sale, then publishes `TransactionCompleted` or `TransactionVoided`. In production QStash fans the envelope out to the three consumers. Locally, RabbitMQ's `kasa.transactions` fanout exchange delivers to durable per-service queues; if AMQP is unavailable, the publisher falls back to direct HTTP fan-out.

Consumers:

1. Verify the QStash signature (or internal secret).
2. Check the chaos switch in Redis.
3. Claim `event_id` in `processed_events` inside the work transaction.
4. Apply the projection / journal / stock movement.
5. Emit a trace to `reporting-service`.

The **Inspector** page shows every trace with status, latency, error, and the original payload. It also exposes chaos switches for `inventory-service`, `ledger-service`, and `reporting-service`. Setting a switch to down makes that consumer fail on its next event, which leaves a visible failed trace; replaying that trace re-dispatches the original envelope to all consumers with the same `event_id`, so consumers that already applied it skip the duplicate and only the failed one performs work.

---

## Load test

```bash
# against the local compose stack
k6 run loadtest/checkout.js

# against a deployed POS service
BASE_URL=https://kasa-pos.vercel.app k6 run loadtest/checkout.js
```

The script ramps to 25 VUs, mixes cash and QRIS sales, uses fresh `client_tx_id` values, and asserts that the server-priced total equals `subtotal - discount + tax`. Thresholds: 95% of checkouts under 900 ms, fewer than 2% failures.

---

## Deployment: Vercel + Supabase + Upstash

### 1. Supabase

1. Create a Supabase project.
2. Copy the **Session Pooler** connection string (IPv4, port `5432`, host `*.pooler.supabase.com`), not the Transaction Pooler (`6543`) URI. Append `sslmode=require` if it is not already present.

   Use Session Pooler because Kasa relies on per-schema `search_path`, unqualified tables, session advisory locks, and embedded per-schema migrations. Transaction Pooler requires rewriting those pieces to schema-qualified SQL or `SET LOCAL search_path` inside every transaction.

3. Run the schema bootstrap once against the database:

   ```bash
   psql "$DATABASE_URL" -f infrastructure/postgres/init.sql
   ```

   Each service then applies its own embedded migrations on first boot, inside its own schema, guarded by a Postgres advisory lock.

   Supabase Free projects start with a `postgres` database; Kasa creates `pos`, `inventory`, `ledger`, and `reporting` schemas inside it. Four services × `MaxConns=4` is safe on Free if the project's pooler size is at least 16; lower `MaxConns` if Supabase reports pooler saturation.

### 2. Upstash Redis

1. Create a Redis database.
2. Copy the REST URL and token into `REDIS_REST_URL` and `REDIS_REST_TOKEN` for every service.

### 3. Vercel projects

Create **one Vercel project per service** (four Go projects plus the web app). For each Go project:

- Root directory: `services/<service>`
- Framework preset: Other
- Build command: leave empty (Vercel builds `api/index.go`)
- Install command: leave empty
- Environment variables: `DATABASE_URL`, `REDIS_REST_URL`, `REDIS_REST_TOKEN`, `JWT_SECRET`, `INTERNAL_SECRET`, `CORS_ORIGINS`, the three peer service URLs, and the QStash variables for POS.

The `vercel.json` in each service rewrites every path to `/api/index.go`, and the Go entrypoint boots the pool and migrations once per warm instance.

For the web app:

- Root directory: `apps/web`
- Framework preset: Next.js
- Environment variables: `NEXT_PUBLIC_POS_URL`, `NEXT_PUBLIC_INVENTORY_URL`, `NEXT_PUBLIC_LEDGER_URL`, `NEXT_PUBLIC_REPORTING_URL`
- Set `CORS_ORIGINS` on each Go service to the web app's production origin.

### 4. QStash

1. Create a URL group with three destinations:
   - `https://<inventory>/api/v1/events`
   - `https://<ledger>/api/v1/events`
   - `https://<reporting>/api/v1/events`
2. Set `QSTASH_URL_GROUP` and `QSTASH_TOKEN` on `pos-service`.
3. Copy the current and next signing keys into `QSTASH_CURRENT_SIGNING_KEY` and `QSTASH_NEXT_SIGNING_KEY` on **all** services.
4. Create a QStash schedule that POSTs to `https://<pos>/api/v1/internal/outbox/flush` (for example every five minutes) to retry any failed publishes. The request is signed, so no extra header is required.

Because the Vercel Hobby plan only offers a daily cron, QStash schedules are used for outbox flushing rather than `vercel.json` crons.

### 5. Post-deploy checks

```bash
curl https://<pos>/health
curl https://<inventory>/health
curl https://<ledger>/health
curl https://<reporting>/health
```

Open the web app, complete a sale, and confirm:

- the receipt appears in POS,
- stock movements appear in Inventory,
- a balanced journal appears in Ledger,
- the daily and menu projections move in Reports,
- three `PROCESSED` traces appear in the Inspector.

---

## Demo roles

| Role | Can do |
| --- | --- |
| `OWNER` | Everything, including chaos switches and manual journals |
| `CASHIER` | Checkout, shifts, void is hidden |
| `INVENTORY` | Ingredients, restock, adjustments, recipes |
| `FINANCE` | Journals, statements, void, replay |

Tokens are stateless HS256 and expire after 12 hours. They are demo credentials, not a production identity system.

---

## Trade-offs and non-goals

- **Demo auth.** The token endpoint issues any role on request. Replace it with an identity provider before handling real money.
- **Single-currency, single-tax-rate.** The model assumes IDR and an explicit tax amount per sale.
- **No offline queue yet.** The PWA is installable and the API exposes a batch sync endpoint, but the browser does not yet persist unsent sales in IndexedDB.
- **No multi-region.** Supabase and Upstash are regional; the services are stateless and can be redeployed, but there is no active-active write model.
- **Migrations run at boot.** Fine for this scale; a larger deployment should run them as a separate release step.

---

## License

Private project. All rights reserved.
