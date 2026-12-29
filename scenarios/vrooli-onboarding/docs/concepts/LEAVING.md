# Leaving: supported removal paths and constraints

Cepheus separates three things that can look alike:

1. **The Vrooli desktop app itself** is protected. Remove that app with the computer's own settings; Cepheus never deletes the running shell or app bundle.
2. **A verified separately owned managed runtime** installed by `/rules/platform` is removable through the releaseinstall owner. Review verifies the exact current-account receipt, the signed active release, its retained predecessor and that no recorded service, Bridge task or running program still uses it. App data outside the managed generation directories and receipt stays by default.
3. **Unrelated, external, legacy or foreign installations** are protected and refused. The managed path never deletes an unknown directory, source checkout pointer, non-runtime release receipt or pre-existing host installation.

## Supported flows

- **Full installation:** `/rules/leaving` freezes a cliinstall plan from recorded ownership. Confirming rechecks read-only. A separate explicit irreversible approval executes only the frozen entries; a partial stop or interrupted plan can be retried with the same review version, and terminal lines are fallback only when an entry class cannot be managed or checked here.
- **Packaged desktop with a managed runtime:** `/rules/leaving` and `/rules/platform` review the exact managed runtime removal through `ManagedService.ReviewManagedRemoval`. `ConfirmManagedRemoval` requires the verified person at this computer, separate explicit approval and a matching review digest; it re-verifies and removes only verified generations plus the receipt, updates the ownership record, keeps app data and reports independently observed removed/remaining items. A partial stop persists a private removal record so the same review can be retried.
- **Packaged desktop with a full local Vrooli install:** a completed `/rules/full` setup offers a clear entry to `/rules/leaving`. The removal path asks the releaseinstall owner for the read-only full-setup installation identity, then uses the existing approved `cliinstall` uninstall plan/confirm/verify/partial/resume owner with the desktop's own managed remover. Only a verified, ownership-complete full installation whose source is inside Vrooli's source cache is eligible. The desktop app bundle, the running shell, protected work folders, unrelated apps and unknown services are never removed; the desktop app stays. Damaged, partial, ambiguous, externally checked-out source and missing-ownership installations stay in place with an explanatory message instead of automatic deletion. No terminal lines are shown on this packaged desktop path.
- **Remote and browser guards:** managed removal and leaving execution are local-only, refuse agents and remote targets, and accept no browser-supplied paths, commands or release locations. No raw shell command is generated for the managed desktop path.

## Exact unresolved constraints

- The managed runtime must currently verify byte-for-byte before removal. A damaged active release, or a damaged retained predecessor, is refused with a repair instruction rather than deleting unverified contents.
- In-use rejection covers recorded runtime/agent services, the Windows Bridge task, and a process running from the managed generation. Stopping a service or Bridge task must happen through its existing owner (for example node disconnect) before removal can proceed.
- The managed runtime current-account installer/receipt targets Windows x64. Other platforms keep the honest unsupported/fallback message.
- This path removes runtime generations and their receipt; it does not delete app data, scenarios a person made, keys, backups, or the desktop app. Removing app data would need its own separately owned flow.
- The packaged desktop full-install path refuses automatic removal for a partial or damaged installation, missing ownership entries, or a source checkout outside Vrooli's source cache. A reviewed plan is still stale if a recorded payload changes after review, and a failed step is resumable only with the same frozen plan and review version.
