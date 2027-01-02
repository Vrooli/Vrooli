# Advanced setup

Advanced setup is the optional catalog of tools, resources and safeguards for
one computer. It is reachable during setup from **Ways to run Vrooli > Open
Advanced setup**, and afterwards from **House rules > Advanced setup**. The
small default setup is never replaced or widened by opening it, and nothing is
installed, changed or removed until a person reviews it and confirms.

## What the screen shows

- The catalog comes from `HostService.ListHostCatalog` (see the host catalog
  wire contract). Each row is an embedded tool or safeguard, a catalog resource,
  or the optional portable video tools.
- Every row shows a customer-language status (`Ready`, `Not set up yet`, `Only
  when needed`, `Needs a look`, `Not available on this computer`, `Not checked
  yet`), why it is there, and what can actually be done with it. Rows without a
  supported owner operation say why and offer no button.
- Cost is shown only when the owner measured it. Otherwise the row says cost is
  not measured instead of showing a fake zero.
- Search matches names, descriptions, reasons, state and actionability.
  Type, status and sort controls narrow the same list. A count and an empty
  state stay visible for small and large catalogs.
- A partial read shows the catalog note; a failed read offers **Try again**
  instead of an invented list.
- On a look-only computer, review and configuration controls are disabled and
  the existing look-only message explains why.

## Safeguards

Safeguard rows with the `SAFEGUARD_CONFIG` operation reuse the existing
`GuardSettings` controls from **Changes to this computer** and the existing
`PatchHostSafeguardConfig` consumer. A big change still asks for its separate
yes there; Advanced setup does not add a second configuration path.

## Optional video tools (FFmpeg and FFprobe)

The `portable_ffmpeg` row is one optional tool for both programs, user-only,
with no system settings or PATH change:

1. Choose **Download** for the exact FFmpeg 9.1 Essentials build from Gyan, or
   **ZIP I have** for the exact matching ZIP already on this computer. **Review**
   calls `PlanPortableMedia`. This is a file identity check by fingerprint and
   size, not a signature check. A local path is private: it stays in the field
   and is never echoed in the plan, outcome, notices or errors.
2. The review replaces the catalog with a focused step: no card, source
   controls, search, filters or other tools remain on screen. It states one
   cost, one file identity explanation (unique code and size, not a signature
   check), the full wrapping install path, and one account/risk/safety line.
   Summary, files, license, review code and file check code stay in folded
   Review details. **Back** returns to the catalog with its search, type,
   source choice and local path preserved.
3. **Install video tools** stays disabled until the person ticks the explicit
   approval and the computer allows changes. Applying sends the exact reviewed
   `review_sha256` with `approve=true`.
4. A refused or changed apply installs nothing, drops the plan, explains the
   server's reason and offers **Review again**. A blocked plan offers no
   install. An already-ready pair keeps what is there.
5. **Check again** calls `RecheckPortableMedia` and shows the observed status
   without changing anything.

## Removing the optional video tools

When the portable pair is verified as ready, Advanced setup offers a separate
**Remove optional FFmpeg** review:

1. **Review** replaces the catalog with a focused removal step, calls
   `PlanPortableMedia` with `operation=REMOVE` and no source or archive path.
   The removal plan has its own `review_sha256`; an installation review never
   authorises removal.
2. The review names what is removed (only the verified `ffmpeg.exe` and
   `ffprobe.exe` files plus the Vrooli receipt), shows the wrapping folder path,
   and says everything else — apps, saved data, extra/changed files, PATH,
   settings and the operating system — stays.
3. Removal stays disabled until a separate consent checkbox is ticked, and
   **ApplyPortableMedia** sends `operation=REMOVE`, `approve=true` and that exact
   digest with no source or path.
4. **Keep video tools** cancels the review without applying anything. A stale
   or protected removal is refused by the server, shows the refusal, removes
   nothing, drops the plan and asks for a fresh review — never a silent retry.
   Success shows the tools as removed and no longer offers removal.
5. A drifted, unsupported, missing, not-applicable or unverified/system copy
   never offers removal. Diagnostics stay with the normal remediation and the
   removal digest only appears in the expandable Review details of an actual
   removal review.

## Source files

- `ui/src/components/rules/AdvancedSetup.tsx` — screen, filters, cards and the
  video tools review/confirm/recheck flow.
- `ui/src/api/hostCatalog.ts`, `ui/src/hooks/useHostCatalog.ts` — typed client
  (install or explicit removal operations) and query.
- `ui/src/components/rules/Guards.tsx` — exported `GuardSettings` shared with
  the safeguard card.
- `ui/src/lib/hostCatalog.ts` — customer language, search, filters and sorts.
- `ui/src/test-utils/fakeHostCatalog.ts`, `fakeRules.ts` — in-memory fixture
  used by UI tests and the fixture server, using FFmpeg 9.1 / Gyan facts.
