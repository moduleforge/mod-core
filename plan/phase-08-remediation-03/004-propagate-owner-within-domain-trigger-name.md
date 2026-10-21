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
