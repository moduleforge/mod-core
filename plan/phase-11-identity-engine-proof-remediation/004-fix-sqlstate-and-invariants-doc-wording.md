# Fix SQLSTATE Allocation And Invariants Table Wording

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task resolves mod-core project followups `9A80` and `wL0j` (in mod-core's
`plan/followups.yaml`). The user's instruction: just fix them, and close them. Documentation only.

- `9A80`: `AGENTS.md`'s SQLSTATE allocation bullet read as if the listed sibling codes
  (mod-users `MF101` to `MF103`, mod-audit `MF401`, mod-authz `MF501` to `MF503`, mod-tasks `MF601`,
  mod-billing `MF901`) were codes currently raised, while they are the planned allocation.
  The drift-scan commit `abd1e37` appears to have reworded the bullet already ("The codes allocated
  to the other modules (a module may not yet raise every code in its block)"). Verify it.
- `wL0j`: `docs/architecture/entity-ownership.md`'s invariants table says the profile-owner rule is
  enforced by the `BEFORE INSERT OR UPDATE` trigger `profiles_validate_invariants`, but the
  owner check inside that trigger's function runs only on INSERT. The row should say so.

Suggested role: tech-writer. Runs after task 003.

## Requirements

1. **`9A80`.** Read the SQLSTATE allocation bullet and table in `AGENTS.md` (the "SQLSTATE
   allocation" bullet). If it already presents the sibling codes as an allocation that a module may
   not yet raise, make no edit and cite the line and commit `abd1e37` in the report. Otherwise
   reword it to "allocated" (the codes reserved for each module as its migrations adopt the range),
   not "in use". Do not change the code ranges themselves.
2. **`wL0j`.** Read `profiles_validate_invariants` in `model/migrations/0001_baseline.sql` to
   confirm which branch performs the owner check. Then change the mechanism cell of the
   profile-owner row in `docs/architecture/entity-ownership.md`'s invariants table to say that the
   check runs in the INSERT branch of the `BEFORE INSERT OR UPDATE` trigger
   `profiles_validate_invariants` (`MF003`), and that the owner is immutable afterwards through
   `entities_owner_immutable`, if that is what the code shows. Match the code exactly; if it differs
   from the finding, describe the code and report the difference.
3. Grep the rest of `docs/`, `AGENTS.md` and `model/README.md` for other statements about
   `profiles_validate_invariants` and the SQLSTATE allocation, and make them consistent with the
   two fixes.
4. Write current behaviour only: no plan, phase, task or finding names in project docs.
5. **Downstream.** Documentation only; no build of mod-core or of any downstream module (mod-users,
   mod-authz, mod-audit, mod-billing, mod-tokens, mod-workflows, mod-tasks, mod-repos,
   app-mfmanager) can be affected.
6. **Working rules.** Work only in your task worktree. Never run `scripts/link-siblings.sh` and
   never run a bare `make preflight` at a repository root in a plan or task worktree. No database
   is needed for this task.
7. **Findings.** File any out-of-scope issue with `followups_add`, `plan_slug: identity-model-impl`,
   `phase_slug: identity-engine-proof-remediation`, and a `type:` tag. Never edit any
   `followups.yaml` and never remove a followup. In the report, list `9A80` and `wL0j` as resolved
   (naming the commit or line that resolves each) so the manager can close them.

## Validation

1. `git diff --stat` (excluding `plan/`) touches at most `AGENTS.md`, `docs/architecture/entity-ownership.md`,
   `model/README.md` and other files under `docs/`. No code file changes.
2. `rg -n "codes in use" AGENTS.md` returns no match.
3. The profile-owner row of the invariants table names the INSERT branch, and the report cites the
   `0001_baseline.sql` lines it was checked against.
4. Links in the edited docs still resolve (check every relative link and anchor in the changed
   lines).
5. Markdown style matches the surrounding text (table cells on one line, no trailing spaces).

## References

- `9A80`, `wL0j`: mod-core project followups (finding text).
- `AGENTS.md`: "SQLSTATE allocation" bullet.
- `docs/architecture/entity-ownership.md`: the owner-domain invariants table.
- `model/migrations/0001_baseline.sql`: `profiles_validate_invariants`.

## Status

- **Outcome:** succeeded. Date: 2026-10-30.
- **9A80 (resolved, no edit):** `AGENTS.md` line 245 already presents the sibling codes as allocated ("The codes allocated to the other modules (a module may not yet raise every code in its block)"). This rewording was made by commit `abd1e37`. `rg -n "codes in use" AGENTS.md` returns no match. No other `AGENTS.md` or `docs/` statement about the SQLSTATE allocation needed changing.
- **wL0j (resolved):** `docs/architecture/entity-ownership.md` line 27, the profile-owner row, now says the owner check is in the INSERT branch only of the `BEFORE INSERT OR UPDATE` trigger `profiles_validate_invariants` (`MF003`), and that the owner is immutable afterwards through `entities_owner_immutable`. Checked against `model/migrations/0001_baseline.sql`: the `profiles_check_invariants` function is at lines 1272-1358 (the trigger definition at 1356-1358). The owner check sits in the `IF TG_OP = 'INSERT'` branch (line 1326 onward; the subject comparison and `MF003` raise at lines 1344-1348). `entities_owner_immutable` is at lines 914-916. The code matches the finding; no difference.
- **Other statements:** grep of `docs/`, `AGENTS.md` and `model/README.md` for `profiles_validate_invariants`, `profiles_check_invariants` and the allocation found no other statement needing change (`docs/architecture/type-entities.md` names only the function, in the search-path list).
- **Validation:** check 1 (diff touches only `docs/architecture/entity-ownership.md`) passed. Check 2 (`codes in use` absent) passed. Check 3 (INSERT-branch wording and line citations) passed. Check 4 (no new links; `#the-ownership-subject` anchor exists) passed. Check 5 (no trailing spaces, one-line table cell) passed.
