---
name: practical-seo
description: Audit and improve organic search for a website, product launch or service page using crawl evidence, demand research, conversion checks and a dated rollout.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [seo, search, marketing, websites]
  status: active
  revision: 2
  createdAt: "2026-12-08T17:12:00Z"
  updatedAt: "2026-12-08T20:04:25Z"
  origin:
    kind: authored
---

## Practice focus: Practical SEO

Make the pages that answer buyer questions discoverable and measure whether search brings qualified actions. Start with the live URL and downstream conversion before changing titles or starting a content calendar (R1, R2).

Use this skill for a technical and editorial search audit, a launch or migration, and a recurring discovery plan. Commercial approval and publishing stay with the owning workflow. For current policies, thresholds, and tool links, read [Search sources and checks](references/search-sources.md).

### Diagnose the limiting step

Agree on the offer, geography and one measurable conversion. Map the live URL inventory to page purpose. Inspect the server response and rendered DOM for the home, each money page, one supporting page, and any redirect or duplicate. Save the inspected URL, timestamp and exact observed result.

| Observable symptom | Do first | Evidence to advance |
| --- | --- | --- |
| Intended URL errors, redirects wrongly, is blocked or canonicalizes to another host | Fix the owning route, index declaration or site-origin configuration. Rebuild the sitemap from the same published URLs. | Correct status and final URL, coherent live canonical, robots directives, sitemap and internal link. |
| Search reports a different canonical | Compare duplicates, locale and query variants, redirect destinations, internal links and sitemaps. Align them toward the preferred live page. | The site's signals agree. Record separately what Search Console currently selected. |
| Page is indexable but earns few relevant impressions | Check real query language in Search Console, support conversations and current SERPs. Compare the promise and evidence of the page against the visitor's job. Merge overlap or create one page where a distinct job has no home. | A query-to-page map with a single primary URL and differentiated first-party evidence. |
| Impressions rise while qualified traffic stays flat | Compare position, SERP features, title/snippet promise and page intent by query, country and device. Change one page cohort at a time. | Comparable periods with target cohort, denominator and confounders recorded. |
| Traffic arrives and the conversion stalls | Walk the search-to-page-to-action journey on mobile. Verify form success and failure, pricing, contact route and the event recorded when the action completes. | Real browser receipt and successful event with a qualified-action definition. |
| Existing pages work but relevant sites rarely cite them | Publish one useful reference asset and map it to specific readers and relevant publishers. Pitch the reason each audience would use it. | Accessible asset plus earned mention or qualified referrals. Record status and results. |

Verify availability, index selection and conversion separately. When evidence contradicts the diagnosis, revisit the limiting step.

For AI answer visibility, keep a fixed set of buyer questions separate from exploratory prompts. Repeat each under comparable conditions and save the platform, model, market, language, account state, time and cited URLs. Report citations per observed run separately from referral clicks and qualified actions. Mark missing runs unknown. Use `~/.vrooli/research/library/seo-aeo/checks.jsonl` for the sampling method (`14-aeo-geo-and-ai-search#ai-prompt-run-protocol`). Treat a single answer as an example.

### Build and validate the rollout

1. Export the last 90 days where available. Capture Search Console and Bing search trends, query intent, brand/nonbrand, devices and geography. Record organic landing cohorts and qualified conversions from analytics or CRM. Leave unavailable metrics blank with their source.
2. Prioritize crawl or origin defects that affect money pages. Verify redirect and canonical consistency, XML sitemap entries, rendered content and crawlable links. Keep variants, checkout and account surfaces out of discovery as the site owner intends. A robots block alone cannot remove known URLs from an index.
3. Draft changes around the buyer problem and offer. Use a unique title, descriptive main heading, clear CTA and visible terms. Include original proof such as a walkthrough, useful tool or case study. Plan supporting guides only where user questions merit a separate page. Link each guide back to the relevant service and from its logical parent.
4. Inspect field Core Web Vitals and reproduce issues with mobile lab runs. Make a named change tied to the measured bottleneck. Apply structured data only for a supported feature that matches material visible on that page. Validate after release.
5. Earn references through useful original assets, relevant communities, unlinked mentions and partnerships. Keep an outreach target and useful reason per destination. Use platform disclosure and attribution rules. Route external messages through the approved publishing workflow.
6. Put each planned change, article, or review in the owner's dated schedule. Record URL, owner, local time and zone, proof or draft link, dependency and expected measurement. Review index and crawl changes after discovery, then compare qualified actions at the next meaningful data window.

Use the [release and measurement checklist](references/release-checks.md) to verify the affected URLs in a browser and record the next dated decision.

### Output

Leave a page inventory, evidence-linked priority fixes, an editorial and reference backlog, a dated rollout, and the metric definitions in the site's owning plan (R4, R7). For every material change, record the expected effect, actual observation and the next condition for adjustment.

### Troubleshooting & Edge Cases

If Search Console is unavailable, do the HTTP, render, links, index-directive and conversion checks now. Separate those verified observations from search performance. If the site publishes a generic canonical host, repair the configured public origin before requesting indexing. A site migration needs a complete URL mapping and live redirect walk before promotion.

| Anti-pattern | Why it fails | Better |
| --- | --- | --- |
| Copy the same title or outline onto multiple location pages | Search engines and buyers see little distinct local value. | Use one relevant service page until firsthand location-specific content justifies another. |
| Submit a sitemap full of redirects or placeholder origins | The main discovery feed contradicts the business URLs. | Generate only eligible final URLs from the verified canonical origin. |
| Optimize for backlink totals or AI citations alone | The metric can rise while relevance, trust and qualified demand stay flat. | Track earned references, referral quality and actual search conversions. |
| Treat lab performance as field performance | A single test misses the user's device and network distribution. | Use field data when available and lab traces to diagnose causes. |
