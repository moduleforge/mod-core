# Manifest and GUI

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Bring the module manifest and the `@moduleforge/core-gui` package in line with the identity model:
`CorporationForm` becomes `OrganizationForm`, `ProfileEditor` becomes `AccountEditor` (freeing
"profile" for the authority subject), and the api-client switches to per-tab token storage with
`credentials: 'omit'` (resolution (c)).

Suggested role: `developer-react` (with `developer-node` for the api-client).

Dependencies: none inside the phase beyond the field names fixed in
[the API surface note](../notes/mod-core-api-surface.md) section 7.7 and 7.8; it does not need any
Go or SQL task to have landed. Parallel-eligible with every other task in the phase.

## Requirements

1. **Manifest** (`moduleforge.module.yaml`): update service names and comments that name
   `corporation` or the old service set (for example the comment near line 80 listing
   `corporation, service_account`) to the organization and principal model. Do not change
   `migrations.range` or other structural keys.
2. **`OrganizationForm`**: rename `gui/src/CorporationForm.tsx` and `.stories.tsx` to
   `OrganizationForm*`; fields `legal_name`, `legal_form` (select over `corporation`, `llc`,
   `partnership`, `nonprofit`, `public_body`, `trust`; required), `jurisdiction`,
   `registration_number`, `tax_id`; submits to `/v1/entities/organizations`; field-error codes
   `organizations.legal_name_required` and `organizations.legal_form_invalid`.
3. **`AccountEditor`**: rename `gui/src/ProfileEditor.tsx` and `.stories.tsx` to `AccountEditor*`,
   `ProfileData` to `AccountData`, and drop `is_admin` and the UI it drives. Update the incidental
   references in `gui/tokens/CONTRACT.md`, `gui/tokens/semantic/layout.json` (description text)
   and `gui/style-dictionary/build-tokens.mjs` (comment), then rebuild tokens if the description
   text feeds generated output.
4. **`ServiceAccountForm`**: unchanged in shape; confirm it still matches the create request
   (optional `app_uuid`/`owner_uuid` need not be exposed in the form in v1).
5. **`gui/src/index.ts`**: export the renamed components; no re-export of the old names.
6. **api-client** (`gui/src/lib/api-client.ts`, `api-client.test.ts`): the default token storage
   becomes per-tab (`sessionStorage`, still SSR-safe as today's `localStorage` access is), every
   request sends `credentials: 'omit'`, and the token travels only as `Authorization: Bearer`.
   Tests cover the storage default, `credentials: 'omit'`, and the bearer header. Update the
   comments that describe `localStorage`.
7. **Docs**: `gui/README.md` (component names, token-storage contract); `AGENTS.md` gui rows if they
   name the renamed components (decision D16).

## Validation

- `make test` passes for the gui part (gui tests and typecheck); `cd gui && bun run build` (or the
  gui's build target used by `make build`) passes.
- `grep -rn "CorporationForm\|ProfileEditor\|ProfileData\|is_admin" gui --include=*.ts --include=*.tsx --include=*.md --include=*.json --include=*.mjs`
  returns nothing outside generated or `node_modules` output.
- `grep -n "localStorage" gui/src/lib/api-client.ts` returns nothing, and
  `grep -n "credentials: 'omit'" gui/src/lib/api-client.ts` matches.
- `grep -ni "corporation" moduleforge.module.yaml` returns nothing.
- The renamed stories render in Storybook if the project's story check runs in `make test`.

## Assumptions

- The organization HTTP routes land in `organization-service-and-http`; the GUI only depends on the
  wire contract, so this task can finish first.
- Consumers pick up the renamed exports in their own phases; there is no compatibility alias
  (decision D8's no-shim rule applies equally here).

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 7.7 and 7.8.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), resolution (c), D10, D17.
- [Work packages](../notes/work-packages.md), package 6.
- `gui/README.md` and `AGENTS.md` "gui/ design tokens".

## Checkpoint hints

- After the manifest edit.
- After `OrganizationForm` and `AccountEditor` renames with `index.ts`.
- After the api-client change and its tests.

## Status

Outcome: succeeded (2026-10-20). Validation: gui tests (132 pass), typecheck and build pass; the
rename, `localStorage`, `credentials: 'omit'` and manifest `corporation` greps give the expected
results. Changed: `moduleforge.module.yaml` (comment), `gui/src/OrganizationForm*.tsx`,
`gui/src/AccountEditor*.tsx`, `gui/src/index.ts`, `gui/src/lib/api-client.ts` and its test,
`gui/README.md`, `gui/tokens/CONTRACT.md`, `gui/tokens/semantic/layout.json`,
`gui/style-dictionary/build-tokens.mjs`. `AGENTS.md` needed no change (no gui row names the renamed
components). `ServiceAccountForm` left unchanged. Token rebuild produced no tracked output change.
