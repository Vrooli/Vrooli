# Vrooli Mail setup — decision brief

**Decision owner:** operator. **Prepared by:** Content Desk outreach domain.
**Effect boundary:** this decision authorizes setup only; it never approves a message and never sends.

## What this is

The outreach control plane is fully prepared: 5 campaigns, 75 real public leads (60 qualified), 10 complete branching sequences, 17 exact first-touch packets, 21 proof assets and zero sends. Submission cannot start because `~/private/marketing/operator-setup.json` is still `template_incomplete` and Vrooli Mail has no bound agent-accessible account.

## Answer: `complete`

1. Operator connects the two Gmail mailboxes in Integration Hub and binds each to Vrooli Mail with context `mailbox`.
2. Operator runs the owner Mail grant in an independent owner terminal, then registers each bound connection; the account/binding IDs stay private.
3. Operator fills `mail_account_id` for each identity in `~/private/marketing/operator-setup.json`, records `operator_confirmed_at`, and sets `status` to `ready` (mode 0600).
4. Agent records the operator's confirmation in the outreach evidence and re-runs:
   ```bash
   python3 scenarios/content-desk/scripts/outreach.py setup status
   vrooli-mail accounts list
   ```
5. Only when setup is ready and an account is actually readable may an authorized caller submit one exact unsent draft for review. Nothing is sent. Any later delivery still requires exact-revision approval in Notification Hub and a separate send grant.

If the operator's answer includes changed identity/postal/footer values, stop and update the private setup only after their exact instruction.

## Answer: `hold`

Record the hold in `docs/marketing/evidence/outreach/2026-12-15-native-domain/` and keep every campaign at its current prepared/held status. Do not create drafts, submit reviews, change offers or contact anyone.

## Hard boundaries

- Agents never approve, never send, never hold a Mail credential.
- No message is submitted until operator setup is ready and Mail account access is independently authorized.
- SCRYR identities stay in `~/private/scryr/prospects/`; repo artifacts remain lead-ID-only.
- Unanswered decision changes nothing.

## Execution evidence

Record the ask ID, answer, timestamp and resulting setup status under the evidence folder. Do not paste private account IDs or email bodies into the repository.
