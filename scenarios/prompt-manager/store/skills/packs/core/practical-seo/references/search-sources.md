# Search sources and checks

Primary sources checked December 8, 2026. Recheck a specific policy before implementation.

| Question | Primary source and check |
| --- | --- |
| Minimum eligibility, crawl and visible content | [Google Search Essentials](https://developers.google.com/search/docs/essentials) and [SEO Starter Guide](https://developers.google.com/search/docs/fundamentals/seo-starter-guide). Compare declared and rendered page behavior. |
| Redirect and canonical conflicts | [Google canonical guidance](https://developers.google.com/search/docs/crawling-indexing/consolidate-duplicate-urls) and [URL inspection](https://support.google.com/webmasters/answer/9012289). Compare the declared canonical and the selected canonical separately. |
| Sitemap and crawl signals | [Google sitemaps](https://developers.google.com/search/docs/crawling-indexing/sitemaps/overview), [robots guidance](https://developers.google.com/search/docs/crawling-indexing/robots/intro), [Bing Webmaster Guidelines](https://www.bing.com/webmasters/help/webmaster-guidelines-30fba23a) and [IndexNow](https://www.indexnow.org/documentation). Check every emitted origin and sample the response path. |
| Content, links and AI search | [People-first content](https://developers.google.com/search/docs/fundamentals/creating-helpful-content), [Google spam policies](https://developers.google.com/search/docs/essentials/spam-policies) and [AI features](https://developers.google.com/search/docs/fundamentals/ai-optimization-guide). Validate claims and usefulness, then track downstream actions. |
| Rich result eligibility | [Google search features](https://developers.google.com/search/docs/appearance/structured-data/search-gallery) and [Rich Results Test](https://search.google.com/test/rich-results). Confirm markup matches the published DOM. |
| Field experience | [Web Vitals](https://web.dev/articles/vitals) and [PageSpeed Insights](https://pagespeed.web.dev/). Inspect 75th-percentile LCP, INP and CLS where data exists. The good thresholds are 2.5 s, 200 ms and 0.1 respectively. |
| Search and conversion reviews | [Search Console](https://search.google.com/search-console/), [Bing Webmaster Tools](https://www.bing.com/webmasters/), [Google Analytics](https://analytics.google.com/) and the owning CRM. Verify the business event in a browser and keep attribution limits explicit. |

Useful low-setup checks are a request with redirects enabled, a rendered DOM walk, and a structured crawl of the published URL set. Store raw evidence when it changes the next decision. A stale third-party score cannot pass an origin or product-flow check.

Google's December 2026 guidance treats generative search as grounded in its search index. It ignores llms.txt for Google Search and has no special generative-search schema. When Search Console offers AI Overview or AI Mode query-group insights for the property, use them to choose one real buyer question to answer with first-party evidence. Measure qualified arrivals or actions next. Keep third-party citation trackers as diagnostics.
