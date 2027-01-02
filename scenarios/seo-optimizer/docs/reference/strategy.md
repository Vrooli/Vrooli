# How Trace chooses work

Open **Strategy** to follow a visitor from the current page to an outcome. Select a check to see the evidence, try a hypothetical result, or record an observation. Hypothetical results live only in the preview response. Use **Edit strategy** to enter the audience, strongest substitute, evidence to show, outcome denominator and stopping condition. A project without a URL can still compare a private concept with the best free alternative.

A new plan revision requires fresh evidence. A name change preserves the journey. A change to the goal or primary property retires the previous journey, manual evidence and trial. A compatible capture can still identify a broken route. Browser evidence never establishes search demand, permission, ownership, revenue or customer success.

## Decision contract

GET `/api/v1/projects/{id}/strategy` projects the authenticated project's current records. Each stage has a nonempty list of checks. Each check has a project-unique ID, typed signal, human label, action, test and optional prior research. A plan by itself cannot pass any check. Only the first unresolved stage supplies recommended work, with a suggestion limit of 2. The remaining work stays available. Reproducible navigation failures precede metadata checks. A confirmed failure in the first journey step also takes priority over an unavailable screenshot. A passing private test does not clear public checks.

POST the same route for a read-only preview. Choose a preview body.

```json
{"id":"journey","state":"pass"}
```

```json
{"rule":{"signal":"journey","when":"fail","action":"Replay the last action"},"probes":[{"name":"Button missing","signal":"journey","state":"fail","expect":true},{"name":"No receipt","signal":"journey","state":"unknown","expect":false}]}
```

Use `{"plan": ...}` for a proposed journey. The server rejects duplicate checks, empty steps, incompatible goals and unknown rule effects. A signal starts with a lowercase letter followed by lowercase letters, digits or underscores (maximum total length 51). Reserved authority and effect names cannot become signals.

Save records through the project records API with the current record revision or zero for a new key. A roadmap uses kind `roadmap`, key `current`. An observation uses kind `evidence` and a fresh key. Copy the exact goal and planRevision from GET. Include id, signal, state, source, seen, at (UTC date or RFC 3339 instant) and ttl (1–365 days). The newest entry from a source supersedes its earlier entry. Independent current disagreements require investigation. Stale, future and unsupported observations cannot pass. Keep literal zeros distinct from missing data.

## Private methods

**Methods** compares a page-load hypothesis with a visitor-action hypothesis against the same cases. Compose a rule on any eligible signal. A trial can suggest a single extra investigation and cannot remove a required check. The generated probes exercise matching, rejection and abstention. These are contract tests. They do not establish usefulness. For an independent comparison, submit labeled positive and negative probes from distinct domains and releases, including an example where the existing method is better. Store a passing proposal as kind `trial`, key `current`. Rollback removes the pointer and preserves record history. It has no outside effect.

## Referral, answer and risk evidence

**Links** combines saved leads and external pages mentioned by the latest capture. A page is a lead regardless of how many fragment anchors point to it. Check editorial fit and existing mentions before preparing anything. Referring-page checks search the bounded source-link set for an exact resolved address, ignoring fragments. Missing or inaccessible evidence remains inconclusive. Keep a manually reported submission distinct from an observed link. Nobody is contacted or paid.

**AI answers** records the exact question, engine, context, date, claim, citation and independent source. Repeat under matched conditions. A citation is distinct from a visit. A visit is distinct from a completed action. **Risks** combines unresolved checks with owner-entered assumptions. Controlling a risk requires evidence and leaves independent release checks intact.

The authenticated project workspace holds customer research and publisher records. No customer catalog ships in the UI bundle. Prior research is explicitly dated and must be rechecked before relying on an offer or publishing any claim.

### Checking an unfamiliar publisher

The discovery list combines saved prospects, public outbound links from the current URL, sources behind the current journey and citations for the current buyer question. The interface flags possible contribution pages and holds paid routes for review. These textual cues are heuristics. Verify the publisher’s actual rules, ownership, reader fit, relevant examples and prior submissions. If no lead exists, prepare a scoped comparison from the audience and question in Strategy.

**Check publisher page** sends a public source and a destination on the selected site to POST `/api/v1/projects/{id}/strategy/publisher`. The server checks public exposure and Device Control access before and after the read. The destination is used for comparison only. The server reads bounded HTML using the capture service’s network rules. It does not follow redirects. It inspects anchors beyond the capture preview limit, resolves the HTML base, ignores fragments, preserves query parameters and skips explicitly hidden subtrees. An exact match includes the first anchor’s label, declared relationship and location plus a count of matches. Coverage counts source anchors with an address. Repeated anchors are not independent referring websites.

The interface retains the resulting observation with its time and content digest in the project’s referral history. Use **Compare with Device Control** for an independent capture. Compare dates, coverage and redirects before investigating an apparent loss. The source scan cannot prove CSS visibility, JavaScript behavior, reader interest or a completed referral. A publisher that merely links to the homepage has not necessarily linked to the product. Separate owner-controlled profiles from unsolicited third-party mentions.
