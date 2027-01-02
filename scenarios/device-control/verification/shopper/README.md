# Device Control Linux isolation and Aquila rehearsal

Run from this directory on Ubuntu Noble amd64 with KVM, QEMU, a statically linked BusyBox, cpio, e2fsprogs and a clean Playwright Chromium distribution. Supply only the local Linux artifacts and a new private work directory. The successor needs its sibling stable-linux.yml from electron-builder. The examples use shell variables for those paths.

```bash
./prepare.sh "$work" "$previous" "$successor" "$chromium"
./isolation.sh "$work"/root/boot/vmlinuz-*
./desktop.sh "$work"
```

The first command downloads Ubuntu packages into the work directory. It does not install them on the host. The second boots two minimal diskless guests. The third builds a private ext4 image from the staged packages and starts a desktop in a disposable snapshot. Repeating the desktop command reuses the base and replaces only the init and walk scripts. Build another base in a new directory when inputs change. Each invocation replaces the raw console logs but retains a separate directory per boot with pictures and a JSON receipt. Delete the private working directory when done.

## Boundary

QEMU has no network adapter, host mount, clipboard, monitor or interactive input. Its two serial files receive console text and encoded pictures. Treat both as untrusted. The guest init verifies a fresh home, missing previous marker and no host routes before creating the disposable shopper user. It runs Chromium, Aquila and the fixture as that user under Xvfb. The trusted system packages and artifacts are the only inputs. Never include browser profiles, operator credentials or runtime data in the base.

The page, order ledger and update server all live on guest loopback. The guest uses a temporary test CA for the packaged update URL and discards both private keys before starting Chromium. The updater verifies HTTPS and the artifact digest. The test-only apply option accepts installation after download. A missing restart is recorded separately from a successful manual reopen.

The fixture has no payment provider, external customer, real account, real card or unlock integration. These artifacts exercise the real packaged app and a synthetic shop. They cannot certify the LPBS website, a public update, financial operations or permission to publish. This harness never writes to Nashira's approval database.

## Verify the offline walk

The exporter reads both staged AppImages from the host and checks the
ordered observations against their SHA-256 digests. Each step must appear
once, from download through removal, including both saved notes and the
fixture refund. A failed observation check leaves `partial.json` for
diagnosis. Only a complete sequence yields `receipt.json`. A manual
restart is still a failed update even when the other observations agree.

Run `python3 -m unittest -v` here for the exporter and preview checks.
These checks verify internal consistency. A guest can misreport an event,
so neither a receipt nor a picture is independent proof of a purchase.

## Offline listing previews

After collecting a complete walk, the receipt writer also creates `listing-preview.json` inside the boot directory. It selects the app's opening and session frames, verifies their recorded checksums and binds them to the version and artifact seen at launch. The payment, removal and successor screens stay out. A manual reopen can still yield a picture preview while failing the update check.

To inspect a previous boot without running another guest, use `python3 listing_capture.py /path/to/boot-directory` from this directory. The command prints a manifest referencing existing files. The source is untrusted offline rehearsal data. Do not accept it as online shopper evidence, publication approval or a production listing. The preview writer has no database or network operation.

## Packaged Linux trial

On Ubuntu Noble x86-64, use KVM, QEMU, static BusyBox, e2fsprogs,
SquashFS tools, Python 3 and the installed desktop template development
dependencies. The build uses Electron Builder’s cached x64 AppImage runtime.
Set `APPIMAGE_RUNTIME` to the absolute path of an equivalent trusted local
runtime if the cache layout differs. Allow several GB of scratch space.

```bash
work=$(mktemp -d)
./trial.sh "$work"
```

The command uses Go to cross-compile the Landing Page Business Suite test server for the Linux guest, prepares PostgreSQL 16 inside the guest, builds three disposable Electron
AppImages from [the desktop fixture](../../../scenario-to-desktop/verification/trial/main.cjs)
and runs them as the guest shopper. It checks startup order, automatic
fallback, document retention and the final shortcut. The guest has no network
adapter. The site serves manifests and downloads over loopback and records
signals in its own temporary database. It requires one admitted installation
and one failure before offering the repair. The second trial must record
one opening and no failures. Neither trial can count toward a release.
Read `trial.log` and `trial.events` inside the work directory. Use a new
directory after changing source because the script reuses prepared images.
