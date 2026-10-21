# Guard Machine Personal Profile Deletion And Freeze Ended Profiles

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings `xgZR`, `QC3E`, and `8QwY`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. A transaction that leaves a service_account or system_actor principal without exactly one profile (its personal one) after deleting a profile fails at commit with MF004. Deleting the principal's entity, principal and profile together in one transaction still commits. Implement this as a deferred constraint trigger on profiles DELETE that re-applies invariant 7 to OLD.holder_id, or with an equivalent rule.
2. Once a profile's status is 'ended', ended_at and end_reason cannot change (MF004), so a repeat UpdateProfileStatus to 'ended' cannot overwrite them.
3. Follow the baseline rules: SECURITY DEFINER only where a commit-time check needs it, a pinned search_path, public.-qualified references, EXECUTE revoked from PUBLIC on trigger functions. List the new function in the search-path rule comment.
4. Update invariant 7 in plan/notes/mod-core-api-surface.md section 2.5, and the model/README.md baseline row if it lists profile invariants.

## Validation

1. New api/types integration tests (next to TestMachinePrincipalProfileDeferredCheck and TestProfileEndedAt) prove that deleting a service account's or system actor's sole profile fails at commit with MF004, and that a repeat 'ended' update is rejected with MF004 and leaves ended_at unchanged.
2. cd model && make lint and make verify pass; the full integration suite (cd api && go test -tags=integration -p 1 -count=1 ./...) passes.

## References

- Finding `xgZR` (type:security) in this plan's plan/findings.yaml.
- Finding `QC3E` (type:bug) in this plan's plan/findings.yaml.
- Finding `8QwY` (type:bug) in this plan's plan/findings.yaml.

## Status

- Outcome: succeeded (2026-10-20).
- Validation: new tests TestMachinePrincipalProfileDeletion and the ended-freeze subtest of TestProfileEndedAt pass; `cd model && make lint` and `make verify` pass; the full integration suite passes against an ephemeral Postgres (CORE_DEV_PG_HOST/PORT).
- Changed: `model/migrations/0001_baseline.sql` (ended_at/end_reason freeze in profiles_check_invariants; new deferred constraint trigger profiles_machine_holder_personal_profile with SECURITY DEFINER function profiles_check_machine_holder_on_delete; search-path rule comment and invariant comments updated), `api/types/profile_invariants_integration_test.go`, `plan/notes/mod-core-api-surface.md` section 2.5. `model/README.md` lists no per-invariant rows, so it is unchanged.
