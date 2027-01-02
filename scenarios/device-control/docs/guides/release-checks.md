# Run a release check in a browser and on Android

Suppose your team tests bike reservations. One person reserves a bike on the web, then opens the Android app and looks for the reservation. Save those two programs together in **Library**. Each teammate can run the same versions on an available test device and inspect both results in **Runs**.

The check runs one program, then the other. To verify that data reached the app, add an assertion for the expected reservation on Android. Opening the app alone proves only that the app opened. Each program needs its own test inputs. The check does not copy browser data to the phone.

## Prepare the programs

1. Open Device Control. Use a fresh managed browser and a temporary Android guest or an [unlocked Android test phone](connecting-a-device.md). Close private apps.
2. For each surface, use **Record** in Live. Perform the check, select **Stop recording**, then **Create program draft**. You can also use programs already saved in Library.
3. Inspect the steps. Supply missing selectors, correct masked actions and use named placeholders for typed test values. Add an assertion for the outcome on each surface. On Android, choose **Check visible target**, enter a unique label such as `Reservation status` and set **Expected value** to `Bike confirmed`. Save each program.
4. Leave Live so the phone is idle. Keep the guest running if you plan to use it.

Use one browser tab and a straight sequence of up to 64 steps, starting with a page. Remove retries, branches, credentials and URL queries. Use up to 32 Android steps. Recorded taps and swipes require the same screen dimensions at replay. Avoid personal sessions, passwords and account decisions.

## Save the sequence

1. Select **Library → New → Release check** or **Details → Use in a release check** in a saved program.
2. Enter a name. Choose a browser program and a device program. Select the exact version of each. Use **Swap order** to start on Android.
3. Expand the step lists. Under **Configure checks**, choose which browser findings should block a handoff or appear in the report. The pointing model is advisory.
4. Select **Save check**. Editing a source program leaves the selected versions unchanged.

## Review and run

Choose an idle Android target and fill in the test inputs for this run. Use non-sensitive data, even in a local test. Each destination can retain what you send it. Changing the target clears the inputs on both sides. Browser screenshots are optional. When either program takes a test input, the check turns screenshots off because the app can display that value on either screen.

Select **Review both programs**. Check the order, versions, screen size, assertions, limits and selected phone. Use **Inspect saved parameters** for exact details. Approve changes to a connected test phone, then select **Run once**. A review expires in five minutes. Changes to the target or instructions require a fresh review.

Before either program acts, the check reserves the phone and one browser worker. The browser opens in a new, isolated session when its turn starts. Both reservations last for the check, up to two minutes, including up to a minute on Android. On a busy machine, other runs may need to wait for a worker. A failure, blocking check or missing completion evidence stops the handoff. **Stop check** requests cancellation. Actions that already reached a site or device can still take effect.

## Read the result and repeat safely

In **Runs**, open the release check. **Browser report** and **Android report** open the individual evidence. **Release report** returns to the pair.

- If an action failed or its result is uncertain, check both destinations before repeating it. An interrupted reservation may already exist. Reset the test state when needed.
- Use **Repair in editor** to open the failed step. If a newer revision exists, save the repair as a copy. Saving the program returns you to a draft with the original partner, order and settings. Check both versions, then select **Save check** or discard the draft.
- **Review another run** opens a fresh review path. Compare the selected version with **Original report**. To recover an earlier sequence, select **Restore original sequence and settings** and save it as a new check version. Neither action starts a run.

**Interaction effort** separates observed browser clicks and movement from estimated straight-line distances. The target-width slider changes the proposed width while holding the observed click separation fixed. Lower values in bits indicate easier pointing under Fitts’s law. The estimate does not predict task duration. A scroll or viewport change breaks a comparable movement segment. Android swipe distances use recorded endpoints in device pixels, so keep them separate from browser CSS pixels.

Combined links last up to 30 days. **Remove report link** removes one combined report. **Remove check** removes the saved pair, its versions and its combined reports. Both operations keep the individual programs and surface receipts. Erasing an underlying receipt also retires the combined link.

To remove a browser run and its local screenshots, open **Browser report → Evidence → Review erasure**. Verify the file count and run ID. Enter that ID to confirm **Erase this run**. Device Control refuses the erasure if it cannot verify ownership of every file. The Android receipt remains available in **Runs**.
