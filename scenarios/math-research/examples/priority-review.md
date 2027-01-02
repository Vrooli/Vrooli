# Priority review for Written on the Wall II

Math Research completed these catalog previews on November 29, 2026 UTC. UHD listed all four conjectures as `open`. The preview used the publisher's statement and definitions, queried Palomar and GitHub, and verified the Git blob ID at each known repository file path. The statement reviews below were performed by AI from the pinned sources. [UHD conjectures](https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/files/conjectures.json) · [UHD definitions](https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/files/definitions.json)

| Conjecture | Captured (UTC) | Palomar | GitHub coverage |
| --- | --- | --- | --- |
| 268 | 04:56:18 | Revision 1531, one relevant registration | Pinned file present, two issue searches had additional pages |
| 269 | 04:56:20 | Revision 1531, one unrelated record for the bare number | Pinned file present, two issue searches had additional pages and one commit search reported incomplete results |
| 434a | 04:57:22 | Revision 1532, zero hits | Pinned file present, all requested indexed queries completed with zero matching candidates |
| 434b | 04:57:23 | Revision 1532, zero hits | Pinned file present, a commit query returned HTTP 403 and the last was skipped during cooldown |

## 268 and 269

Definition 61 averages positive distances with both endpoints in the graph center. Definition 38 averages distances from the center to all vertices. For the path on four vertices the first mean is 1 and the second is 4/3. The two definitions therefore give different inputs to a bound. Definition 73 treats a four-cycle with chords as a four-cycle too. [UHD definitions](https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/files/definitions.json)

