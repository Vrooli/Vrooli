# Device Control capture redaction policy

Device Control captures screens only through the existing device lease and
owner evidence flow. For authorized local use, capture is unredacted by default.
This matches ordinary personal-device research and debugging workflows.
Evidence remains subject to the existing local storage, artifact access, audit,
and retention behavior.

## Optional redaction

A flow can set `redact_sensitive_content: true` to request the configured
producer transform. The default is `false`; a capture with no transform records
`redaction_verified: false`, `redaction_not_requested`, and
`content_classification_not_performed`.

For images, the transform masks only sensitive regions explicitly supplied by
the flow. It does not scan or classify the rest of the screen. A request without
valid regions is refused. Text captures apply configured credential and
six-digit-code patterns. Automatic video redaction is unavailable; a requested
video transform is refused rather than claiming the video was protected.

`redaction_verified: true` means only that the declared transform completed. It
does not mean the content was semantically classified or found free of personal
information. Evidence metadata reports the applied rules and this limitation.

The legacy `allow_unredacted_capture` field remains accepted for compatibility
and retains its actor audit. New local captures do not need an opt-out because
unredacted capture is the normal default.

## Sharing and retention

Local evidence access does not authorize external sharing or publication. Those
operations remain governed by their own approval, classification, and retention
rules. This policy does not change evidence storage or retention boundaries.


## Android workspace history

An authorized agent attach or successful tap can produce a private checkpoint.
Capture runs independently of the input lease slot and publishes only while the
exact grant and turn remain active. Playback uses the workspace owner's identity
and the stable target ID. It can continue after release, provider restart, or
device disconnect.

Automatic retention supports selected Android Settings surfaces. Device Control
uses the native secure screenshot path, checks the foreground app and window on
both sides of capture, and masks verified status and navigation regions. It
withholds the image when Android cannot establish those bounds or reports an
unsupported, locked, protected, or obscured screen. The policy uses platform
visibility signals and explicit masking regions. Live display access has its
own authorization path.

Checkpoints, including their images, expire after seven days. Device Control
keeps at most 40 checkpoints per owner and target, 120 across the provider, and
2 MiB per PNG. It stores each image with its metadata in the routed provider
database.
