# Debt reduction boundary counter

`measure-authored-lines.py` compares a Git baseline with the current checkout for a set of disjoint, repository-relative owner paths. It reports each owner's categories and a combined boundary. Authored lines are implementation, tests, documentation, and formal artifacts. Generated files, locks, evidence, binary and non-UTF-8 files, bundles, and receipt-verified materialized copies are reported separately.

Run from anywhere by naming the repository explicitly:

```bash
python3 scripts/debt-reduction/measure-authored-lines.py \
  --repo /path/to/Vrooli --json <base-ref> <owner-path> [<owner-path>...]
```

`--depth N` adds per-directory breakdowns. Owner paths must be disjoint and relative to the selected repository root. JSON output includes the resolved root, verified Git base, current `HEAD`, the counter source SHA-256, and a SHA-256 over the measured relative paths and bytes. The two hashes bind the result to both the counting policy and exact measured source snapshot; they do not attribute dirty changes to a contributor. Nonignored worktree additions are included.

Every boundary reports both authored lines (implementation, tests, documentation, and formal artifacts) and all UTF-8 text lines, which also includes generated files, locks, and retained evidence. Binary and non-UTF-8 payloads remain separate categories. Use the authored total to assess maintained-code change and the all-text total to compare against older receipts that counted generated or lock files.

The counter classifies Python files named `test_*.py` as tests even outside test directories. Existing exclusions such as generated files and evidence take precedence. When comparing implementation and test counts across counter versions, rerun both sides with the same counter.

The counter measures line volume by a fixed file classification policy. It does not measure behavior, complexity, portability, runtime performance, or debt directly. Materialized-copy recognition currently follows the Secrets Manager Electron template's allowlist and hash receipt; other generated or copied code is not automatically reconciled.

Run its standard-library tests with:

```bash
python3 scripts/debt-reduction/test_measure_authored_lines.py
```
