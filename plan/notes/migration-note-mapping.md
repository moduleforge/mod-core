# Migration Note Mapping

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

The shared brief requires every item of the ADR's "Migration and impact notes" to map to a task.
This note maps each item to the project that owns it and, for mod-core's items, to the mod-core
phase that carries it. Other projects' planning passes own their rows; this table is the
cross-check the final coordination phase uses. Phase slugs refer to [the overview](../overview.md).

## Mapping

| ADR impact note | Owner(s) | mod-core phase |
|---|---|---|
| `user_accounts` superseded by `principal` with `user`, `service_account`, `system_actor` | mod-core (principal, service account, system actor, `user` type); mod-users (`users`, credentials folding) | `identity-schema-and-entity-services` |
| `app_service_identity` becomes the app-mfmanager subtype of `service_account` with client credentials (no `.invalid` email, no password) | app-mfmanager (subtype, token endpoint wiring); mod-users (client-credentials endpoint, API-key credential); mod-core provides the `service_account` parent and `CreateServiceAccountInTx` | `identity-schema-and-entity-services` |
| MF002 dropped with the natural-person self-default; generalized owner-domain trigger subsumes MF003 and `entities_no_system_actor_owner` | mod-core (trigger, SQLSTATE helpers, tests); mod-users (delete its guard) | `identity-schema-and-entity-services` |
| `corporation` becomes `organization` with `legal_form` CHECK; `ein` becomes encrypted `tax_id`; `corporations.legal_name_required` and `CorporationService` follow the rename | mod-core | `identity-schema-and-entity-services` |
| Nested-assume audit bug removed by impersonation sessions | mod-users (sessions, no-nesting trigger); mod-audit (columns); mod-core removes the sudo accessors | `auth-context-and-authz-contract` |
| First-user bootstrap race removed by setup-token bootstrap | mod-users (bootstrap); mod-core provides `core_claim_operator_party` | `identity-schema-and-entity-services` |
| The mod-billing and mod-tokens foreign keys to `user_accounts(id)` re-keyed (the ADR says 13; the owners counted 14: mod-billing 8, mod-tokens 6; holder columns re-key to the principal or user principal, actor columns to the acting profile, the billing owner to `entities.owner_id`, seats to `holder_profile_id`; decision D25) | mod-billing, mod-tokens; mod-core corrects the ADR text | `auth-context-and-authz-contract` (ADR text only) |
| mod-authz: `assume` to `impersonate`, `login` to apps, `credentials` op, grant `scope`/`target_type_id`/`include_subtypes`, triggers use `is_profile` | mod-authz; mod-core provides `is_profile`, `core_is_operator_profile` and the generator arms | `identity-schema-and-entity-services`, `access-function-generator` |
| mod-audit: actor is the profile; add principal, impersonator principal, session, credential; drop `sudo_actor_entity_id` | mod-audit; mod-core's `opctx.AuthContext` supplies the values | `auth-context-and-authz-contract` |
| mod-workflows replaces its actor check with `is_profile` | mod-workflows | none |
| mod-repos resolves an SSH key to its principal and derives the profile from the repository owner | mod-repos, mod-users | none |
| app-mfmanager: node and deployment owners in the owner domain; drop redundant `nodes.owner_id`; managed-app owner provisioning `sub` becomes the principal uuid | app-mfmanager | none |
| Superseded followups `ygkL` and `rHzV` | mod-core (closure); `rHzV`'s engine work spans mod-core (generator own arm), mod-authz (`ownership_confers`) and mod-users (single-row own arm) | `identity-final-coordination` |

Known downstream breakage from the earlier service-account investigation, owned by the named
projects: mod-tasks `seedActor`; mod-workflows `seed006Actor`, the 007 lifecycle test and
`cyclic-workflow.sql`; app-mfmanager `svcidentity_integration_test.go` (around line 465).
