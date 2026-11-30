# Writing a proof manuscript

Copy [template.tex](template.tex) to `manuscript/main.tex` in the problem's example or research directory. Keep figures, bibliography files, and other inputs beside the entry point or in its subdirectories. Use standard LaTeX document classes and packages so the source can be handed to another researcher. [Vrooli agent rule R4](../../../docs/agent-system/RULES.md#the-ten-rules)

## Develop the proof from a verified receipt

1. Retrieve the verified receipt and the source-to-target review. Read the published question, its definitions, the registered Lean target, and the checked proof. Use the formal argument to identify the main reduction and the intermediate claims the paper needs. [Proof status and replay bundle](../README.md#export-a-proof-and-inspect-its-status)
2. State the result in the abstract. Give the source's theorem domain, quantifiers, hypotheses, and conventions in the introduction and theorem statement. Cite the original statement and each borrowed result or definition where it enters the argument. Explain the contribution and justify its reductions, exceptional cases, and final implication in mathematical prose.
3. Read the theorem and proof as a standalone argument. Compare the theorem against both the published statement and the exact formal target. Check every lemma's hypotheses, the conclusion, and any equality or boundary cases. Record the receipt ID or replay bundle digest with the review materials so another reader can reproduce the formal check.

The [Written on the Wall II Conjecture 268 manuscript](../examples/wowii-268/manuscript/main.tex) shows how the source's convention for averaging center distances enters the theorem and proof.

## Build the PDF

Use Python 3 and Tectonic. Math Research tests against Tectonic 0.15.0. Put the executable on `PATH` or pass `--tectonic /path/to/tectonic`. [Tectonic 0.15.0 release](https://github.com/tectonic-typesetting/tectonic/releases/tag/tectonic%400.15.0)

From `scenarios/math-research`, allow Tectonic to fill its local support cache on the first build of a manuscript:

```bash
python3 manuscript/build.py --fetch manuscript/template.tex /tmp/math-research-template.pdf
```

Use the offline command for subsequent builds:

```bash
python3 manuscript/build.py manuscript/template.tex /tmp/math-research-template.pdf
```

Use the same command with `examples/wowii-268/manuscript/main.tex` to render the conjecture paper. Use `--fetch` again if a later revision needs uncached font or package files. The build uses the versioned `tlextras-2022.0r0` support bundle and a fixed build timestamp. It compiles relative to the source directory and prints the resulting SHA-256. Use the same engine version and source tree to reproduce the digest. Failed builds preserve any previously generated PDF. [Tectonic CLI](https://tectonic-typesetting.github.io/book/latest/ref/v1cli.html)

Tectonic 0.15.0 needs the bundle index in its cache before offline use. With an empty cache, the engine may try to resolve the bundle URL during startup. [Tectonic 0.15.0 cache implementation](https://github.com/tectonic-typesetting/tectonic/blob/tectonic%400.15.0/crates/bundles/src/cache.rs#L281-L323)

Resolve build errors and unresolved citations or references, then inspect every page of the PDF for legibility, overfull lines, and page breaks. Use an explicit `\date{...}` or `\date{}` for the manuscript date. Keep the source with the research result and the rendered PDF with the review materials. [Vrooli agent rule R6](../../../docs/agent-system/RULES.md#the-ten-rules)

## Package the manuscript and proof

Use the same Python and Tectonic setup and a Math Research CLI connected to the instance holding the verified receipt and statement review. Run from `scenarios/math-research`.

```bash
python3 manuscript/package.py wowii-268 RECEIPT_ID \
  examples/wowii-268/manuscript/main.tex /tmp/wowii-268-review.zip
```

Use a dedicated manuscript directory and keep the output ZIP beside it or elsewhere. The packager copies the entry point's directory tree, including local bibliography files, figures, and other TeX inputs. It skips hidden entries and requires regular files. It builds the PDF from the copied tree using the same Tectonic options as the standalone build. Use `--fetch` to populate the support cache. Use `--instance NAME` or `--api-base URL` to select the Math Research endpoint.

The ZIP contains the PDF, manuscript sources, the original portable proof ZIP, and readable copies of the exact registered statement, Lean target, proof term, receipt, and source review. Use `--evidence FILE` for supporting material such as a citation review or a second verifier result. Repeat the option to include multiple files. The enclosed README gives commands to check the hashes, rebuild the PDF, and replay the proof with the pinned checker. The command outputs the ZIP, PDF, and portable proof digests as JSON and preserves existing output ZIPs.

## Package a manuscript with local checks

Supply the manuscript identifier, source, output, and a script with an interpreter shebang.

```bash
python3 manuscript/package.py STUDY_ID /path/to/manuscript/main.tex /tmp/study-review.zip \
  --replay /path/to/replay.py --evidence /path/to/review.md
```

The packager copies the replay script and supporting files into `evidence/` by filename. The enclosed README gives the replay command, which starts in that directory. Run the checks separately to verify their results. The local workflow needs Python and Tectonic to package the manuscript, and outputs the ZIP and PDF digests as JSON.

## Test the workflow

Run the build tests after caching the template's support files:

```bash
python3 -m unittest discover -s manuscript -v
```

If Tectonic is outside `PATH`, set `MATH_RESEARCH_TECTONIC` to its absolute path for the tests.
