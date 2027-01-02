const e=`# Historical speaker-attributed corpus evaluation

This page describes the retired server harness. The [current local corpus](eval-harness.md) holds plain references and tags. Its export has no timed annotations, authenticated reviewer receipt or speaker attribution score.

Corpus timed references may include a \`speaker_id\` on each word. The labels are
anonymous and local to one clip. Word intervals are ordered by start time and
may overlap, so simultaneous speech remains representable. Blank IDs leave a
word outside the diarization denominator. A speaker score is acceptance
eligible only after an independently authenticated human has reviewed the
speaker labels for the exact timed reference.
The \`TimedReference.words\` array order is the canonical flattened order used to
validate \`reference_text\`; it may serialize overlapping speakers in either
order. WDER instead compares each speaker's words in start-time order.

The lab evaluation report uses **word diarization error rate (WDER)**:

\`\`\`text
(unmatched attributed reference words + matched words with wrong/unknown speaker)
-------------------------------------------------------------------------------
                    attributed reference words
\`\`\`

Lexical matching uses the same lowercase, punctuation and symbol folding as
WER. The evaluator chooses the optimal one-to-one mapping between anonymous
predicted and reference speaker IDs separately for each clip, then aligns the
words within each mapped speaker stream. Every annotated
reference word counts independently, including overlapping words. A deleted
word, a matched word with no predicted speaker, or a speaker confusion is an
error. Insertions do not add to the reference denominator. Reports also include
lexical coverage so a low WDER cannot hide missing transcript words. Clips with
no reviewed speaker labels or without usable canonical PCM are reported as
unscored with a reason.

\`TimedReference.provenance\` is an importer assertion. \`ReviewReference\` binds
only the transcript text. The corpus review panel has a separate **Confirm
speaker labels reviewed** action, backed by \`CorpusService.ReviewAttribution\`.
The server requires an independently authenticated human with
\`audio-tools:write\`, records the protocol and server time, and stores a digest
of the ordered word text, interval bounds, and speaker IDs. Since each interval
is kept independently, overlapping words are included. The review form submits
the digest it displayed; a changed annotation is rejected as stale. The receipt
also binds the clip audio digest and authenticated identity hash. The stored
display label is the fixed value \`authenticated human\`; no name or email is
persisted as the reviewer identity.

WDER reports include explicit skip reasons for absent, untrusted, stale, or
invalid attribution receipts. WER and timing drift retain their existing
transcript and timed-reference qualification behavior. A valid receipt enables
WDER scoring only; it does not by itself qualify a model or establish
performance for running, whispering, noisy public spaces, or poor microphones.
Synthetic regression fixtures verify scoring behavior only.
`;export{e as default};
