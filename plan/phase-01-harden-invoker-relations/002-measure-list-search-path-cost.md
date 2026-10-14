# Measure List Search Path Cost

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

The user asked for the hardening of the generated `accessible_<slug>_ids_for_actor` functions to be chosen by measurement: literal schema qualification versus a function-level `SET search_path`. This task measures both against today's unhardened body on the hot list path, then applies the decision rule below. It makes **no code or doc changes**. Its output is a `## Results` section appended to this task document, which task 004 and the doc-updates phase read.

Background is in [the design note](../notes/invoker-relations-design.md#constraint-2-function-level-set-defeats-inlining-of-the-list-functions). app-mfmanager has already recorded that a `SET` clause prevents inlining. This task reproduces and quantifies that in mod-core rather than relying on it.

No standard skill covers this work. Follow the procedure below.

## Requirements

1. **Database.** Use a uniquely named throwaway `postgres:16` container. Apply mod-core's `model/migrations/` with goose. Create the local mod-authz stand-in tables with the DDL in `setupLocalAuthzSchema` (`api/authz/setup/grant_table_integration_test.go:332-360`).
2. **Data.** Seed two sizes, about 10,000 and about 100,000 natural persons (each with its `entities`, `legal_entities` and `natural_persons` rows). Seed a few hundred corporations so the type predicate has rows to reject. Seed three actors:
   - (a) holds a wildcard grant (`target_id IS NULL`) for the operation;
   - (b) owns nothing and has a targeted grant on one target group of about 50 members;
   - (c) owns only itself and has no grants.

   Run `ANALYZE` after seeding.
3. **Variants of `accessible_natural_person_ids_for_actor`.** Install each one in turn with `CREATE OR REPLACE`:
   - **U (baseline):** today's body, the exact output of `setup.GenerateFuncs(setup.NewGrantTableGenerator(), []string{"natural_person"})`. Obtain it with a throwaway `go run`, or by copying from the unit-test output. Do not commit any helper.
   - **Q (qualified):** U with every bare `entities`, `types`, `grants`, `authz_actor_group_members`, `authz_target_group_members` and `type_is_or_descends_from` written as `public.<name>`. There is no `SET` clause.
   - **S (pinned):** U plus `SET search_path = public, pg_temp` on the function.
4. **Queries.** Use two list-shaped queries modelled on `mod-tags/model/queries/tags.sql:49`:
   - `SELECT np.* FROM natural_persons np JOIN accessible_natural_person_ids_for_actor($1, $2) acc ON acc.entity_id = np.entity_id ORDER BY np.id LIMIT 50`
   - the same join filtered to a single `np.entity_id = $3` (the point lookup a detail page issues).
5. **Measurements.** For each variant × size × actor × query:
   - record `EXPLAIN (ANALYZE, BUFFERS)` plan shape. In particular, note whether a `Function Scan on accessible_natural_person_ids_for_actor` node appears (not inlined) or whether the body's scans appear folded into the calling plan (inlined);
   - record the median and p95 execution time over at least 30 runs after 5 warm-up runs, using prepared statements so planning is comparable.

   Report the overhead of Q and S against U as percentages.
6. **Decision rule.** Record the verdict in Results:
   - **Choose Q (qualification)** unless S matches U's plan shape (inlined) in *every* scenario **and** S's median overhead is at most 5% in every scenario. In that case choose S.
   - If Q itself does not match U's plan shape, or its median overhead exceeds 5% in any scenario, **halt and report**. That would contradict the planning premise.
7. Remove only your own container.

## Validation

- `## Results` exists in this task document with a table covering every variant × size × actor × query, giving plan shape (inlined or `Function Scan`), median, p95 and overhead against U. It also states the PostgreSQL version and the verdict (Q or S, or halt) with the rule applied.
- `git diff --name-only` excluding `plan/` is empty.
- `docker ps -a` shows no container left behind by this task.

## Assumptions

- Expected verdict: Q. S should show `Function Scan` and a large regression for actor (a) and for the point lookup, consistent with app-mfmanager's recorded measurement.
- If Docker is unavailable, a throwaway database on local Postgres 14+ is acceptable. State the version, because inlining rules are stable across 14-16.
- Never run `make dev.start`, `dev.restart`, `dev.stop`, `clean.data`, or touch `users-module-postgres`.

## References

- `api/authz/setup/grant_table.go:28-123`, `api/authz/setup/setup.go:40-62`.
- `app-mfmanager/docs/architecture/managed-app-foundation-access.md`, section "The eight bodies are schema-qualified at generation time", paragraph "Rejected: `ALTER FUNCTION … SET search_path`".
- The type-scoped-grants measurement of `SET` on `type_is_or_descends_from` (about 4-5% per call) is summarized in `plan/plan-summary-type-scoped-grants.md`.
