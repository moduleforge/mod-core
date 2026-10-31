# Propagate Entities Owner Within Domain Trigger Name

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings `kmsX` and `j6Jn`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. Every reference to the owner-domain trigger uses entities_owner_within_domain: api/types/owner.go (OwnerDomainSQLState doc comment), AGENTS.md (the model/migrations row and the 'Entity owners come from the owner domain' bullet), and the section 3 trigger table in plan/notes/mod-core-api-surface.md. The API surface entry also notes the reason (name-ordered firing after entities_owner_self_default).

## Validation

1. grep -rn 'entities_owner_domain\b' (excluding plan/findings.yaml and task status history) returns nothing; cd api && make lint passes.

## References

- Finding `kmsX` (type:documentation) in this plan's plan/findings.yaml.
- Finding `j6Jn` (type:documentation) in this plan's plan/findings.yaml.

## Status

- Outcome: succeeded
- Date: 2026-10-21
- Validation: stale-name grep for `entities_owner_domain` run with `plan/findings.yaml` excluded; remaining hits are this task document's own validation text and the historical rationale in `plan/phase-02-identity-schema-and-entity-services/001-rewrite-baseline-schema.md` (line 152), which is task history and was left untouched. `cd api && make lint` passed (`go vet ./...`, exit 0).
- Affected source files:
  - `api/types/owner.go` (OwnerDomainSQLState doc comment)
  - `AGENTS.md` (model/migrations row and the 'Entity owners come from the owner domain' bullet)
  - `plan/notes/mod-core-api-surface.md` (section 3 trigger table row, plus a sentence stating the firing-order reason for the name)
- Decisions: the API surface reason sentence describes the name-ordering rule without repeating the retired name, so the stale-name grep stays clean outside history.
- Assumptions applied: none.