- **268.** Ari Gilchrist's versioned Palomar record names `WrittenOnTheWallII.GraphConjecture268.conjecture268`. Its challenge uses the floor, finite connected simple graphs of order at least two, total domination by adjacency, and Definition 61 with a zero value when no center pair exists. The pinned Derek Blair repository has the same statement as `Wow268.conjecture268`, using a rational average. The GitHub index also found `Graffiti268.graffiti268_exact` in `vjdad4m/maths`, which expresses the floor with integer division on the same center pairs. Their commits are dated November 25 at 18:35:19 UTC and 21:44:36 UTC, respectively. Palomar registered Gilchrist's result November 28 at 11:18:16 UTC. All three precede the local Vrooli proof. The 2007 paper supplies the spanning-tree and radius bounds that underlie the local argument. [Palomar record](https://data.palomar-registry.org/entries/PALOMAR-2026-11-28-000041-v1.json) · [Gilchrist challenge](https://github.com/Ari-Gilchrist/wowii-conjecture-268/blob/1d00277a9ab290950e681de9e4bcd890350ba3d7/Challenge.lean) · [Blair theorem](https://github.com/derekblair/math-proofs/blob/e49cbaf4d0033c7354193b3d1a923b040220d365/research/lean-verified-2026-11-25/graffiti-268/Result.lean#L88) · [Blair batch commit](https://github.com/derekblair/math-proofs/commit/af6904cc3fa537b5c4dcea9561b24b69177c6ee1) · [Integer-division theorem](https://github.com/vjdad4m/maths/blob/e1521756a2201c926a9b59775d43717c9deed526/graffiti-268/Proof268.lean#L1657) · [2007 paper](https://www.uhd.edu/documents/academics/sciences/total-dom-2007.pdf)
- **269.** `Refute269.not_graffiti269` gives a counterexample to the ceiling bound, using Definition 61 and the stronger constraint that the graph has zero four-cycles even when chords are allowed. The exact witness independently reproduced by breadth-first search has 268 vertices and 433 edges. Its eccentricities all equal four, so Definition 38 gives the same average. The 71,556 ordered distinct pairs sum to 214,680, giving a mean of 17,890/5,963, strictly above three. Four vertices form a total dominating set, and the ceiling bound demands at least five. The same graph meets the companion floor bound. The Palomar hit for `269` concerns an Erdős running-LCM problem. [Lean refutation](https://github.com/derekblair/math-proofs/blob/e49cbaf4d0033c7354193b3d1a923b040220d365/research/lean-verified-2026-11-25/graffiti-269/Answer269.lean) · [Witness construction](https://github.com/derekblair/math-proofs/blob/e49cbaf4d0033c7354193b3d1a923b040220d365/research/lean-verified-2026-11-25/graffiti-269/README.md) · [Erdős record](https://data.palomar-registry.org/entries/PALOMAR-2026-10-21-000019-v1.json)

## 434a and 434b

Let `d` be the degeneracy of the complement and `M` the maximum-degree vertices of `G`. UHD Definition 119 takes the maximum of the minimum degrees of subgraphs, which is `d`. The pinned October 21 Lean sources define `SW` as `d + 1`. Taking induced subgraphs gives the same maximum as taking all subgraphs, since adding back edges on the same vertices can only raise the minimum degree. [UHD Definition 119](https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/files/definitions.json) · [Earlier Lean definition](https://github.com/kiankyars/math/blob/29b94dd75b06bb7099ecf9ec49645ff63214b65c/OpenProblem/WOWII434.lean#L46-L48)

- **434a.** The live catalog bound is `|M| + 2⌊d/2⌋`. The pinned theorem gives `|M| + 2⌊(d + 1)/2⌋`, which agrees for even `d` and is larger by two for odd `d`. The same file disproves a reading of an older statement that counts pendants. The current UHD statement explicitly uses maximum-degree vertices. [Pinned theorem and pendant variant](https://github.com/kiankyars/math/blob/ec03fc8984b3d19dd6f969d73792877a53f3d504/OpenProblem/WOWII434.lean#L175-L213)
- **434b.** The catalog bounds `i(G)` by `δ(G[M]) + 1 + d` unconditionally and by `δ(G[M]) + d` when the diameter exceeds two. Substituting the pinned file's definition into its diameter clause gives `δ(G[M]) + d + 1`, the catalog's unconditional bound. Matching theorem names leave this one-unit gap in the diameter clause. [Pinned theorem](https://github.com/kiankyars/math/blob/29b94dd75b06bb7099ecf9ec49645ff63214b65c/OpenProblem/WOWII434.lean#L147-L155)

The four-vertex path exposes both gaps. Its complement is another four-vertex path, so `d = 1`. The two middle vertices of the original path induce an edge, so `|M| = 2`, `δ(G[M]) = 1`, and the diameter is three. The catalog right-hand sides for 434a and the stronger 434b clause are both 2. Substitution into the earlier Lean right-hand sides gives 4 and 3, respectively.

## Reproduce the searches

Run these commands against Math Research with the repository-file check available. Space the two pairs of previews at least one minute apart to stay within the service's anonymous GitHub search quota.

```bash
math-research catalog preview wowii 268 --definition 38 --definition 61 \
  --priority-query 'WrittenOnTheWallII.GraphConjecture268.conjecture268' \
  --priority-query 'total domination average distance centre' --json > 268.json
math-research catalog preview wowii 269 --definition 38 --definition 61 --definition 73 \
  --priority-query 'Refute269.not_graffiti269' \
  --priority-query 'total domination center distance' --json > 269.json

math-research catalog preview wowii 434a --priority-query 'WOWII434.conjecture434a' \
  --priority-query 'Szekeres Wilf independent domination' --json > 434a.json
math-research catalog preview wowii 434b --priority-query 'WOWII434.conjecture434b' \
  --priority-query 'Szekeres Wilf independent domination' --json > 434b.json
```

Save the JSON with its source hash, timestamps, provider revisions, queries and candidate links. The recorded SHA-256 of the complete UHD conjecture feed was `be996f263ee2d6ae077fd3e9a3e7f79a824e1be160ee284e5f3b7dd7151aaadb`. The definitions feed was `3939e996f49620ca3a59244f503f921a70fcfd297008afbf682c440b85ce2418`. Each preview hashes just its selected catalog record and definitions. [Conjecture feed](https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/files/conjectures.json) · [Definitions feed](https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/files/definitions.json)

Palomar queries use the `q` field and `trust=all`. GitHub index queries send `q` with `per_page=10` to the reported scope. Each `repository_file` query is an exact GitHub Contents API URL, and its candidate ID is the verified Git blob SHA. Additional public files can be checked by supplying a `github-file:` lead with a pinned commit and blob SHA. [Lead syntax](../README.md#capture-and-review-a-catalog-statement) · [Palomar API](https://palomar-registry.org/llms.txt) · [GitHub Contents API](https://docs.github.com/en/rest/repos/contents)
