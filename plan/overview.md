# auth-host-hardening-decisions: mod-core slice

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

This is a federated follow-on plan, auth-host-hardening-decisions, spanning docs-mf-standards, mod-core, mod-users, app-mfmanager and app-mftodo, in that dependency order. It implements user decisions on open items left by the completed managed-login-auth-host plan (mod-users as first-party authorization host; client apps in remote host mode via AUTH_HOST_URL). The decided changes: (a) in remote host mode, mod_users-writing business routes (principal disable/credentials, party profiles/managed-users/authn-policy/credential-authorizations/confinements, profile PATCH) are unmounted (404) in mod-users; (b) a delegated child session acts as the host token's profile (nullable profile column on the login_handoff challenge in the baseline SQL); (c) a failed bearer on POST /v1/session/authorize answers 401 unauthenticated; (d) the host refuses direct sign-in (password, email code, register, OIDC, guest) for registered client-app slugs; (e) a handoff redemption refused for a gate or liveness reason spends the code; (f) core error code rate_limited maps to HTTP 429 (optional Retry-After), returned by the rate-limited authorize/handoff/token routes; (g) doc corrections (CORS allow-list = origins of unarchived apps; remote-mode client apps need no access to oidc_config/oidc_providers and the accurate mod_users SELECT statement; stale app-mftodo 8080 claims in app-mfmanager). Out of scope: party owner login grant actor group, integration-test fail-closed (:5433) work, mod-authz/mod-core/mod-tasks/mod-tags pin bump decisions, authorize-page client-side redirect hardening, published-image.md. Standing rules: test system, no backward compat or data migration; schema only in static baseline files; no new scripts/Makefile targets; never touch Postgres on :5433; never hand-edit pin SHAs (use the repo's own pin/submodule update targets); durable docs describe the current model only (banned-phrase grep: deviat|exception|previously|used to|no longer|replaces|instead of the old|formerly), no plan/finding/phase citations in durable docs; commits end with a blank line then 'Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>'.

## Purpose and scope

This is the mod-core slice (second in dependency order). It adds the reserved core error code `rate_limited` to the shared `apiresp` package so mod-users can return it from its rate-limited authorize, handoff and token routes. The design-doc row for the code, and the Go sentinel name `ErrRateLimited`, are added by the docs-mf-standards slice (first in order) to `docs/mf-standards/architecture/api-response-design.md`; mod-core consumes that standard through its submodule and does not edit it.

In scope: the sentinel, the 429 status mapping and safe public message in `WriteError`, an optional `Retry-After` header, unit tests, and every place mod-core enumerates reserved codes (AGENTS.md, README.md, `api/openapi.fragment.yaml`, GUI code comments, architecture docs). Out of scope: any rate-limiting logic itself (mod-users owns it), pin bumps of this module in consumers (the manager runs the repo's own pin targets), and the standards submodule content.

## Current status

Planned; not started. Phase 2 holds two parallel-eligible tasks, phase 3 is the architecture-doc review.

## Overview

Wire contract decisions (the implementer applies these; they follow the existing `Conflict` / `Unprocessable` patterns in `api/apiresp`):

- `ErrRateLimited = errors.New("rate_limited")` in `errors.go`; `classify` maps it to `("rate_limited", 429)`; `publicMessage` returns a fixed safe summary ("too many requests; try again later").
- `RateLimited(retryAfter time.Duration) error` builder in a new `ratelimited.go`, mirroring `conflict.go`: the returned error satisfies `errors.Is(err, ErrRateLimited)` and carries the hint. `WriteError` sets `Retry-After` to whole seconds (rounded up, minimum 1) only when the hint is positive; a plain `ErrRateLimited` (or a zero/negative hint) writes 429 with no `Retry-After`. The header is set before the body is written. No change to `WriteJSON` or to the signature of any existing function.
- `service.ErrRateLimited` alias in `api/service/errors.go`, matching the existing aliases.

Phases:

1. Phase 2, `rate-limited-code`:
   - [001 apiresp-rate-limited](./phase-02-rate-limited-code/001-apiresp-rate-limited.md): code, mapping, Retry-After, tests. Parallel-eligible with 002.
   - [002 document-rate-limited](./phase-02-rate-limited-code/002-document-rate-limited.md): AGENTS.md, README.md, openapi fragment, GUI comments and test. Parallel-eligible with 001.
2. Phase 3, `doc-updates`: [001 update-architecture-docs](./phase-03-doc-updates/001-update-architecture-docs.md), after phase 2.

Success criteria: `go test ./...` (unit, no integration tag, never Postgres on :5433) passes in `api/`; the GUI tests pass; the banned-phrase grep is clean over added durable text.
