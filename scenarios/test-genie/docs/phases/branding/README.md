# Branding phase

Test Genie calls Brand Manager through `ScenarioValidationService`. The catalog and the provider read the same deployed files. Drafts and display finishes have no effect on validation.

## North Star

Someone can recognise the app by its icon and name, find its tab, share a link with a useful preview, and verify that the files match the approved version.

## The rungs and their gates

The [phase descriptor](../../../../brand-manager/.vrooli/test-genie.json) maps each of the five questions to a capability. L0 shows a skipped question and its reason. L1 means an inspected question needs attention. L2 means the check ran and cleared. For example, an app without an approved brand link skips the version question even when all four web checks clear.

When all five questions are skipped, both the shared status and native scan say skipped. A passing phase can still include warnings. The native scan says `issues_found` for warnings and errors alike. With no findings, a mix of checked and skipped questions yields `partial`. The native summary counts `checked` and `skipped` separately. Only a fully checked, clear scan reports native `passed`. Check the individual answers before treating a pass as release evidence.

## What each finding means

| Code | Question | What to inspect |
|---|---|---|
| `icon` | Does it have its own icon? | All linked browser, mask and phone icons. Empty links, starter bytes and invalid or unsafe images are problems. The scanner decodes embedded PNGs in ICO and ICNS files and checks common 32-bit Windows bitmaps. Other encodings require visual review. |
| `tab` | Can you find it in a browser tab? | Raster contrast on light and dark surfaces or low-contrast SVG paints. A low-contrast candidate still matters when another format looks good. Review dynamic styles and complex SVG effects visually. ICO contrast needs visual review because browsers choose among frames. When contrast cannot be determined, the tab question asks for visual review. |
| `name` | Does it show its real name? | Compare the service display name with the document title, phone metadata and linked manifest. |
| `link` | Does a shared link look right? | Check Open Graph title, description and a usable local preview image. Remote images cannot be verified by this source scan. |
| `ver` | Is it the approved version? | Compare the version in service.json, the delivered file hashes in .vrooli/brand.lock.json and the latest approved version. |

## The canonical fix

Start in Brand Manager’s **Checks** view. Preview metadata changes before applying them. For missing or unsuitable artwork, approve the design and deliver it to the app. If the lock differs, investigate the changed file, then reapply the approved version or approve the intended change. Never edit the receipt to silence drift.

## How to verify

```bash
brand-manager provider validate <scenario>
test-genie execute <scenario> --phases branding
```

Use the run’s reported wait command. Verify the five answers in the catalog as well as the Test Genie result. For installation, layout, contrast and theme issues see [Experience](../experience/README.md).

## What it runs

`ValidateScenario` returns the shared assessment and a native branding detail. `PreviewFix` and `ApplyFix` use the same metadata planner. Web questions skip a scenario without a web entry page.

## Severity contract

Only apps explicitly listed under **Other people use these** can fail over branding. The release stop switch must be on and the question enabled. Other issues are warnings. A question set aside with a reason is skipped. An empty release list makes the checks advisory.

## Auto-fix

For unpinned pages, `name` can align phone and browser labels with a declared display name. `link` can complete Open Graph and Twitter metadata when the app has a description and usable image. A requested change with no safe candidate returns a message and leaves `applied` false. Deliver approved artwork through Brand Manager to change locked files.

Review the changes from `brand-manager provider fix <scenario> --rule name`. Its suggested apply command preserves any explicit path and rule filters and includes `--revision`. If the proposed edits change, the provider aborts the write. Preview again to review the new edits. Connect clients can pass the preview response header `X-Brand-Preview-Revision` back on the apply request. Without that header, direct apply uses the current files.

## Offline verification

A rejected scan reports a configuration, permissions or provider error. A timeout reports a timeout. Correct the reported problem and rerun the phase.

When Brand Manager is unreachable, Test Genie can verify the delivered file hashes in `.vrooli/brand.lock.json`. The lock captures the version question’s blocking policy at delivery time. Re-deliver to refresh that snapshot. The phase stays skipped unless a blocking receipt fails verification. Advisory drift still counts as a warning. The offline check makes no maturity assessment and cannot compare against a newer approval in the managed store.

## Automatic checks

In Brand Manager, open **Settings → Checks → When to ask**. Three independent switches are on by default. While the API runs, it watches app branding inputs and new approved version folders once a minute. A draft edit alone does not trigger approval checks. The daily run starts at 3 am server time or on the first active check later that day. The last completed nightly date survives a restart.

The monitor reads the service declaration, web entry page, linked icons, manifest, shared image references and delivered files. It uses modification times for change detection. A new file at a previously broken link counts as a change. The monitor starts with a fresh baseline on startup or when a switch is re-enabled. Use **Ask again** to check immediately after offline edits.

Each trigger runs the catalog checks without applying fixes or changing the apps. The latest automatic report replaces `last-check.json` in managed storage. Read it through `GET /api/v1/checks/latest`. Before the first run the response is an empty object. The completed report includes its time, triggering events, per-app answers and the number of apps with blocking issues. The library and Test Genie always request fresh results.
