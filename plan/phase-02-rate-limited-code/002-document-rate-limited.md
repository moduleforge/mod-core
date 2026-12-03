# Document rate_limited in Module Docs, OpenAPI Fragment, and GUI Notes

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Make every place mod-core enumerates reserved error codes or describes the `apiresp` surface list `rate_limited`. Describe the current model only. Parallel-eligible with the Go implementation task; use these names: sentinel `ErrRateLimited`, builder `RateLimited(retryAfter time.Duration) error`, status 429, optional `Retry-After` header in whole seconds.

## Requirements

1. `AGENTS.md`: in the `apiresp/` row of the key-packages table, add `ErrRateLimited` to the sentinel list context and describe `RateLimited(retryAfter)` (429, reserved code `rate_limited`, optional `Retry-After` seconds written by `WriteError`); in the `service/` row add `ErrRateLimited` to the alias list. In the `useApiError` bullet (GUI error toolkit) state that `rate_limited` is not inline-routed and is dispatched to the toast provider like any other non-inline code.
2. `README.md`: in the Go API library bullet, mention `rate_limited` (429) alongside the other apiresp contract pieces only if the bullet enumerates codes or helpers; otherwise leave it unchanged.
3. `api/openapi.fragment.yaml`: wherever the fragment's description enumerates statuses or error codes (the "Error precedence" section, the `Error` schema's `code` description), note that a rate-limited route answers `429` with code `rate_limited` and an optional `Retry-After` header. Do not add routes. If there is no natural enumeration, add a single sentence to the wire-behavior list.
4. GUI comments: update the reserved-code list in the `code` doc comment in `gui/src/lib/api-types.ts` to include `"rate_limited"`; extend the `INLINE_CODES` / toast-routing doc comment in `gui/src/lib/use-api-error.ts` (and the matching text in `gui/src/ErrorBanner.tsx` if it lists non-inline codes) to name `rate_limited` as toast-worthy. Add one test in the existing `use-api-error` test file asserting a `rate_limited` error is dispatched to the toast and yields no field or banner error, following the file's existing test style. Do not change routing logic.
5. Check `docs/architecture/*.md` and `gui/README.md` for reserved-code enumerations; update any found. Do not edit `docs/mf-standards/` (a submodule, owned elsewhere).
6. Durable text must describe the current model only: no plan, phase, finding or task citations, and none of the phrases deviat, exception, previously, used to, no longer, replaces, instead of the old, formerly. Grep the added lines.

## Validation

- `git diff` touches only the files above; `grep -rn rate_limited AGENTS.md api/openapi.fragment.yaml gui/src` shows the new mentions.
- Banned-phrase grep (`deviat|exception|previously|used to|no longer|replaces|instead of the old|formerly`) over added lines returns nothing.
- GUI tests pass using the repo's existing test command (see AGENTS.md test commands), including the new test.
- OpenAPI fragment still parses as YAML.

## Status

succeeded, 2026-12-03. AGENTS.md, api/openapi.fragment.yaml, gui/src/lib/api-types.ts, gui/src/lib/use-api-error.ts and its test updated; README.md and docs/architecture left unchanged (no code enumeration). GUI tests: 140 pass.
