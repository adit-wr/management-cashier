-- Kasa local infrastructure bootstrap.
-- Each Go service owns one isolated PostgreSQL schema and runs its own
-- idempotent migrations on boot (schema_migrations per service).
CREATE SCHEMA IF NOT EXISTS pos;
CREATE SCHEMA IF NOT EXISTS inventory;
CREATE SCHEMA IF NOT EXISTS ledger;
CREATE SCHEMA IF NOT EXISTS reporting;
