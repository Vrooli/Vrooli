# Android workspace bridge

The embedded DEX contains three fixed operations. Every process runs as the
already authorized Android shell and communicates over its owning ADB pipe.
The host verifies the uploaded archive by SHA-256 and removes its private
temporary file on exit. The bridge opens no listener and holds no Studio
credential or lease. The workspace service checks authority, target identity
and fresh display state before dispatch.

## USB and wireless input

`InputBridge` uses Android's own `com.android.commands.input.Input` for
bounded taps and discrete keys on Android API 26 or later with the platform
`input.jar`. The host serializes commands, drains an active input during
cancellation and closes an idle process. A successful acknowledgment means
the platform call returned. An ambiguous delivery closes the pipe and
returns `ErrUncertainDelivery`. Never retry the action automatically. Swipes
use the existing single-command route so cancellation ends that gesture.

## Disposable Android 36 guests

Only a private SDK server, verified profile and pinned transport can open
the guest helpers. Phones, paired tablets, TVs and existing emulator
profiles never get guest controller capabilities.

* `GuestDisplay` reads current power, keyguard, geometry and rotation for
  every query. A locked display blocks observation and new button presses.
  A failed probe falls back to the ordinary Android display checks. Only a
  verified pipe can advertise the eight-button digital controller. A hold
  ends on neutral input, pipe closure or the independent watchdog. The host
  also releases buttons when a lease ends, a flow fails or a hold expires.
* The guest prepares one `GuestDisplay video` process using the same
  read-only archive after an independent digest check. It waits on stdin.
  Only an authorized viewer sends the start command to `GuestVideo`, which
  creates a non-secure AVC mirror of the default display. The viewer receives complete codec
  pictures, including the first picture on an idle display. The host checks
  geometry, rotation, byte limits, fresh presentation eligibility and an
  initial keyframe before forwarding. Closing the viewer ends the mirror.
  JPEG uses the ordinary framed screen recorder when AVC is unavailable.

## Build and qualification

The archive is built with `javac --release 8`, Android platform 36 and SDK
build tools 35.0.0. Run `python3 bridge/build.py` to verify it. Use
`python3 bridge/build.py --write` after changing a Java source. The
[temporary Android acceptance check](../../../docs/reference/configuration.md#temporary-android-acceptance-check)
measures changed guest pixels as well as command acknowledgment.
