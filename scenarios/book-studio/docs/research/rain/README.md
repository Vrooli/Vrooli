# A Place Out of the Rain · continuity review, 21 December 2026

The operator preferred cover 3 for the construction-paper treatment. That leaves the title treatment and the edition open. Keep the peach frame, warm square of light, dark bob, three buttons, dark boots and layered leaves as visual references. The twelve retained scene files are identical across picture-book proofs 0.6.0–0.9.0 and board books 0.3.0–0.3.1. The 15 December book-pipeline-audit run documents an earlier 0.3.0 picture book. Its evidence cannot validate this sequence.

The retained prompts repeat the paper recipe, but scene 2 describes Bea only by name. Scene 7 already places the pot outdoors before she offers it. The generator can follow that request and still break the story. In the revision, show the branch dripping over an empty sill on turn 7. Show Bea opening the sash before extending the pot on 8. Keep the moth on the rim through 11 so it can fold its wings while the leaves drip. Place the pot on the ground only at 12. Check hand positions, the sill and the darkening porch together.

## Compare the reveal

For children aged 3–6 listening once, can they point to the visitor before Bea sees it? [Early](early.json) shows an ivory wing tip at the end of the drawn road. [Late](late.json) leaves a raindrop there. Both use the same reveal on spread 3. I predict early will prompt more pointing during “Tap. Tap.” Choose late if the wing distracts from the road or gives away the entire discovery. These are executable art briefs. Rendering and child observation remain open.

From the scenario root, compose the matched prompts and replay the [visual findings](review.json) on the retained edition.

```bash
engine=api/src/book_studio/engine
for variant in early late; do
  python3 "$engine/art_directions.py" "docs/research/rain/$variant.json" \
    --role illustration --keep-defaults --output "/tmp/$variant-plan.json"
done
edition=${BOOK_STUDIO_EDITION_STORE:-$HOME/.vrooli/data/vrooli/book-studio/editions}/4f0a4f038d1b6f6f7767a3440c45b15b6e2fce68c8244e10f61efbb5f9e644b3
python3 "$engine/proof_audit.py" "$edition/package-manifest.json" \
  --require-unique-art --continuity-review docs/research/rain/review.json \
  --output /tmp/rain-continuity.json
```

Expected exit 1. All twelve assets are distinct. The visual review holds the sequence for revision. The check verifies evidence coverage, decisions and file identity. A reviewer still has to judge the pictures.
