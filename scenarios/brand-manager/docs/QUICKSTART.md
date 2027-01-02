# Brand Manager quickstart

## Prerequisites

Use a Vrooli checkout with its CLI, Go, Node and pnpm toolchains installed. Image Tools supplies generation. Existing artwork, house marks and catalog checks can be used without a generation model.

## 1 — Setup

From `scenarios/brand-manager`, run `make setup` for a fresh checkout. Existing installations keep their data across starts. See the [runbook](operations/RUNBOOK.md) before moving a library.

## 2 — Start

Run `vrooli scenario start brand-manager` followed by `vrooli scenario wait brand-manager`. The lifecycle assigns the ports. Check `vrooli scenario logs brand-manager --runtime` if startup fails.

## 3 — Open

Open the reported UI URL. Search by app name in **Library**. Try **On display**, **Phone** and **Browser** on a brand that has an icon. Switch the phone or browser between light and dark backgrounds.

## 4 — Try a draft

Choose **New brand**, start from an idea, enter a name and choose a house mark. Reload the page after saving. Look in **Get files** for the guide and exports. For a first trial you can leave the brand unlinked.

## 5 — Run the tests

Run `make test` for the scenario suite. To exercise delivery independently, build with `pnpm --dir ui build`, then run the following from `api` with Python Playwright and Chromium installed. Set `CHROMIUM_PATH` to use an existing compatible binary.

```sh
go test -tags=e2e -run 'TestManualBrowser|TestLibraryBrowser|TestEditorRecoveryBrowser|TestChecksBrowser|TestWorkspaceRecoveryBrowser|TestReleaseRecoveryBrowser|TestWorkspaceCLI' -count=1 .
```

These tests create temporary scenario trees. Set `BRAND_VIDEO_DIR` to an absolute output directory to record the browser workflow.
