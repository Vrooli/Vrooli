# Write release notes in Versions

For an approved stable Linux website update, open **Versions** and find **What people will notice**. Write up to 800 characters or select **Suggest notes from changes**. Expand **Review suggested lines and sources** to see the two revisions and the commit behind each line. Check that each change matters to customers, remove private details and rewrite technical language before choosing the audience. Only the edited text goes to customers.

Typing while the comparison runs keeps your words. To replace them with the suggestions, clear the field and choose **Use these lines** in the sources panel. You can write notes by hand for a first release, when no suitable changes are found or when Git Control Tower is unavailable.

## How suggestions are selected

The deployment write permission covers `POST /api/v1/shops/{shop}/notes`. Send the app, profile, approval_id and digest of the approved file. The server checks that the review, candidate revision, Linux target and file match. The review supplies both the deployed predecessor and candidate commits.

Git Control Tower can save or reuse a comparison in its Release Desk database. Deployment Manager checks both pins and requires the predecessor to be the merge base. It asks for the first 100 commits in the exact scenario area. Up to three distinct short feature, fix or performance subjects become editable lines. For comparisons spanning multiple areas, the subject must name the app as its scope. The filter skips common signs of private data. Review each line for details that should stay internal.

The request starts no model jobs, writes no repository files and never publishes a release.
