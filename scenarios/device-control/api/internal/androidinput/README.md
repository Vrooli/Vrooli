# Android input bridge

This package contains a candidate low-latency shell input helper and its host
protocol. Device Control's workspace route can use it for taps and discrete
keys; the change still requires deployment and end-to-end viewer qualification.

The helper runs as the existing authorized Android shell process. It accepts
only bounded key, tap, and swipe messages on standard input and invokes the
device's own `com.android.commands.input.Input` implementation. It does not
listen on a socket or hold a device lease. A successful acknowledgement means
that implementation returned; it does not prove that the application received
the input or that its pixels changed.

The workspace owner validates the lease, device identity, unlocked display, and
geometry before each command. It serializes input across each device, drains
the helper on cancellation, closes it after idle, and cleans up its device
artifact. If delivery becomes ambiguous, `Client` closes the stream and returns
`ErrUncertainDelivery`; callers must not retry the action automatically. Swipes
remain on the existing input route until cancellation of an active gesture is
qualified.

The embedded dex archive is built with `javac --release 8` and Android SDK build
tools 35.0.0. Run `python3 bridge/build.py` to verify it, or use `--write` after
changing the Java source. The current helper requires Android API 26 or later
and the platform `input.jar`; other devices need a qualified fallback.
