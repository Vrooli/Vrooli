# Open your first photo

## Start Tarazed

From the Vrooli checkout, run setup once. Start the service and wait for the address to be ready.

```sh
make -C scenarios/image-tools setup
vrooli scenario start image-tools
vrooli scenario wait image-tools
```

Open [Tarazed](http://127.0.0.1:20005) on the same computer. If you use a protected tunnel, open its saved address instead. The home app opens directly. Do not forward this port to other people.

## Bring a picture in

1. Select **My phone** and decide whether to look for people and pets. **Not now** leaves that processing off.
2. Choose files on the current device. A browser selection puts a copy in your library. For a large collection on a mounted disk, [set up a source folder](reference/library.md#bring-pictures-in) first. That import can continue when you close the browser.
3. Open a picture in **Photos**. Try the heart, open **Details**, and add a note. Return to the grid and find the picture again.
4. Select **Edit**. Try a suggestion, adjust it, and compare to the original. Use **Done** to keep your work. Reopen the picture to see its steps.
5. Select **Send out**. Choose a size. Check the actual dimensions and privacy choices. Download the file and inspect it before sharing.

The library can work offline. A missing model, a request for a remote service and a review hold are three different situations. Check the reason on the card before installing or retrying anything. Installing the first Python model can use several gigabytes beyond its weights.

## Protect your work

In **Settings**, open the library backup controls and save a full archive to a separate disk. Connect all source folders first. A settings file alone contains no originals. Try [restoring a copy](reference/library.md#move-to-another-disk-or-computer) before moving computers.

## Check the service from a terminal

```sh
image-tools tools list --json
image-tools models list --json
image-tools safety policy
```

If the page does not open or an import stops, see [Troubleshooting](guides/troubleshooting.md).
