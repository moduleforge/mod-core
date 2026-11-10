# Qualify the ADR's Operator-Actor List for Wildcard and Type-Entity Grants

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task addresses finding gQeA in this plan's `plan/findings.yaml`. The ADR's operator-actor list for wildcard and type-entity grants names "system actors' profiles" without qualification. That overstates the set: `core_is_operator_profile` is false for the anonymous system actor's profile, and it is also false for any profile whose `status` is `ended` or `suspended`, or whose holder has `principals.disabled_at` set. The ADR does not record these exclusions.

The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

Target file: `docs/architecture/identity-model.md` only.

## Requirements

1. In `docs/architecture/identity-model.md`, the "Wildcard and type-entity grants" bullet (about lines 478-480) no longer lists system actors' profiles without qualification. It excludes the anonymous system actor's profile.
2. The bullet states, or links to `type-entities.md` for, the full operator-profile rule: only invited or active profiles qualify (not ended or suspended), and never a profile whose holder has `principals.disabled_at` set. The wording matches `docs/architecture/type-entities.md:141` exactly, which reads: "Never true for a profile whose `status` is `ended` or `suspended` (`invited` and `active` qualify), for a profile whose holder has `principals.disabled_at` set, or for the anonymous system actor's profile."
3. No other ADR text changes, except the parallel sentence near line 648 ("Wildcard and type-entity grants name only operator actors") if it also needs the qualification to stay consistent.

## Validation

1. Read `docs/architecture/identity-model.md:478-482` and confirm that the anonymous-actor exclusion and the status and disabled-holder exclusions are stated or linked. Each matches `docs/architecture/type-entities.md:141`.
2. Any added relative link (for example `type-entities.md#the-identity-functions`) resolves to an existing file and heading. The link does not point into `plan/`.
3. `git diff --stat` touches only `docs/architecture/identity-model.md`.

## References

- Finding gQeA in this plan's `plan/findings.yaml`.

## Status

succeeded 2026-11-09. Qualified the operator-actor bullet in docs/architecture/identity-model.md; verified against core_is_operator_profile in model/migrations/0001_baseline.sql. Validation passed.
