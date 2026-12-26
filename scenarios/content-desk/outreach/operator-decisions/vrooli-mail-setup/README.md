# Operator decision pack — Vrooli Mail setup

This pack is the operator-facing setup decision for the approval gate. It grants no send authority by itself and records no approval of any message.

| File | Purpose |
|---|---|
| `decision.html` | Self-contained Notification Hub explainer page (tokens, light/dark safe, no network). Checked with `notification-hub pages check`. |
| `BRIEF.md` | Execution packet attached to the Notification Hub ask; says what executes on `complete` or `hold`. |
| `ask-result.json` | Dated record of the submitted ask ID/state (written after submission; no recipient identities). |

Submit with:

```bash
notification-hub conversations ask \
  --subject-key outreach-mail-setup \
  --decision-family outreach-mail-setup \
  --decision-cause "Outreach is fully prepared but cannot submit an unsent draft for review until the owner binds a Mail account and confirms the sender identity." \
  --decision-kind do \
  --question "Should I complete the Vrooli Mail setup steps so prepared outreach can move to exact-revision review?" \
  --option "complete=Complete Mail setup now" \
  --option "hold=Keep all outreach preparation-only" \
  --recommend complete \
  --recommend-reason "Setup unlocks review without approving or sending anything." \
  --explainer scenarios/content-desk/outreach/operator-decisions/vrooli-mail-setup/decision.html \
  --packet scenarios/content-desk/outreach/operator-decisions/vrooli-mail-setup/BRIEF.md \
  --urgency high
```

No campaign sends from this desk. Vrooli Mail / Notification Hub remain the only approval and delivery boundary; a send requires exact-revision approval plus a separate send grant.
