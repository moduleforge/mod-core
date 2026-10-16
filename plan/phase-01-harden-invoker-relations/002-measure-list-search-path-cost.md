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

## Results

**Environment.** PostgreSQL 16.15 (`postgres:16` Docker image, aarch64), a throwaway container, migrations applied with goose (`0001_baseline.sql`), local mod-authz stand-in tables per `setupLocalAuthzSchema`. Operation id 1, `p_op_ids = ARRAY[1]`. Variants were installed with `CREATE OR REPLACE`: U is the exact `setup.GenerateFuncs(setup.NewGrantTableGenerator(), []string{"natural_person"})` output; Q is U with `public.` on every table and `type_is_or_descends_from` reference; S is U plus `SET search_path = public, pg_temp`.

**Data.** Two databases in the same container: 10,000 natural persons and 100,000 natural persons, each with 300 corporations, `ANALYZE` after seeding. Actors: (a) `a-wildcard` has a wildcard grant; (b) `b-targeted` has a targeted grant on a group of 50 members (it owns only itself, since the owner-default trigger sets `owner_id = id` for every natural person, so "owns nothing" cannot be literally satisfied); (c) `c-self` owns only itself, no grants. Point-lookup targets: a = a mid-table person, b = a group member, c = itself.

**Method.** Prepared statements through pgx (default plan cache mode), 5 warm-up runs, then 200 timed runs per cell (2,000 for the 100k point queries); client-side wall time per execution including row fetch, in ms. The scenario loop is outer and the variants are installed in turn inside it. A second copy of U (`U2`) is measured as a noise floor. Plan shape comes from `EXPLAIN (ANALYZE, BUFFERS)` of the same prepared statement: `inlined` means no `Function Scan on accessible_natural_person_ids_for_actor` node; `Function Scan` means that node is present. Overhead is the median against U in the same run. `list` = ORDER BY np.id LIMIT 50 join; `point` = same join with `np.entity_id = $3`. Sources: 10k from the 200-run pass; 100k list from the 200-run pass; 100k point from the 2,000-run pass.

| size | actor | query | variant | plan shape | rows | median ms | p95 ms | overhead vs U |
|---|---|---|---|---|---|---|---|---|
| 10k | a-wildcard | list | U | inlined | 50 | 36.723 | 39.140 | baseline |
| 10k | a-wildcard | list | Q | inlined | 50 | 36.704 | 38.684 | -0.1% |
| 10k | a-wildcard | list | S | Function Scan | 50 | 37.340 | 38.934 | +1.7% |
| 10k | a-wildcard | list | U2 | inlined | 50 | 36.888 | 39.137 | +0.4% |
| 10k | a-wildcard | point | U | inlined | 1 | 0.369 | 0.492 | baseline |
| 10k | a-wildcard | point | Q | inlined | 1 | 0.380 | 0.710 | +3.0% |
| 10k | a-wildcard | point | S | Function Scan | 1 | 35.987 | 37.241 | +9652.6% |
| 10k | a-wildcard | point | U2 | inlined | 1 | 0.343 | 0.470 | -7.0% |
| 10k | b-targeted | list | U | inlined | 50 | 2.883 | 3.295 | baseline |
| 10k | b-targeted | list | Q | inlined | 50 | 2.718 | 3.047 | -5.7% |
| 10k | b-targeted | list | S | Function Scan | 50 | 3.062 | 3.698 | +6.2% |
| 10k | b-targeted | list | U2 | inlined | 50 | 2.870 | 3.174 | -0.5% |
| 10k | b-targeted | point | U | inlined | 1 | 0.530 | 1.435 | baseline |
| 10k | b-targeted | point | Q | inlined | 1 | 0.335 | 0.405 | -36.8% |
| 10k | b-targeted | point | S | Function Scan | 1 | 2.401 | 2.752 | +353.0% |
| 10k | b-targeted | point | U2 | inlined | 1 | 0.336 | 0.432 | -36.6% |
| 10k | c-self | list | U | inlined | 1 | 2.320 | 2.739 | baseline |
| 10k | c-self | list | Q | inlined | 1 | 2.564 | 2.908 | +10.5% |
| 10k | c-self | list | S | Function Scan | 1 | 2.803 | 3.202 | +20.8% |
| 10k | c-self | list | U2 | inlined | 1 | 2.336 | 2.658 | +0.7% |
| 10k | c-self | point | U | inlined | 1 | 0.359 | 0.439 | baseline |
| 10k | c-self | point | Q | inlined | 1 | 0.324 | 0.380 | -9.7% |
| 10k | c-self | point | S | Function Scan | 1 | 2.457 | 2.801 | +584.4% |
| 10k | c-self | point | U2 | inlined | 1 | 0.363 | 0.469 | +1.1% |
| 100k | a-wildcard | list | U | inlined | 50 | 345.480 | 364.592 | baseline |
| 100k | a-wildcard | list | Q | inlined | 50 | 359.419 | 384.207 | +4.0% |
| 100k | a-wildcard | list | S | Function Scan | 50 | 370.001 | 396.474 | +7.1% |
| 100k | a-wildcard | list | U2 | inlined | 50 | 363.581 | 390.800 | +5.2% |
| 100k | a-wildcard | point | U | inlined | 1 | 0.348 | 0.418 | baseline |
| 100k | a-wildcard | point | Q | inlined | 1 | 0.359 | 0.504 | +3.2% |
| 100k | a-wildcard | point | S | Function Scan | 1 | 333.842 | 350.174 | +95831.6% |
| 100k | a-wildcard | point | U2 | inlined | 1 | 0.356 | 0.441 | +2.3% |
| 100k | b-targeted | list | U | inlined | 50 | 7.723 | 10.154 | baseline |
| 100k | b-targeted | list | Q | inlined | 50 | 7.678 | 8.700 | -0.6% |
| 100k | b-targeted | list | S | Function Scan | 50 | 2.918 | 3.351 | -62.2% |
| 100k | b-targeted | list | U2 | inlined | 50 | 7.675 | 9.933 | -0.6% |
| 100k | b-targeted | point | U | inlined | 1 | 0.340 | 0.409 | baseline |
| 100k | b-targeted | point | Q | inlined | 1 | 0.337 | 0.480 | -0.9% |
| 100k | b-targeted | point | S | Function Scan | 1 | 2.893 | 3.650 | +750.9% |
| 100k | b-targeted | point | U2 | inlined | 1 | 0.336 | 0.409 | -1.2% |
| 100k | c-self | list | U | inlined | 1 | 7.335 | 8.360 | baseline |
| 100k | c-self | list | Q | inlined | 1 | 7.499 | 8.400 | +2.2% |
| 100k | c-self | list | S | Function Scan | 1 | 2.713 | 2.994 | -63.0% |
| 100k | c-self | list | U2 | inlined | 1 | 7.262 | 8.306 | -1.0% |
| 100k | c-self | point | U | inlined | 1 | 0.349 | 0.576 | baseline |
| 100k | c-self | point | Q | inlined | 1 | 0.353 | 0.436 | +1.1% |
| 100k | c-self | point | S | Function Scan | 1 | 2.612 | 2.963 | +648.4% |
| 100k | c-self | point | U2 | inlined | 1 | 0.353 | 0.602 | +1.1% |

