# Record ADR Resolved Decisions

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Rewrite the identity ADR, `docs/architecture/identity-model.md`, before any implementer in any of
the ten participating projects codes against it. Two changes are needed:

- Its four open "Points to settle at implementation" must read as resolved decisions.
- The sentences that the ten federated planning passes found to contradict their binding decisions
  must be aligned. Those decisions are recorded as D21 to D26 in
  [decisions and resolutions](../notes/decisions-and-resolutions.md).

This is a documentation-only task. No Go, SQL or GUI code changes. Suggested role: `tech-writer`
(with `architect-backend` for the authorization and session wording). No standard skill covers it.

It runs in parallel with tasks 002 and 003 of this phase; it shares no files with them.

## Requirements

1. **Rewrite "Points to settle at implementation"** as resolved decisions (a) to (d), using the
   resolutions and reasons in the table "Resolutions of the ADR's Points to settle at
   implementation" in [decisions and resolutions](../notes/decisions-and-resolutions.md):
   - (a) Outside-collaborator enforcement: the per-request `min_acr` check uses the party of the
     **acting** profile (the profile in the token); a recorded confirmation
     (`profile_policy_confirmations`) exempts the collaborator only from the inviting party's
     credential and provider rule, never from `min_acr`; group or grant membership never changes
     which party's policy applies.
   - (b) Personal team plans:
     - Creating a team plan from a personal profile idempotently creates the creator's
       `natural_person` party if none is linked, **owned by the user**, and links it
       (`users.person_id`).
     - It also creates an explicit owned-scope `manage` grant held by the creator's personal
       profile, with `target_id` = that party and `target_type_id` NULL. The grant covers everything
       the person party owns (billing account, team, team group, seat profiles, later content), but
       never the person record itself (decision D21).
     - Both run in a transaction that is **committed before the purchase is authorized**, because
       the `Authorizer` reads grants through its own connection and cannot see an uncommitted grant.
       The call is idempotent, so a failed purchase leaves only a person and a grant that the next
       attempt reuses (decision D22).
     - Seats are party profiles of that party. A guest must upgrade to a full user first.
     - Do not keep the earlier wording "owned by itself", "`manage` on that party's profiles" or "in
       the same transaction".
   - (c) Several sessions in one browser: no authentication cookie; access and any refresh tokens
     live in per-tab storage (`sessionStorage` or memory); the API accepts only
     `Authorization: Bearer`. Each tab holds its own refresh lineage, and a new tab forks one
     from a valid access token (mod-users U6).
   - (d) Party-level `invite_only`: dropped for v1; only `apps.invite_only` exists; a party
     restricts its members to specific apps through group grants of `login`.
   Rename the section heading to something that reflects resolved decisions (for example
   "Resolved implementation decisions") and update the table of contents entry and anchor to
   match. Keep the opening sentence's intent: these refine, not change, the decisions above.
2. **Remove party-level `invite_only`.** Delete `invite_only` from the `party_authn_policies` line
   of the data-model sketch, and rewrite the "Machine principals, system actors, guests and apps"
   bullet so only an app (`apps.invite_only`) can be invite-only, with the group-`login`-grant
   alternative for parties. Keep `apps + invite_only BOOL DEFAULT false`.
3. **Align "Sessions, tokens and the active profile" with resolution (c).** Rewrite every sentence
   that relies on an HttpOnly session cookie: today the carrier bullet says it is "renewed silently
   from the HttpOnly session cookie", and the per-tab bullet says "the shared session cookie carries
   only the session". After the rewrite, token state is per tab, renewal uses the tab's own refresh
   token, and the API accepts only bearer tokens. Search the rest of the ADR for any other cookie
   reference and align it too. The short-lived OIDC `oidc_state` CSRF cookie carries no
   authentication and may be mentioned as such.
