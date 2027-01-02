# Brand Manager

Design a brand, see how it reads at icon size, and deliver an approved version to an app. Open **Library** to start. A brand can stand on its own or appear in several apps.

## What You Get

- Search the library by name, app or description. Switch between covers and status columns. An app can appear here before anyone creates a brand for it.
- Start with an idea, a file, a website or a discovered app. Compare logo rounds, separate a mark from its background, edit individual layers and check the result on a phone or browser tab.
- Open **Guide** to edit the words, colours and type that go with the mark. Use **Get files** to choose a recipient and inspect the contents before downloading.
- Approve a numbered version. **Use elsewhere** shows the intended app and files before changing them. Restoring an older version creates a draft.
- **Checks** examines what each app actually serves. It asks about the icon, name, browser tab, shared link and approved version. Choose distributed apps under **Settings → Apps** before relying on release checks.

From the repository root, run the following commands and open the UI address they report.

```sh
vrooli scenario start brand-manager
vrooli scenario wait brand-manager
```

## Documentation Map

| Task | Read |
|---|---|
| Start a design or check a name | [Library guide](docs/guides/library.md) |
| Work from a terminal | [CLI reference](docs/reference/cli-commands.md) |
| Understand approvals and application files | [Asset pipeline](docs/concepts/BRAND-ASSET-PIPELINE.md) |
| Back up or recover a library | [Runbook](docs/operations/RUNBOOK.md) |
| Change or test Brand Manager | [Developer entry point](docs/START-HERE.md) |
| Understand the visual system | [The Manual](DESIGN.md) |

## Customize Safely

Use a draft to experiment. A display finish changes the presentation. The flat mark remains the source for app files. A site or name search can send the requested address or name to an external service. Review the configured sources before checking confidential work.

Brand Manager owns drafts, candidates and approvals. Keep the whole managed data directory when moving an installation. An app carries the delivered artwork, its brand reference and a lock with file hashes. A manual edit to one of those files can be detected even while Brand Manager is offline.

- [Approvals, guides and alerts](docs/guides/approvals.md)

- [Drawing and editing a logo](docs/guides/logo-bench.md)

- [Refine a logo idea](docs/guides/refining-ideas.md)

- [The Manual navigation](docs/reference/component-library-gaps.md)
