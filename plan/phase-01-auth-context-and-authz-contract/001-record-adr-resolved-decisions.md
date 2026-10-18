# Record ADR Resolved Decisions

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Rewrite the identity ADR, `docs/architecture/identity-model.md`, so that its four open "Points to
settle at implementation" read as resolved decisions, before any implementer in any of the ten
participating projects codes against them. This is a documentation-only task. No Go, SQL or GUI
code changes. Suggested role: `tech-writer` (with `architect-backend` for the authorization and
session wording). No standard skill covers it.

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
   - (b) Personal team plans: creating a team plan from a personal profile idempotently creates and
     links (`users.person_id`) the creator's `natural_person` party if none is linked, and in the
     same transaction creates an explicit owned-scope grant giving the creator's personal profile
     `manage` on that party's profiles; seats are party profiles of that party; a guest must
     upgrade to a full user first. State that the owner domain admits the person party either
     self-owned or owned by the user, and that the creating service picks one.
   - (c) Several sessions in one browser: no authentication cookie; access and any refresh tokens
     live in per-tab storage (`sessionStorage` or memory); the API accepts only
     `Authorization: Bearer`.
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
   that relies on an HttpOnly session cookie (renewal, the shared session cookie across tabs) so
   that token state is per tab and the API accepts only bearer tokens. Search the rest of the ADR
   for any other cookie reference and align it too.
4. **Keep the status line** "Design only; not yet implemented" unchanged; the final coordination
   phase changes it.
5. Do not change any other decision. If the rewrite exposes a contradiction elsewhere in the ADR,
   fix only wording that directly restates a resolved point; report anything else in the
   structured report rather than editing it.
6. Follow the repository's Markdown conventions for this file (line wrapping and heading style as
   already used in the ADR).

## Validation

- `grep -n 'invite_only' docs/architecture/identity-model.md` shows only `apps.invite_only`
  occurrences (data-model sketch, decision text); no `party_authn_policies.invite_only`.
- `grep -n -i 'cookie' docs/architecture/identity-model.md` shows no sentence that describes a
  cookie as an authentication or session carrier (a sentence stating that no cookie is used is
  acceptable).
- The former "Points to settle" section states four decisions labelled (a) to (d), each matching
  the adopted resolution; no item is phrased as an open question.
- The table-of-contents link to the renamed section resolves (anchor matches the new heading).
- The status line is unchanged: `grep -n 'Design only; not yet implemented' docs/architecture/identity-model.md`
  still matches.
- `git diff --stat` touches only `docs/architecture/identity-model.md`.

## References

- [Phase summary](../phases/auth-context-and-authz-contract.md) — goals and outputs of this phase.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md) — the adopted resolutions (a)
  to (d), their reasons, and the flag on person-party ownership for resolution (b).
- [Work packages](../notes/work-packages.md) — package 1 of this phase.
- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 2.9 and 7.8 —
  `profile_policy_confirmations` and the per-tab api-client contract that resolutions (a) and (c)
  rely on.
- `docs/architecture/identity-model.md` sections "Data model", "Sessions, tokens and the active
  profile", "Machine principals, system actors, guests and apps", "Outside collaborators", and
  "Points to settle at implementation".
