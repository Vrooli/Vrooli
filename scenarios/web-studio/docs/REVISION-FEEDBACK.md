# Reviewing the next revision

Read the specific page or option you plan to change. For example, `web-studio brief catalog checkout-a` calls `GET /api/v1/works/catalog/brief?label=checkout-a`. With `web-studio brief catalog` the API prefers the declared entry and falls back to the first sorted version. A missing explicit label returns 404.

The response binds the source hash and label to notes, open findings, current checks, feedback and decisions involving this version. Check the decision status before acting on a recommendation. A comment alone carries no verdict. Review attachments and annotations on the version itself. The brief leaves these out so binary data stays out of prompts.

1. Include this evidence in the next prompt with `web-studio inputs compose ./catalog checkout-b --brief brief.txt --from catalog--checkout-a`. Use `--from catalog` to resolve and save the current presentation label at composition time.
2. Set `"revises": "checkout-a"` on the new version when importing it. Both the version POST and works/open accept this field. The earlier version must already exist in the same work. Plain numeric versions such as v2.1 infer the highest lower numeric version. Named alternatives and pages remain independent unless explicitly linked.
3. Capture the new version. Open findings copy once at creation with their original IDs and a `carriedFrom` label. The earlier review remains intact. A carried observation is a request to recheck, not evidence of a new failure.
4. Inspect the new brief and compare with the version's findings. Browser warnings open medium findings and failures open high findings. A repeated observation updates the same finding. An explicit pass resolves its matching `checkKey`. A regression reopens it. Dismissals hold on that snapshot. Static fallback, absent and informational checks cannot certify fixes. Review human findings separately and mark each resolved or dismissed with the existing findings controls.

Existing snapshots gain automated findings on their next browser capture. Historical captures and relationships are not rewritten. Reviews added after a branch was created stay on their source version. Read a fresh source brief before deciding if the branch is ready.

Quality tracks each finding separately along its revision branches. A fix removes that branch from the queue and repeated signals. An open sibling stays visible. Select a historical version to see its original findings and verdict.
