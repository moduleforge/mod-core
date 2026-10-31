# Purge Legacy LocalStorage Auth Token In GUI API Client

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes finding `g1hZ`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. The default auth handler in gui/src/lib/api-client.ts removes any 'auth_token' left in localStorage, on first use or in onUnauthenticated, without ever reading it as a credential.

## Validation

1. api-client.test.ts asserts that a token seeded in localStorage is ignored and removed; the gui tests, typecheck and build pass.

## References

- Finding `g1hZ` (type:security) in this plan's plan/findings.yaml.

## Status

- Outcome: succeeded
- Date: 2026-10-21
- Validation: `api-client.test.ts` 25 pass / 0 fail; full gui `bun test` 134 pass / 0 fail; `bun run typecheck` exit 0; `bun run build` exit 0. Logs under `.flow/validation-logs/` (01 to 04).
- Source files: `gui/src/lib/api-client.ts` (default handler purges legacy `localStorage` `auth_token` via `removeItem` only, on each default `getToken` and in `onUnauthenticated`; never read), `gui/src/lib/api-client.test.ts` (added removal assertions for the request path and the 401 path).
- Decision: purge runs on every default token lookup rather than once at first use, so tests that seed localStorage after module load stay deterministic; `removeItem` is idempotent.
