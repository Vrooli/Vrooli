# textmetrics

This package measures repetition, compression, sentence burstiness,
readability, type-token ratios, lexicon spans and differences between drafts.
It has no runtime dependency on Prose Studio.

`AnalyzeSet` compares lowercase words. Each pair gets the average of cosine
similarity on word counts and Jaccard similarity on distinct words.
`AnalyzeSetSemantic` accepts caller-provided vectors and uses cosine similarity
instead. Neither measure establishes factual accuracy or writing quality.

The matrix is symmetric. Each pair contributes once, excluding the diagonal.
For two or more candidates, diversity equals one minus mean similarity.
Identical wording can yield a measured zero. With fewer than two candidates,
`pair_count` is zero and `diversity_available` is false. The numeric fields
remain present as zero for wire compatibility. Exclude these rows from
comparisons. On older records without the flag, check that `candidate_count`
is at least two before interpreting the stored score. Older lexical records
described 1–3 grams in the basis label even though the scorer used words.
