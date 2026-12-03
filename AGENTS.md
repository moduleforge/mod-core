# AGENTS.md — mod-core

This file is the canonical reference for contributors and AI agents working on this codebase. It covers purpose, package layout, build and test commands, code-generation workflow, and conventions. Claude Code-specific guidance is in `.claude/settings.local.json`.

## Project overview

`mod-core` is the foundational domain model for the ModuleForge platform. It defines the `entities` table and the full entity-subtype hierarchy built on it — `legal_entities`, `natural_persons`, `organizations`, `service_accounts`, and `apps` (an admin-managed application registry, a concrete entity subtype analogous to `service_accounts`) — owns UUID generation and assignment for every entity in the system, and exposes the service-layer abstractions (Entity interface, entity types, observers, cipher) that peer modules depend on.

The module ships three sub-projects:

- `model/` — Postgres schema (goose migrations) and sqlc-generated Go query code (`github.com/moduleforge/core-model`)
- `api/` — Go HTTP handlers, service layer, and all cross-cutting library packages (`github.com/moduleforge/core-api`)
- `gui/` — TypeScript/React component library (`@moduleforge/core-gui`, including the router-agnostic `HomeAppSwitcher` header control — see [gui/ error and toast toolkit](#gui-error-and-toast-toolkit)), consumed by a composing app through a [bun workspace](./docs/mf-standards/building-applications.md#first-time-setup) that app owns — this repo does not publish or declare that workspace itself

See [docs/mf-standards/manifest-spec.md](./docs/mf-standards/manifest-spec.md) for the authoritative manifest specification that describes how mod-core integrates with mfgen and the application composition layer.

## Prerequisites

| Tool | Min version | Purpose |
|---|---|---|
| Go | 1.21+ | `model/` and `api/` sub-projects |
| Bun | 1.x | `gui/` component library and root aggregator |
| GNU make | 4.x | Build orchestration (use `gmake` on macOS if needed) |
| sqlc | v1.28.0 | Go query code generation (`model/`) |
| goose | latest | Database migrations (`model/`) |
| Docker | any recent | Ephemeral shadow Postgres for `make lint` in `model/` |

> macOS ships BSD make. Install GNU make with `brew install make` and invoke as `gmake`, or ensure `/usr/local/bin` is before `/usr/bin` in `PATH`.

> Initialize the `docs/mf-standards` git submodule in every new checkout and worktree, including plan and task worktrees: `git submodule update --init docs/mf-standards`. This file and other docs link into `docs/mf-standards/`, which dangles until the submodule is initialized.

## Build commands

```sh
make build           # build model (sqlc generate), api (go build ./...), and gui
make test            # unit-test api; unit-test + typecheck gui (model has no unit tests)
make lint            # lint model (shadow-DB migrations; needs Docker), api (go vet + gofmt), gui (tsc typecheck)
make clean           # remove build artifacts from all sub-projects
```

Sub-projects can be built directly:

```sh
cd model && make build       # sqlc generate (idempotent if sqlc not installed and db/ exists)
cd api   && make build       # go build ./...
cd gui   && bun run build    # Vite/tsup bundle
```

## Test commands

```sh
make test                    # unit tests (api) + gui test + gui typecheck
cd api && make test          # go test ./...
cd api && make lint          # go vet ./... + gofmt check
cd api && make lint-fix      # gofmt -w .
cd gui && bun run test       # bun test (component/unit tests)
cd gui && bun run typecheck  # tsc --noEmit
cd model && make verify      # goose validate + sqlc compile
cd model && make lint        # apply migrations to ephemeral Postgres (requires Docker)
```

### Integration tests (throwaway Postgres)

The `//go:build integration` suites (in six packages) run against a throwaway Postgres 16+
container with a unique name and a random host port. Run from the repo root:

```sh
name="mod-core-integ-$(openssl rand -hex 4)"
docker run -d --rm --name "$name" -e POSTGRES_USER=users -e POSTGRES_PASSWORD=users \
  -e POSTGRES_DB=postgres -p 127.0.0.1::5432 postgres:16
port="$(docker port "$name" 5432/tcp | head -1 | sed 's/.*://')"
until docker exec "$name" pg_isready -U users >/dev/null 2>&1; do sleep 1; done
(cd api && CORE_DEV_PG_HOST=127.0.0.1 CORE_DEV_PG_PORT="$port" \
   go test -tags=integration -p 1 -count=1 ./...)
docker rm -f "$name"
```

- `CORE_DEV_PG_HOST`: Postgres host. When set, the `users-module-postgres`
  container check is skipped and an unreachable Postgres fails the run.
- `CORE_DEV_PG_PORT`: Postgres port (default `5432`).
- `goose` must be on `PATH`.

Do not use `make dev.start` or the shared `users-module-postgres` container
for this on a shared Docker host. See the header of
[`api/authz/setup/grant_table_integration_test.go`](api/authz/setup/grant_table_integration_test.go)
for detail.

## Database migrations

Migrations live in `model/migrations/` and are managed with goose. They run automatically on host-application startup. To run or inspect manually:

```sh
cd model
make migrate.up                       # apply pending migrations to DATABASE_URL
make migrate.status                   # show current migration status
make migrate.new NAME=add_foo_column  # create a new numbered migration file
```

The default `DATABASE_URL` is `postgresql://core:core@localhost:5432/core?sslmode=disable`. Override by setting the environment variable before invoking make.

**`public` precondition.** Migrations must run with `public` as the current schema (the first existing schema on the connection's `search_path`). The baseline's function bodies are pinned to `search_path = public, pg_temp` and `public.`-qualified, so mod-core's relations (`entities`, `types`, ...) must be created in `public`, and a guard at the top of `0001_baseline.sql` aborts with a clear error when `current_schema()` is not `public`. A connection whose `search_path` puts an already-existing schema (for example a per-app schema) ahead of `public` is unsupported. See [docs/architecture/type-entities.md](./docs/architecture/type-entities.md#the-public-precondition).

**Numbering.** mod-core's declared range is 1-99 (`migrations.range` in `moduleforge.module.yaml`). The pre-release history is collapsed into `0001_baseline.sql`; post-release migrations append as the next number after the baseline (`0002`...`0099`), strictly increasing, and an applied migration is never edited after release. Tracking tables are per-module (mod-core's is `goose_db_version_core`), but composing apps (for example mod-users' `make compose`) flatten every module's migration files into one directory, so numbers must be unique across modules: core 1-99, users 100-199, audit 400s, authz 500s, tasks 600s, billing 900s (the allocation table under SQLSTATE allocation below lists the matching `MF` code blocks). Cross-module ordering, where required, is declared via the module manifest's `migrations.after` edge; mod-core is the star-topology root and needs no `after:` edge. Migrations are applied automatically at host-application startup via `model/migrations.Migrate`. See [`docs/mf-standards/manifest-spec.md`](./docs/mf-standards/manifest-spec.md) §5 for the full convention.

## Code generation (sqlc)

`model/db/` is generated from SQL in `model/queries/`. After editing a query file:

```sh
cd model && sqlc generate
# or equivalently:
cd model && make gen
```

Row-locking reads live in `model/lockqueries/` and generate into the separate `model/dblock/` package (`dblock.New(tx)`), so they do not extend the `coredb.Querier` interface that downstream modules' test fakes implement in full. Currently: `GetProfileByEntityIDForUpdate` (the `GetProfileByEntityID` columns `FOR UPDATE`; returns `dblock.Profile`, which converts to `coredb.Profile` with a plain type conversion). Use it inside a transaction.

The generated files are committed to the repo. `make clean` in `model/` removes `model/db/` — restore with `git checkout HEAD -- model/db/` if needed.

## Key types and packages

All packages below live under `api/` (`github.com/moduleforge/core-api`).

| Package | Purpose |
|---|---|
| `entity/` | `Entity` interface + concrete service-layer types (`LegalEntity`, `NaturalPerson`, `Organization`, `Principal`, `ServiceAccount`, `SystemActor`, `Profile`). There is no Go `User` type; the `user` type is defined by mod-users. These are not DB row structs; they carry the resource slug, internal entity ID, and public UUID. `apps` is also an entity subtype (fundamental type `app`, child of `entity`) but has no service-layer type here — it has no `EntityView` sub-type data or encrypted fields, so it's served directly by a dedicated `httpapi.AppsHandler` instead (see the `httpapi/` row below). Also home to `Resolver`: `Resolve` does policy-based miss handling, and `AuthorizeResolve` authenticates, resolves with a miss always masked to 403, then authorizes (the helper for 403-before-404; see [docs/mf-standards/architecture/http-error-precedence.md](./docs/mf-standards/architecture/http-error-precedence.md)). |
| `observer/` | `MutationObserver` interface and `ObserverGroup` concrete type. `ObserverGroup` fans out to N observers with configurable error policy (`PolicyPropagate` / `PolicySwallow`). In-tx dispatch is serial in attach order on the shared tx; `ObserveAfterCommit` (and in-tx dispatch with a nil tx) runs in parallel. Provides `Observe`, `MustObserve`, `MayObserve` per-call-site policy overrides, and `ObserveAfterCommit` for post-tx hooks. `Add` registers app-level observers on an existing group (concurrency-safe, intended for a startup hook); `WithPolicy` / `WithLogger` views share membership with their source group. See [docs/architecture/observer-registration.md](./docs/architecture/observer-registration.md). |
| `fieldcrypto/` | Public façade for the versioned, multi-key AES-256-GCM field cipher. `field_crypto_keys` (defined in `0001_baseline.sql`, see the `model/migrations/` row below) is the single source of truth for **every** key version — exactly one active key plus an indefinite number of retired, decrypt-only keys. `NewFromEnvOrGenerate` loads the usable key set from the table; on an empty table it bootstraps version 1 from `CORE_FIELD_KEY_HEX` when set, otherwise from freshly generated random bytes, and concurrent first-boot callers converge on the same key via the table's one-active partial unique index. `CORE_FIELD_KEY_HEX` is a **first-boot-only bootstrap seed**, not an ongoing supply mechanism: on every later boot its bytes must either match the active key exactly (proceeds silently) or construction **fails loudly**, naming `POST /v1/field-crypto-keys/rotations` as the correct way to change the active key — this replaces the old "env set always wins" behavior, and the env-only constructor that previously implemented it is gone. Stored blobs carry a 4-byte version prefix (`version` + `nonce(12)` + `ciphertext` + `tag(16)`, the version bytes bound as AEAD AAD); a read of a blob written under a retired key transparently re-encrypts and persists it under the active key (see the `httpapi/` row below for how a rotation is triggered, and `service/`'s `RotatingCipher` for where the write-back happens). Rotation is **lazy** — a row that is never read is never re-encrypted, so a retired key is discardable only once every stored blob under it has actually been read, never after a fixed interval. A process reloads its key set on meeting an unknown version (rate-limited) and also on a TTL (60s) before every encrypt, so a replica keeps encrypting under a retired key for up to that TTL after a peer rotates — see [Conventions](#conventions) for the compromised-rotation implication. Implementation lives in `internal/fieldcrypto/`; this package re-exports only what callers outside core need. |
| `service/` | `Services` aggregate wrapping `EntityService`, `NaturalPersonService`, `OrganizationService`, and `ServiceAccountService`. `OrganizationService` (`organization.go`) creates an organization owned by the acting profile's ownership subject (`AuthorizeTypeIn` against `ResolveOwnershipSubject`, then `CreateEntity`) and encrypts `tax_id` with the same envelope as `natural_persons.ssn`. Constructed via `service.New(...)` and passed to `httpapi.NewRouter`. `EntityView` is the composite per-entity read model (`ResolveEntityView`, `EntityService.ResolveView`): views exist for `natural_person`, `organization`, `service_account` (label, app uuid, `disabled_at`), `system_actor` (slug, name), `profile` (holder uuid, party uuid, status, source) and `type`, and any other type (for example `user`) yields a minimal view of kind and uuid; internal ids never appear in a view. `CreateEntity(ctx, q, typeID, opts...)` (with `WithOwner`, `WithoutOwner`, `ResolveOwnershipSubject`) is the one way to create an entity: `created_by_profile_id` is `opctx.ProfileID` and the owner defaults to the acting profile's ownership subject; it maps owner-domain (`MF003`) and profile-invariant (`MF004`) violations to errors wrapping `ErrInvalidInput` with fixed text, and it does not authorize (callers authorize first, with `AuthorizeTypeIn` against `ResolveOwnershipSubject`). `ServiceAccountService.Create` (input `Label`, optional `AppUUID` and `OwnerUUID`) requires the acting profile to be held by a user, resolves the owner (default `ResolveOwnershipSubject`, which must be non-NULL), authorizes `AuthorizeTypeIn` (the optional `AppUUID` binding is descriptive metadata needing no authority over the app; an unknown or archived app gives the same 422 `service_accounts.app_not_found` after authorization, which lets an authorized caller learn whether an app UUID names a live app, an accepted disclosure; consumers must not treat `service_accounts.app_id` as authority), then writes the entity, principal, `service_accounts` row and the account's personal profile in one transaction (the deferred one-personal-profile check runs at commit); `CreateServiceAccountInTx(ctx, tx, typeSlug, in)` does the same in a caller-supplied transaction for `service_account` or any descendant type (app-mfmanager's `app_service_identity`) and leaves the commit and `ObserveAfterCommit` to the caller. `OrganizationService.CreateInTx(ctx, tx, in, opts...)` is the trusted, non-authorizing variant of `Create` for callers composing organization creation into their own transaction: the owner comes from `WithOwner`, `WithoutOwner` and `WithCreatedBy` (default: `CreateEntity`'s), normalization, validation, `tax_id` encryption and the in-tx `create organization` observation are shared with `Create`, it returns the organization, the entity uuid and the entity id, and the caller commits and calls `ObserveAfterCommit`. `NaturalPersonService.Create` owns the person by the creator's ownership subject (never itself); `CreateInTx` takes `OwnerID` and `CreatedByProfileID` in its input (`WithCreatedBy` is the matching `CreateEntity` option). `SystemActorProfileID(ctx, q, slug)` (`system_actor.go`) returns a system actor's personal profile id for trusted code that then calls `opctx.WithSystemActor`; an unknown slug is `ErrNotFound`. `RotatingCipher.DecryptOrganizationTaxID` decrypts `organizations.tax_id`. Its sentinel errors (`ErrNotFound`, `ErrForbidden`, `ErrInvalidInput`, `ErrConflict`, `ErrUnprocessable`, `ErrRateLimited`) alias the canonical `apiresp` sentinels below. Also home to `DisplayService` (`NewDisplayService`), which resolves and authorizes an entity UUID then dispatches through a `*display.Registry` to render its human-readable name; declared in the module manifest as the `displayService` service. |
| `authz/` | `Authorizer` and `OpResolver` interfaces. Implementations are consumer-supplied (e.g. mod-users' production authorizer). The effective actor is `opctx.ProfileID`; a conforming `Authorize` evaluates, in order, the wildcard arm (operator actors only), entity and type-entity grants (scope `entity`), owned-scope grants, and the own arm (`owner_id = profile_own_subject(actor)` and the operation's `ownership_confers`; `impersonate` is never conferred by ownership). It trusts the installed `AuthContext` (including the invariant that an impersonating context carries a session, which the host's authentication middleware guarantees by deriving both from the same session row), applies the operation-level assurance gate (exempting only `opctx.IsSystemActor` contexts and the anonymous context; a sessionless, credential-less context without the marker is not exempt), may apply further implementation-level gates in a prelude before the arms (for example refusing an actor outside the target's owning party whose session or credential does not meet that party's policy; the same predicate must then be supplied to the list side through the row-filter hook, and the `OwnerScopedTypeAuthorizer` arms are subject to the same gates), and returns an assurance refusal as the shared `apiresp.ActionRequired` error so `WriteError` renders it as an action. An `Authorize` target is always an `entities.id` (or nil), never a `types.id`. Type-level checks (admin-gated `create`, type-scoped `list`) go through the optional `TypeAuthorizer` capability and its `AuthorizeType(ctx, az, op, typeID)` helper, which fails closed and falls back to `Authorize(ctx, op, nil)`. An implementation answers wildcard grants plus grants on the exact type's entity (`types.entity_id`), held directly or through target groups; a grant on a type's entity also covers every instance of exactly that type, for every operation in its closure (see the [warning in docs/architecture/type-level-authorization.md](./docs/architecture/type-level-authorization.md#type-entities)). An owner-scoped type check (create or list resources of a type within an owner) goes through the optional `OwnerScopedTypeAuthorizer` capability and `AuthorizeTypeIn(ctx, az, op, typeID, ownerID *int64)`: a nil `ownerID` delegates to `AuthorizeType`; a nil `az` (including typed-nil), `typeID <= 0`, or `*ownerID <= 0` fails closed with `apiresp.ErrForbidden`; an `az` without the capability falls back to `AuthorizeType`, never to `Authorize` with a non-nil target. Also home to `RequireAuthenticated`, an authentication-only free function that returns `apiresp.ErrUnauthenticated` when ctx has no `AuthContext` or the `AuthContext` is `Anonymous` (the anonymous actor no longer passes the 401 gate); it is deliberately not an `Authorizer` method, so existing implementations are unaffected. Also `RequireAuth(next http.Handler) http.Handler`, a chi-compatible 401 middleware over `RequireAuthenticated` (anonymous-aware, via `RequireAuthenticated`); mount it after the opctx-populating middleware, never on public routes. See [docs/mf-standards/architecture/http-error-precedence.md](./docs/mf-standards/architecture/http-error-precedence.md). |
| `authz/setup/` | Installs the authorization SQL functions and grant tables for a composing app (`ApplyFuncs`, `GrantTableGenerator`). The canonical function list includes `profile_own_subject`, and the generated access functions cover owned-scope grants and the own arm (`owner_id = profile_own_subject(actor)` with the operation's `ownership_confers`). Optional row-filter hook: `NewRowFilterGenerator(inner, "schema.function")` wraps any generator's body (ordinarily `NewGrantTableGenerator()` or a module's decorator around it) so every row, from every arm, passes through a module-supplied `BOOLEAN` predicate `(p_actor_entity_id, p_entity_id, p_owner_id, p_session_id, p_credential_id, p_system_actor)`; NULL and false drop the row. The access-function signature is unchanged: `BindAuthInputs(ctx, tx)` binds the request's `AuthContext` session id, credential id and system-actor marker (`opctx.IsSystemActor`) as transaction-local settings that the generated call passes to the predicate (0 when the context has no session or credential, false when it is not a system actor), and a list query outside a bound transaction passes NULL for all three, which the predicate must treat as untrusted (fail closed). The predicate name is validated (`schema.function`, lower_snake_case, no system or canonical-name schema) and left as written by qualification. A module that adds an implementation-level gate (such as an owning party's policy) to single-row `Authorize` must supply the same predicate here. Without the hook the generated text is byte-identical to before (golden test `testdata/grant_table_funcs.golden.sql`). `authz/setup/paritytest` (`Compare`) is test support that checks a module's list functions against its `Authorizer` under the binding. See [docs/architecture/type-level-authorization.md](./docs/architecture/type-level-authorization.md#the-row-filter-hook). |
| `types/` | `Resolver` that maps `fundamental_type_slug` strings to internal type IDs. Populated once at startup from the `types` table; safe to cache for process lifetime. It deliberately includes deprecated types, so it is the always-include override of the default rule that type lists hide them. Also home to `List(ctx, q, ListOptions{IncludeDeprecated})`, the type list helper (deprecated types hidden unless `IncludeDeprecated` is set; each `TypeInfo` carries its `EntityID`), `EntityTypeInfo` (the type a given type entity represents), `SentinelSlug` (`"type"`, the slug of the sentinel root type; reference it through the constant), `IsDeprecatedTypeError` (detects the SQLSTATE `MF001` raised when creating an entity of a deprecated type), and the SQLSTATE helpers `IsOwnerDomainError` (`MF003`, owner-domain violation), `IsProfileInvariantError` (`MF004`) and `IsPlatformSettingsError` (`MF005`), each matched through `pgconn.PgError` unwrapping. See [docs/architecture/type-entities.md](./docs/architecture/type-entities.md). |
| `display/` | Per-`(typeSlug, fieldName)` renderer registry. Modules register renderers for their own entity kinds; the registry dispatches at render time. A composing app obtains the single shared registry via `coreservice.NewDisplayRegistry`, which also registers mod-core's own builtin renderers; the module manifest provides it as the `displayRegistry` service. See [docs/architecture/display-name-http.md](./docs/architecture/display-name-http.md) for how a downstream module registers a renderer for its own entity type without a mod-core edit. |
| `opctx/` | The authority subject and request correlation for an operation. `AuthContext` (principal, profile, impersonator principal, session, credential, `ACR`, `AuthTime`, `Anonymous`, `SystemActor`) is installed with `WithAuthContext` and read with `Auth`; `ProfileID` returns the effective actor (the acting profile's `entities.id`, false when no `AuthContext`) for every ModuleForge module. Impersonation is `ImpersonatorPrincipalID` on the one `AuthContext`, not a second actor; a non-zero value implies a non-zero `SessionID`, which holds by construction because the host's authentication middleware reads both from the same session row (`WithAuthContext` does not validate it). `WithSystemActor(ctx, principalID, profileID)` is for trusted code only: it is the one thing that sets the explicit `SystemActor` marker, and `IsSystemActor(ctx)` is true only for a marked, non-anonymous, non-impersonating context with a positive `ProfileID`. Consumers key the assurance and owning-party gate exemption on `IsSystemActor` (and the anonymous context); a context with no session, no credential and no marker is not trusted. `WithRequestID` / `RequestID` carry the correlation string. Set by HTTP middleware; consumed by service methods and the `Authorizer`. The ids are internal and never leave the process. |
| `txhelper/` | Thin transaction-helper utilities used by service methods to open and commit pgx transactions. |
| `apiresp/` | Canonical shared response/error contract: the sentinel set (`ErrUnauthenticated`, `ErrForbidden`, `ErrNotFound`, `ErrInvalidInput`, `ErrConflict`, `ErrRateLimited`), `WriteJSON` (bare success encoder), `WriteError` (sentinel→status/code mapper and nested `{error:{code,message,details?}}` envelope encoder; logs 5xx via `slog` with request context and never leaks raw error text in the response body), and `InvalidInput(...)` (field-error builder producing the `FieldError`-carrying error `WriteError` surfaces as `details`). Also `RateLimited(retryAfter time.Duration)` (429 builder; reserved code `rate_limited`, satisfying `errors.Is(err, ErrRateLimited)`; a positive `retryAfter` is written by `WriteError` as a `Retry-After` header in whole seconds, and no header is written otherwise); `Conflict(...)` (409 builder carrying optional `FieldError` details, satisfying `errors.Is(err, ErrConflict)`); `ActionCode` (a module-registered action code paired with its bound 403/409/503 status) and `WriteActionRequired` (the third response writer, peer of `WriteJSON` and `WriteError`: writes the `{action:{code,message,path,data?}}` envelope with the code's bound status verbatim; panics unless `path` is application-relative); and `ActionRequired(action, message, path, data)` / `*ActionRequiredError` (the error `WriteError` renders as that action envelope, through `WriteActionRequired`, even when wrapped; same `path` guard, panics at construction; 403 and 409 actions unwrap to `ErrForbidden` and `ErrConflict`, others unwrap to nil). Additive error-precedence helpers (`WriteError` remains the only error mapper; rules in [docs/mf-standards/architecture/http-error-precedence.md](./docs/mf-standards/architecture/http-error-precedence.md)): `ErrUnprocessable` / `Unprocessable(...FieldError)` (reserved code `unprocessable_entity`, status 422, only after authorization); `DecodeJSON(w, r, dst, opts...) bool` (1 MiB default cap, rejects unknown fields and trailing data, optional `Validator`; options `WithMaxBytes` / `WithCodePrefix` / `WithAllowUnknownFields`; writes the 400 itself and returns false); `ParseUUIDParam(name, value)`; and the exported table-driven order-test package `apiresp/ordertest` (`ordertest.Run`). Every ModuleForge module is expected to import this in place of a copy-pasted response trio; mod-core's own `httpapi` package dogfoods it. |
| `httpapi/` | Chi router wiring and HTTP handlers for `/entities/*` routes. The organization routes (`organizations.go`: `POST /entities/organizations`, `GET`/`PUT /entities/organizations/{uuid}`) take `legal_name`, `legal_form` (required on create), `jurisdiction`, `registration_number` and `tax_id`, answer a bad `legal_form` with a stateless `400` (`organizations.legal_form_invalid`), and return `tax_id` with `tax_id_type: "TIN"`. `httpapi.NewRouter(deps)` returns a mountable `chi.Router`. Success and error responses are written via `apiresp.WriteJSON`/`apiresp.WriteError`. Also serves `GET /v1/entities/{uuid}/display-name`, which requires the same real `"read"` authorization on the target entity as every other single-entity read (masked `403` for a nonexistent or unauthorized UUID) and answers `200` with `display_name: null` — rather than an error — when the entity resolved and is readable but no renderer is registered for its type (or no display service is wired at all); see [docs/architecture/display-name-http.md](./docs/architecture/display-name-http.md) for the full contract and how a composed app wires the underlying registry. Also home to `apps.go`'s `AppsHandler` (`NewAppsHandler` / `RegisterAppRoutes`) — the admin-only top-level `/apps` CRUD (Create/List/GetApp/UpdateApp/DeleteApp; Create authorizes through `authz.AuthorizeType` with the resolved `app` type id, List authorizes with a nil target, and Get/Update/Delete authorize against the app's `entities.id`; create, update and read carry `invite_only`, default false, and an app is created unowned), declared as the `coreAppsHandler` service in the module manifest and mounted at `/v1/apps` via `RegisterAppRoutes` onto the shared `/v1` route tree (not through `httpapi.NewRouter`) — and to `field_crypto_keys.go`'s `FieldCryptoKeyHandler` (`NewFieldCryptoKeyHandler` / `RegisterFieldCryptoKeyRoutes`), the admin-only key-rotation surface: `GET /v1/field-crypto-keys` (inventory, no key material), `POST /v1/field-crypto-keys/rotations` (rotate, standard or `compromised: true`), `POST /v1/field-crypto-keys/{version}/mark-compromised`, and `PUT /v1/field-crypto-keys/{version}/grace`, declared as the `coreFieldCryptoKeyHandler` service and mounted onto the same shared `/v1` tree. Every route authorizes as `az.Authorize(ctx, "manage", nil)` — wildcard-grant-admin-only, including the read-only inventory route, since it discloses full rotation history. A successful rotation calls `Cipher.Reload` post-commit so the process that served the request converges immediately, but every other process keeps encrypting under the just-retired key for up to the key-set TTL (60s) — the 201 response is not the point at which a compromised key stops being used fleet-wide; see [Conventions](#conventions). `POST /entities/service-accounts` (`service_accounts.go`) also accepts optional `app_uuid` and `owner_uuid` and returns `profile_uuid`. Route order is 401 (`RequireAuth`, mounted at router level in `NewRouter` and, in `RegisterAppRoutes` / `RegisterFieldCryptoKeyRoutes`, inside an `r.Group` so a shared router's peer routes are not gated; anonymous-aware, so an `Anonymous` `AuthContext` is answered 401, and unknown paths under the core `/v1` catch-all answer anonymous callers 401 instead of 404), then stateless 400 (blank `given_name`/`family_name`/`legal_name`/`label` on the entity update and create routes; every field-crypto route, including `Rotate`, `MarkCompromised` and `SetGrace`, runs all stateless checks before its `manage` authorize; `apiresp.DecodeJSON`: unknown members, trailing data, empty body, 1 MiB cap; field-crypto routes keep a 4 KiB cap and use `field_crypto_keys.*` detail codes; codes `invalid_json_body` / `invalid_uuid` / `body_too_large`), then 403 (authorize, with `AuthorizeResolve` for `/v1/apps/{uuid}` and entity update/archive so a missing id is 403 for all callers including admins, and in-process service callers see `ErrForbidden` and need an authenticated actor in ctx), then 404/409 (`POST /v1/apps` and `PUT /v1/apps/{uuid}` return 409 `apps.slug_taken` on a unique violation of the `apps_slug_key` constraint; other constraints stay 500). `AuthorizeResolve` issues an extra `Authorize(ctx, op, &0)` on each masked miss; consumer authorizers must deny target 0 (audit logs show these calls). The `/v1` `NewRouter` manifest entry declares `scope: authenticated`. Downstream clients that may notice: core-gui `useApiError`, mod-users in-process callers, composing apps' GUIs. |

Model packages (`github.com/moduleforge/core-model`):

| Package | Purpose |
|---|---|
| `model/db/` | sqlc-generated Go query code. Do not edit by hand; regenerate with `make gen`. |
| `model/dblock/` | sqlc-generated row-locking reads from `model/lockqueries/` (`GetProfileByEntityIDForUpdate`), kept out of `model/db/` so `coredb.Querier` does not grow. Do not edit by hand; `make gen` regenerates it. |
| `model/migrations/` | goose migration files. The pre-release history is collapsed into a single `0001_baseline.sql` that defines the full entity hierarchy (`entities`, `legal_entities`, `natural_persons`, `organizations`, `principals`, `service_accounts`, `system_actors`, `profiles`, `apps`), plus `platform_settings` and `profile_policy_confirmations` — including the `app` fundamental-type seed, the FK-anchored `apps` table with its type-check trigger and `updated_at` column and trigger, the owner-domain invariant (the `entities_owner_within_domain` trigger: an entity's owner is NULL or a `user`/`legal_entity`, raising SQLSTATE `MF003`; `MF002` is retired and never reused, with the profile-invariant (`MF004`) and platform-settings (`MF005`) checks, and the SQL functions `core_create_entity`, `core_ensure_system_actor`, `is_profile`, `profile_ownership_subject`, `profile_own_subject`, `core_is_operator_profile` (false for an `ended` or `suspended` profile, for a profile whose holder has `principals.disabled_at` set, and for the `anonymous` system actor's profile) and `core_claim_operator_party`, and the seeded `anonymous` system actor; see [docs/architecture/entity-ownership.md](./docs/architecture/entity-ownership.md)), and the versioned, multi-row `field_crypto_keys` table that durably persists **every** AES-256-GCM field-encryption key version this database has ever used — exactly one active key (`retired_at IS NULL`, enforced by a partial unique index) plus an indefinite number of retired, decrypt-only keys, each with an optional `decryptable_until` grace deadline and a `compromised_at` flag (see the `fieldcrypto/` row above). Because the table is the single source of truth for every key version, a database dump now carries all active and retired key material — a strictly larger exposure than the prior env-only design, where key material never touched the database at all. The `types` registry pairs every type with an entity through `types.entity_id`: a sentinel root type `type` is seeded in the baseline, an `AFTER INSERT` trigger on `types` creates each type's entity (`SECURITY DEFINER`), and deferred commit-time checks keep the pairing total and one-to-one; type entities are never archived, the sentinel is never deprecated, and creating an entity of a deprecated type fails with SQLSTATE `MF001`. Every invoker-rights function that reads `entities`/`types` or calls `type_is_or_descends_from` is pinned to `search_path = public, pg_temp` and `public.`-qualified, and migrations must run with `public` as the current schema (see [Database migrations](#database-migrations)). See [docs/architecture/type-entities.md](./docs/architecture/type-entities.md). |
| `model/queries/` | SQL query files consumed by sqlc, one file per entity kind or concept (`entities`, `organizations`, `natural_persons`, `legal_entities`, `service_accounts`, `apps`, `principals`, `system_actors`, `profiles`, `platform_settings`, `profile_policy_confirmations`, `types`, `field_crypto_keys`). |

### gui/ entity forms and token storage

`gui/` ships the entity-editing components `NaturalPersonForm`, `OrganizationForm` (legal form, registration number, `tax_id`), `ServiceAccountForm` and `AccountEditor` (`AccountData` carries no `is_admin`). The api-client keeps the bearer token per tab in `sessionStorage` and sends every request with `credentials: 'omit'` (Bearer only, no authentication cookie); see [`gui/README.md`](./gui/README.md).

### gui/ error and toast toolkit

`@moduleforge/core-gui` (`gui/`) also ships a shared error/toast toolkit consumed by other modules' GUI packages:

- **`gui/src/lib/api-types.ts`** — wire types (`FieldErrorData`, `ApiError`, `ApiErrorResponse`), consumed by `gui/src/lib/api-client.ts`'s `ApiRequestError` class (`code`/`status`/`details`) and shared typed `request()` fetch wrapper. `request()` synthesizes `network_error`/status 0 on transport failure, redirects on `401` (`unauthenticated`) unless `skipAuthRedirect` is set, and never redirects on `403` (`forbidden`). Token storage and the redirect action are injectable via `configureApiClient({ getToken, onUnauthenticated })`, with an SSR-safe browser default. The default handler's destination is set with the optional `unauthenticatedRedirectUrl` option (default `/auth/login`; ignored when a custom `onUnauthenticated` is supplied): a same-origin path or an absolute `http:`/`https:` URL, with anything else — including an absolute URL carrying userinfo (`user@`, `user:pw@`) — making `configureApiClient` throw a `TypeError`. An absolute URL may point at any origin, so it must come from trusted application configuration, never user input; passing `undefined` keeps the current value. An optional `allowedOrigins: string[]` guard (also set via `configureApiClient`) rejects — throws `ApiRequestError('origin_not_allowed', ...)` before any network call — requests whose resolved target origin isn't in the list; unconfigured, this is a complete no-op.
- **`<FieldError>`** (`gui/src/FieldError.tsx`) and **`<ErrorBanner>`** (`gui/src/ErrorBanner.tsx`) — presentational widgets binding a `FieldErrorData`/`ApiError` to inline field-level and banner-level rendering; `<ErrorBanner>` wraps the existing `Alert` `destructive` variant.
- **`ToastProvider`/`useToast`** (`gui/src/lib/toast-context.tsx`, primitives in `gui/src/ui/toast.tsx`) — the transient/global toast surface, built on the existing `radix-ui` Toast primitive (no new dependency).
- **`useApiError(error, { fields? })`** (`gui/src/lib/use-api-error.ts`) — the single place the field/banner/toast routing rule lives: field-bound `details[]` entries go to `fieldErrors`; top-level `forbidden`/`not_found`/`conflict`/`invalid_input` (and unmatched `details[]` entries) go to `bannerError`; `network_error`/`internal_error`/rollback errors are dispatched to the toast provider; `rate_limited` is not inline-routed and is dispatched to the toast provider like any other non-inline code; `unauthenticated` is never surfaced inline; `unprocessable_entity` is routed inline (field/banner), not to a toast.

- **`<HomeAppSwitcher>`** (`gui/src/HomeAppSwitcher.tsx`; also exports `normalizeHomeAppStatus`, `isAllowedNavHref` and the `HomeAppSwitcherItem`/`HomeAppSwitcherChild`/`HomeAppSwitcherStatus`/`HomeAppSwitcherLinkProps`/`HomeAppSwitcherSlot`/`HomeAppSwitcherProps` types) — a router-agnostic header control for managed apps. Its rules, in summary:
  - **The label is an app slot.** The `home` prop is an app-rendered node shown verbatim and never altered; the app keeps its own home link and router semantics.
  - **Availability rule.** The switcher button renders only when `items` has at least one child across all roots (no special-casing of any app, root or count); otherwise only `home` renders.
  - **Allowed-origins policy.** An entry is navigable only if its `href` is an absolute `http:`/`https:` URL whose origin matches one of `allowedOrigins`; anything else renders as a non-navigating `aria-disabled` item. A custom `renderLink` must pass `href` through unchanged, because the guard validates that exact `href` and cannot see what the renderer emits.
  - **Status normalization.** `status` is normalized to `pending | running | stopped | failed | unknown`; a missing or unrecognized value becomes `unknown` (default text `Status unknown`), and `running` shows nothing.
  - **Placement boundary.** `HomeAppSwitcher` lives in core-gui because it is props-only and auth-agnostic. A future identity-bound header (user menu, or a combined user menu plus switcher) belongs in `users-gui` and should compose core-gui's `HomeAppSwitcher` rather than own it.
  - Props, usage, keyboard behavior and styling are documented in [`gui/README.md`](./gui/README.md#home-app-switcher).
- **Consumption.** There is no version bump or publish: `gui/package.json` stays at `0.0.0` and a composing app consumes this package through its own bun workspace (`workspace:*`). A consumer picks up a change from the merged `main` commit by rebuilding `dist/` (`bun run build` here, or the app's `make gui.deps`); apps that pin sibling repos refresh the pin with `make pins.update REPOS="mod-core"` in the app. See [`gui/README.md`](./gui/README.md#consuming-this-package-from-an-app).

All of the above are exported from `gui/src/index.ts`.

### gui/ design tokens

`@moduleforge/core-gui` (`gui/`) also ships the canonical `--mf-*` design-token system every
ModuleForge GUI package is expected to consume rather than hand-copying its own token set:

- **`gui/tokens/`** — the W3C DTCG (`$value`/`$type`) token sources: `base/` (raw primitives),
  `semantic/` (the `--mf-*` roles, including the mode-independent color/radius/spacing-container
  categories — see `layout.json` for the latter), `typography/`, and `component/` (a sparse
  escape-hatch namespace). See `gui/tokens/README.md` for the full tiering convention and the
  currently-enumerated role list.
- **`gui/style-dictionary/build-tokens.mjs`** — the Style Dictionary compiler that resolves those
  sources into the compiled bundle (`gui/tokens/dist/tokens.css`, gitignored — regenerate with
  `cd gui && bun run build:tokens`): baked `--mf-x-default` values, typed `@property`
  registrations, the Tailwind `@theme inline` mapping, and the `@utility container` block.
- **Two package stylesheet exports, for different purposes** — see `gui/README.md`'s "Two CSS
  exports" section for the full account:
  - `@moduleforge/core-gui/styles.css` — the compiled bundle; import to render mod-core's own
    components.
  - `@moduleforge/core-gui/tokens.css` — the Tailwind *source* bundle; import into a consuming
    app's own Tailwind entry point to get `bg-primary`, `rounded-md`, `max-w-content`, and the
    token-backed `container` utility available in that app's own markup.
- **`gui/tokens/CONTRACT.md`** — the fixed `--mf-*` consumption contract: fallback chaining,
  settable-vs-internal, `data-mf-theme` scoping, and the Tailwind `container` integration.
- **`gui/tokens/STYLE-PACKAGE-CONTRACT.md`** — the runtime style-package artifact contract: how a
  brand's compiled override bundle + brand-asset manifest is built and loaded at runtime, without
  rebuilding the app or `mod-core`.

## mountFromModule special case

mod-core's route block in `moduleforge.module.yaml` uses `innerMount: true`:

```yaml
routes:
  - prefix: /v1
    mountFromModule: corehttpapi.NewRouter
    innerMount: true
    scope: authenticated
    args:
      - service:coreDeps
```

`scope: authenticated` is set explicitly: mfgen treats an empty route `scope` as public (mfgen followup VFHF), so the generated server mounts `requireAuth` in front of `/v1/entities/*` only when the scope is stated. Keep it on this entry.

With `innerMount: true`, mfgen emits:

```go
r.Route("/v1", func(r chi.Router) {
    r.Mount("/", corehttpapi.NewRouter(coreDeps))
})
```

instead of the default:

```go
r.Mount("/v1", corehttpapi.NewRouter(coreDeps))
```

This distinction matters because other modules (e.g. mod-users) also register routes under `/v1`. A top-level `r.Mount("/v1", ...)` would create a chi prefix group that conflicts with subsequent `r.Route("/v1", ...)` calls in the same router, causing a duplicate-prefix panic. The `innerMount` flag makes the `/v1` group open (additive) rather than terminal (captured), so other modules can nest their own routes inside the same group.

**mod-core's `/v1` route group is the entry point for the outer route group that other modules nest inside.** When wiring the composition root, mod-core must be mounted before peer modules that share `/v1`.

## Manifest spec

The manifest specification — which defines the structure of `moduleforge.module.yaml` and the mfgen composition contract — lives at:

[`docs/mf-standards/manifest-spec.md`](./docs/mf-standards/manifest-spec.md)

This is the authoritative reference for `provides`, `requires`, `routes`, `observers`, and `migrations.range` fields.

## Conventions

- **Internal IDs are never exposed in HTTP responses** — always use the `uuid` field. The `Entity.EntityID()` value is for DB joins only.
- **Handlers are thin** — parse input, call one service method, shape response. No business logic in handlers.
- **Authorization is checked first** in every service method, before any data access. Where a service method addresses an entity by UUID, it uses `entity.Resolver.AuthorizeResolve` (a missing id is `ErrForbidden`, never `ErrNotFound`) rather than fetch-then-authorize.
- **Route order is 401, 400, 403, 404/409.** `authz.RequireAuth` is mounted at the router (group-scoped inside shared-router registrars), not checked inline in handlers; handlers do stateless decode (`apiresp.DecodeJSON`, `apiresp.ParseUUIDParam`) before any authorize or lookup. Any `Authorizer` reached through `AuthorizeResolve` must deny target 0 (the masked-miss call). See [docs/architecture/type-level-authorization.md](./docs/architecture/type-level-authorization.md#request-order-and-the-target-0-call).
- **Type-level authorization uses `authz.AuthorizeType`.** Type-level `create`/`list` checks call `authz.AuthorizeType(ctx, az, op, typeID)`, never `Authorize(ctx, op, &typeID)`. An `Authorize` target is always an `entities.id`; a `types.id` there is matched against an unrelated entity and bypasses authorization. See [docs/architecture/type-level-authorization.md](./docs/architecture/type-level-authorization.md).
- **A type entity is a target for operations on itself, never a stand-in for a type id.** Every `types` row has an entity (`types.entity_id`) of the sentinel type `type`; it is a valid `entities.id` target for entity-level operations on the type entity itself (for example `read` or `grant`). Never pass it, or a `types.id`, as the target of a type-level `create` or `list` check, and never rely on a type entity's id equalling its `types.id`. A grant on a type's entity also covers every instance of exactly that type; read the [warning](./docs/architecture/type-level-authorization.md#type-entities) before granting on one. See [docs/architecture/type-entities.md](./docs/architecture/type-entities.md).
- **Generated code (`model/db/`) is committed** and must not be edited by hand. Re-run `make gen` after any query change.
- **Migration numbers stay inside mod-core's 1-99 range and are unique across modules.** The baseline is `0001_baseline.sql`; post-release migrations append as `0002`...`0099`, strictly increasing, and an applied migration is never edited after release. Composing apps flatten every module's files into one directory, so a number outside the declared range can collide with another module's (see [Database migrations](#database-migrations) above).
- **Entity owners come from the owner domain.** `entities_owner_within_domain` (created in `0001_baseline.sql`) requires `owner_id` to be NULL or an entity whose type descends from `user` or `legal_entity`, and a `service_account` must have a non-NULL owner other than itself; violations raise SQLSTATE `MF003`, detected in Go with `types.IsOwnerDomainError`. `MF002` is retired and must never be reused. Authorize first with `authz.AuthorizeTypeIn` on the resolved owner, then create entities with `service.CreateEntity`, which stamps the creating profile and defaults the owner (the underlying `CreateEntity` query takes type id, owner id, creating profile id). `created_by_profile_id` is immutable and never an input to an authority decision. See [docs/architecture/entity-ownership.md](./docs/architecture/entity-ownership.md).
- **SQLSTATE allocation.** mod-core owns `MF001` to `MF005`; `MF002` is retired and never reused. Every other module mints codes only from its own migration-number range, and no module may raise a code in mod-core's `MF0xx` range. The codes allocated to the other modules (a module may not yet raise every code in its block):

  | Module | Codes |
  |---|---|
  | mod-users | `MF101` to `MF103` |
  | mod-audit | `MF401` |
  | mod-authz | `MF501` to `MF503` |
  | mod-tasks | `MF601` |
  | mod-billing | `MF901` |

  A module whose migration range overlaps mod-core's mints no `MF` code and uses standard codes: mod-repos raises `23514` (`check_violation`) for its container-owner triggers.
- **Observer policy**: pass `observer.NewObserverGroup()` (no-op) when you don't need observation. Use `MustObserve` when an observer failure should abort the operation; use `MayObserve` when best-effort is acceptable. App-owned observers join the generated group via `Add` in a startup hook, not by building a nesting group. Observers are fully trusted in-process code: they receive operation payloads and, for in-tx `Observe`, the live transaction, so register only code you control, and do it at startup rather than at runtime. See [docs/architecture/observer-registration.md](./docs/architecture/observer-registration.md).
- **Field-encryption keys rotate only through the admin HTTP routes** (`POST /v1/field-crypto-keys/rotations` and friends, see the `httpapi/` row above) — never by editing `CORE_FIELD_KEY_HEX`, which is a first-boot-only bootstrap seed that now **fails construction loudly** on a later mismatch rather than silently taking precedence. Rotation is **lazy**: a stored blob is only re-encrypted onto the active key when it is actually read, so a retired key cannot be assumed gone after any fixed interval — check `GET /v1/field-crypto-keys` for its lifecycle state instead. A rotation's 201 response is not the point at which the retired key stops being used fleet-wide: only the process that served the request reloads immediately (post-commit `Cipher.Reload`), and every other process keeps encrypting new plaintext under the just-retired key for up to the 60-second key-set TTL — for a `compromised: true` rotation, treat that window as still-live exposure, not a completed mitigation.
