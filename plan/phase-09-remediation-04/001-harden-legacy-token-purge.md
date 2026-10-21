# Make Legacy Token Purge Best-Effort And Run Once

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings `XFM6` and `koge`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. `purgeLegacyLocalToken` never throws: an exception from accessing `window.localStorage`, or a null/undefined `localStorage`, is caught and ignored.
2. `onUnauthenticated` removes the live `sessionStorage` `auth_token` before attempting the legacy purge, then redirects, even when the purge fails.
3. The default `getToken` path purges the legacy `localStorage` token at most once per page load (module-level once flag), with a test-only reset so seeded-after-load tests stay deterministic; the 401 path keeps purging.
4. The legacy `localStorage` value is still never read as a credential.

## Validation

1. `gui/src/lib/api-client.test.ts` cases: localStorage getter throws -> `getToken` returns the sessionStorage token and `onUnauthenticated` still clears sessionStorage and redirects; localStorage null -> same; `removeItem` called once across repeated `getToken` calls; existing purge assertions still pass.
2. `gui` `bun test`, `bun run typecheck` and `bun run build` pass.

## References

- Finding `XFM6` in this plan's `plan/findings.yaml`.
- Finding `koge` in this plan's `plan/findings.yaml`.

## Status

- Outcome: succeeded (2026-10-21).
- Validation: api-client tests (30 pass), `bun test` (139 pass), `bun run typecheck`, `bun run build` all passed.
- Files: `gui/src/lib/api-client.ts`, `gui/src/lib/api-client.test.ts`.