4. **Align the cross-plan facts** (decisions D23 to D26; each is a binding decision of another
   participant's plan):
   - **Liveness location (D23).** "Sessions, tokens and the active profile" says liveness is
     validated "in the same database round trip as the authorization prelude". The Authorization
     engine "Prelude" bullet puts liveness and the party `min_acr` before the arms. The Assurance
     bullet says "Before any arm the engine requires `session.acr ≥ max(op.min_acr, party.min_acr)`".
     The Consequences bullet on per-request liveness cost says "authorization already round-trips".
     Rewrite all of these to say:
     - liveness and profile availability (confinement, party gate, party `min_acr`) are evaluated
       **once per request by the authentication middleware**, in one database round trip;
     - `Authorize` trusts the installed context and applies only the operation-level assurance gate
       (`op.min_acr`, `op.max_auth_age`), and only for contexts that carry a session or a
       credential;
     - trusted system-actor contexts and the anonymous context skip both checks.
     Revocation latency stays zero.
   - **Challenge kinds (D24).** Add `login_handoff` to the `auth_challenges.kind` list in the
     data-model sketch. Where the ADR describes the OIDC login return (if it does), state that the
     callback hands the tab a one-time code exchanged for its tokens, never a token in the redirect.
   - **Foreign-key count and re-keying (D25).** In "Migration and impact notes", replace "The 13
     mod-billing and mod-tokens foreign keys" with 14: mod-billing eight, mod-tokens six (`1103` to
     `1106`). State the re-keying by role:
     - the billing-account owner becomes `entities.owner_id`, and seats re-key to a profile
       (`holder_profile_id`);
     - other holder columns re-key to the principal: mod-tokens subjects and device credentials to
       the user principal, trial claims and abuse-review subjects to the principal;
     - actor columns (revoked, decided, excluded and lifted by; invited, opened and resolved by)
       re-key to the acting **profile**.
     Apply the same correction to the last bullet of the "Billing" section ("The remaining billing
     and mod-tokens foreign keys ... re-key to the principal"). In the same section, rewrite "A
     personal profile may create and own a team plan" so it says the plan is created from the
     personal profile and owned by the creator's `natural_person` party, per resolution (b).
   - **Relay subject (D26).** The "Offline verifiers" bullet says the mod-tokens relay and managed
     apps receive tokens "with `sub` = principal uuid". Rewrite it: managed apps as OIDC relying
     parties receive audience-bound tokens with `sub` = principal uuid; the mod-tokens relay keeps
     its own pseudonymous subject, keyed one-to-one to the user principal, and never carries the
     principal uuid. The app-mfmanager impact note ("`sub` = principal uuid") is about managed apps
     and stays.
5. **Keep the status line** "Design only; not yet implemented" unchanged; the final coordination
   phase changes it. Leave the "Related documents" entries alone (phase 5 owns them).
6. Do not change any other decision. If the rewrite exposes a contradiction elsewhere in the ADR,
   fix only wording that directly restates a point in requirements 1 to 4. Report anything else in
   the structured report rather than editing it. The own-subject wording of the Authorization engine
   section (decision D5) belongs to phase 4 task `001-update-architecture-docs`; do not change it
   here beyond the prelude sentence in requirement 4.
7. Follow the repository's Markdown conventions for this file (line wrapping and heading style as
   already used in the ADR). Do not edit `identity-model-er.mmd` or `.svg`; report any divergence
   instead.

## Validation

- `grep -n 'invite_only' docs/architecture/identity-model.md` shows only `apps.invite_only`
  occurrences (data-model sketch, decision text); no `party_authn_policies.invite_only`.
- `grep -n -i 'cookie' docs/architecture/identity-model.md` shows no sentence that describes a
  cookie as an authentication or session carrier (a sentence stating that no cookie is used, or
  naming the `oidc_state` CSRF cookie, is acceptable).
- The former "Points to settle" section states four decisions labelled (a) to (d), each matching
  the adopted resolution; no item is phrased as an open question.
  `grep -n -i 'owned by itself\|on that party.s profiles\|same transaction' docs/architecture/identity-model.md`
  shows no match in resolution (b).
- `grep -n -i 'same database round trip as the authorization\|authorization already round-trips' docs/architecture/identity-model.md`
  returns nothing, and the Prelude and Assurance bullets no longer place liveness or the party
  `min_acr` inside `Authorize`.
- `grep -n 'login_handoff' docs/architecture/identity-model.md` matches the `auth_challenges` line.
- `grep -n -E '\b13\b' docs/architecture/identity-model.md` shows no foreign-key count of 13, and
  the impact note names 14 with the holder and actor split.
- The "Offline verifiers" bullet no longer gives the mod-tokens relay `sub` = principal uuid.
- The table-of-contents link to the renamed section resolves (anchor matches the new heading).
- The status line is unchanged: `grep -n 'Design only; not yet implemented' docs/architecture/identity-model.md`
  still matches.
- `git diff --stat` touches only `docs/architecture/identity-model.md`.

## References

- [Phase summary](../phases/auth-context-and-authz-contract.md) — goals and outputs of this phase.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md) — the adopted resolutions (a)
  to (d), their reasons, and decisions D21 to D26 (adopted from mod-users U1, U2, U5, U7, U14,
  mod-billing B6 and B15, mod-tokens T1 and T9).
- [Execution order](../notes/execution-order.md), contradiction C8 — why these ADR sentences change
  now, before any participant codes against the ADR.
- [Work packages](../notes/work-packages.md) — package 1 of this phase.
- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 2.9, 7.2 and 7.8 —
  `profile_policy_confirmations`, the `Authorize` contract (liveness in the middleware) and the
  per-tab api-client contract that resolutions (a) and (c) rely on.
- `docs/architecture/identity-model.md` sections "Data model", "Sessions, tokens and the active
  profile", "Authorization engine", "Assurance", "Credentials", "Machine principals, system actors,
  guests and apps", "Outside collaborators", "Billing", "Consequences", "Migration and impact notes"
  and "Points to settle at implementation".
- Source decisions, read-only, in the sibling plan worktrees under
  `/Users/zane/playground/moduleforge/<project>/worktrees/plan/identity-model-impl/plan/notes/decisions-and-resolutions.md`:
  mod-users U1, U2, U5 to U7, U14, U28; mod-billing B6, B15; mod-tokens T1, T9.

## Checkpoint hints

- After the resolved-decisions section and the `invite_only` and cookie edits.
- After the cross-plan alignments in requirement 4.

## Status

- Outcome: succeeded (2026-10-20).
- Validation: all grep checks passed (no party-level `invite_only` in the data model, no cookie as an authentication carrier, no "owned by itself" or "same transaction" wording, no liveness-in-`Authorize` wording, `login_handoff` present, no count of 13, status line unchanged, renamed anchor resolves).
- Changed: `docs/architecture/identity-model.md` only (section renamed "Resolved implementation decisions").
- Not edited, for the manager: `identity-model-er.mmd` and `.svg` not inspected for divergence; ADR "Alternatives rejected" and "Consequences" still say "Frontend obligation: per-tab token storage" (consistent, left as is).
