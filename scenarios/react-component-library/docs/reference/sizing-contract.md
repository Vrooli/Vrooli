# Control sizing contract

`ControlBase/1.2.3` owns control sizing; `BaseStyles/1.3.5` owns the shared size tokens. The six rungs and exact values live in those published sources.

## Touch floor

On a coarse pointer, a marked rung grows its real box to the 44px minimum. Precise pointers keep the selected rung. Use `denseTapTarget` only when a caller owns hit testing in a deliberately dense strip. See [ControlBase](../../library/components/ControlBase/versions/1.2.3/ControlBase.tsx) and its [dense-target story](../../library/components/ControlBase/versions/1.2.3/story.json).

## Density

`density` changes internal spacing and never lowers the minimum target. The [ControlBase story](../../library/components/ControlBase/versions/1.2.3/story.json) records the supported size and density cases through `data-control-size` and `data-control-density`.