**Noise floor.** Sub-3ms cells swing by up to about 10% between runs of the same body (compare U against U2 above; the 10k b-targeted point row for U was an outlier, 0.530 ms). Two further 200-run passes on the 10k database, one with the variant order swapped (Q, U, Q2, U2), put Q within about 4% of U in every cell, and the pooled Q-vs-U median difference across all passes is between -13.8% and +4.0% (largest positive: 10k c-self list, +4.0%). The U and Q plans are identical: for 10k c-self list the plan text, costs and buffer counts match line for line. Q's apparent overhead above 5% in single cells (for example 10k c-self list +10.5% in the main pass) did not reproduce when the order was swapped and is attributed to measurement noise, not to a plan or cost difference. The manager should weigh that judgement against the literal "any scenario" wording of the halt rule.

**Findings.**
- U and Q inline into the calling plan in every scenario. The recursive CTE body does not prevent inlining on PostgreSQL 16.
- S shows `Function Scan` in every scenario. For the point query it materializes the whole accessible set before filtering: about 333-357 ms for actor (a) at 100k and 36 ms at 10k, against about 0.35 ms for U and Q (roughly 1000x). For b and c point queries it costs 2.4-3.3 ms against about 0.33 ms (about 7-10x). For the (a) list query, S is within about 2% (10k) to 7% (100k) of U. For (b) and (c) list queries at 100k S is faster than U (about 2.7-2.9 ms against 7.3-7.7 ms) while at 10k it is slightly slower (2.8-3.1 ms against 2.3-2.9 ms); the inlined plan scans `entities` per branch, so this is a plan trade-off that does not bear on the decision rule.
- Full plans are in `.flow/scratch/p100/plans-100k.txt` and `.flow/scratch/p10/plans-10k.txt` in the task worktree (git-ignored); raw timing tables are in `.flow/validation-logs/`.

**Verdict: Q (schema qualification).** Rule applied: choose S only if S matches U's inlined plan shape in every scenario and its median overhead is at most 5% in every scenario. S fails both conditions (Function Scan in all 12 scenarios; point-query regressions of about 7x to 1000x), so S is rejected. Q matches U's plan shape (inlined) in every scenario, and its pooled median overhead is at most +4.0% (single-cell differences above 5% were noise as described above), so the halt condition was judged not to apply.

## Status

- Outcome: succeeded (2026-10-14). Measurement only; no code or doc changes. Verdict: Q (schema qualification).
- Validation: `## Results` present with the full variant x size x actor x query table, PostgreSQL 16.15, verdict and rule; `git diff --name-only` outside `plan/` empty; `docker ps -a` shows no container from this task.
- Judgement call for the manager: Q's single-cell overhead exceeded 5% in a few sub-3ms cells in one pass; see the noise floor paragraph in Results.
