# BK-37 engine bake-off

Run from the repository root:

```bash
python3 scenarios/book-studio/api/tests/bakeoff/run.py
python3 scenarios/book-studio/api/tests/bakeoff/run.py --check
```

The first command measures the exact retained proving-ground PDFs and writes
`results.csv`. The second independently recomputes the measurements and checks
that the committed table still matches. The script reads retained artifacts
only; it does not modify the edition store.

## Current evidence boundary

The table includes a measured retained-output baseline for each requested book
and one explicit row for every candidate engine/book pair from map/07 §7.2.
The candidates are Chrome + Ghostscript, WeasyPrint, Vivliostyle, and Typst.
Candidate rows mark measurements `not_rendered_no_authorized_adapter` because
no same-source renderer adapter currently runs all three manuscripts.
Availability is measured at runtime;
`no_authorized_same_source_adapter` means the executable exists but calling the
local packaging implementation directly would bypass Book Studio's authorized
operation boundary. This harness does not do that.

The BK1 baseline uses the retained 46-logical-page trade edition; its page map
and interior PDF remain in the edition store. A Place Out of the Rain and Tap,
Tap use the exact fixed review PDFs and hashes already pinned by
`test_proving_ground_books.py`. Their retained verification records do not
provide full logical page maps, so equality is left unknown. The two full
PDF/X-conformance cells are also unknown because no PDF/X validator is
installed. `blank_pages` lists only pages with neither extracted text nor an
image XObject nor a path, shading, or image paint operation; this structural
check does not prove visual blankness. `page_boxes_exact` means the MediaBox,
CropBox, TrimBox, and BleedBox tuples are identical on every page; it does not
compare them with a missing printer-profile target trim.
Original-render elapsed time and peak RAM are marked
`not_retained_original_render`.

This is a reproducible baseline and a complete candidate availability matrix,
not a completed engine bake-off. To close BK-37, supply an authorized adapter
that renders the same immutable source for each available candidate, preserve
logical page maps for all three books, and add a PDF/X validator. Re-running the
single command then regenerates the committed measurements.
