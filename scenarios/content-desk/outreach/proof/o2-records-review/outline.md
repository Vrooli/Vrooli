# O2 medical-practice records review — one-page outline and synthetic example

**Status:** prepared proof asset · O2 line held · no software sale · no patient-data access · no send
**Campaign:** `o2-medical-records-review`
**Prepared:** 2026-12-15

> **Illustrative sample only.** "Synthetic Family Dental" is fictional. The workflow and re-entry points below are invented examples to show the review format. No real practice, patient, EHR record, chart or employee data is included. This is not clinical, billing, HIPAA or legal advice.

## The offer (bounded, written)

A short fixed-fee review of **one office workflow** — intake, scheduling, notes or billing — that identifies where information is re-typed, lost or checked twice across systems, and gives one bounded recommendation.

- **No software license** is being sold.
- **No patient data access** is required for the first conversation or the written review.
- **Price and scope** must be approved by the operator and the practice before any work starts; O2 is held and requires explicit reactivation.
- **No outcome claim** is made (no "saves X hours", no "reduces denials by Y%").

## What the practice receives

1. A one-page workflow map showing the steps and systems from first contact to payment.
2. The top three re-entry or lookout points, each tied to a specific step.
3. One bounded recommendation (fix, simplify or leave alone), with what is explicitly out of scope.
4. A short list of what we would need to look at for a deeper review — without patient records.

## What we need for a first conversation (15 minutes)

- Which workflow feels most annoying today (intake, scheduling, chart notes, billing).
- Which systems are involved by name (front-desk calendar, practice-management/EHR, billing, clearinghouse, fax/portal, spreadsheet).
- Where a person copies information from one system to another.
- Who owns each handoff.
- No patient data, no screenshots containing patient data, no logins.

## Synthetic worked example (fictional)

**Practice:** Synthetic Family Dental (fictional), 2 dentists, 4 front-desk/hygiene staff.
**Workflow reviewed:** new-patient intake → scheduling → chart note → insurance/billing handoff.

| Step | Systems named in this example | Possible re-entry point | Why it matters |
|---|---|---|---|
| New-patient inquiry | Phone or website form → paper/text note → front-desk calendar | Staff retype name, phone and reason for visit into the calendar and again into the intake form | Duplicate entry and missed callback risk |
| Appointment prep | Calendar → packet printed/emailed | Insurance details may be collected twice (form + front desk check) | Patient repeats info; staff checks same field twice |
| Chairside note | Practice-management/EHR note | Billing codes or procedure notes copied into a separate billing step | Rework if the note misses a billing detail |
| Claim/billing handoff | Billing system/clearinghouse | Staff reconcile rejections by reading the chart note again | Re-entry and lookup time |

**Illustrative bounded recommendation:** choose **one** handoff — e.g., new-patient inquiry into scheduling — and write down the single source of truth and who owns the callback. Do not replace the EHR, do not add AI scribing, and do not start with billing. Measure whether the same field is typed more than once next week.

## Explicit exclusions

- No patient records, PHI, credentials or live systems access in the first review.
- No vendor selection, implementation, clinical advice, coding/billing advice, HIPAA counsel or legal review.
- No guarantee of time savings, claim acceptance or revenue.
- The practice's name, staff details and any real workflow evidence stay private; this public proof asset uses only a fictional example.

## Next step

The prepared first message asks one workflow question. The `price`, `curious`, `send_info` and `no_mail` branches in `scenarios/content-desk/outreach/sequences/o2-medical-records-review.json` explain the bounded written format without selling software or requesting patient data. O2 remains held until the operator reactivates the line and approves the exact message, scope and terms.
