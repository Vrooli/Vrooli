# Recover files on a different computer

In Vrooli Onboarding, open **Computers**, choose **Bring the old house along** and open **From a backup**. You can use this when the original computer no longer answers.

1. Mount the backup drive on the receiving computer. Enter the path to the folder containing `vrooli-backup-destination.json`. Use the drive with the original repository and its description. For a new connection, keep the same folder location relative to a supported volume with a stable device identity. A network mount without that identity may be readable for preview only.
2. Choose **See what’s saved**. Data Backup Manager checks the description against the repository and opens a temporary read-only connection. It shows the newest complete copy for each app and item, including copies made by another computer. Incomplete or unrecognizable entries count as unread. Personal copies of individual folders are managed separately.
3. If the receiving computer lacks the backup key, recover the key using the installation’s recovery process first. Onboarding does not ask for the repository password. The owner needs a verified desktop session, an installation owner sign-in or a verified owner identity through the configured tunnel. Seeing the library alone gives no access to the backup.
4. Select the items and check the destination. The recovery button confirms those items and, when indicated, the connection to this drive. A new connection checks the device, verifies the selected snapshots and updates the recorded path on the drive. The backup service needs room for two copies of each item while checking it, in addition to previously recovered files and the disk reserve.
5. Return to the same section to follow the latest recovery. **Copy folder path** gives you the folder on the receiving computer. Each verified item has its own directory. Import exports with the app or database that created them. Existing app files, settings and keys stay in place.

## If something goes wrong

If the preview changes, review it again. A disconnected drive, a missing snapshot, an unsafe link or a failed comparison leaves that item unavailable. Other verified items remain in their own folders. If contact is lost, check progress first. Retrying the same confirmation returns its original receipt. Starting another recovery uses a new folder.

If the service stops unexpectedly, unconfirmed items are shown as interrupted. Check the folder before retrying. An interruption can leave a private staging directory or a file placed just before the receipt was updated. The backup may also have been registered. Check the destination in Data Backup Manager before changing the drive.

## What the services check

The four calls are defined in [HeldCopyService](../../../packages/proto/schemas/data-backup-manager/v1/heldcopy/heldcopy.proto). Onboarding relays only these calls to the local backup service. Each side verifies the person and the owner’s proof. Agents cannot use this workflow.

- `DescribeCopy` checks the description, directory and repository identity.
- `ListCopy` reports the available snapshots, the recovery root, whether a connection is needed and the digest of this preview.
- `StartRecovery` rechecks the preview, the selected IDs and the confirmation key. It allows one active recovery. Only a confirmed selection can connect the backup. The worker reads each snapshot twice, compares the second read to the first file manifest and checks saved file counts and byte totals before publishing the directory.
- `GetRecovery` reads an individual receipt or the latest receipt for this computer. The service keeps receipts and restored files under `recovered` in its state directory.

The receipt describes the files as they were checked. It does not certify application startup, database import, the rest of the repository or the freshness of the computer’s scheduled backups.
