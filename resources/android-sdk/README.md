# android-sdk

This resource owns the Android host toolchain consumed by the `android-adb`
device-control strategy. Install it through the governed resource lifecycle;
do not run a package manager or copy an SDK into the repository.

`vrooli resource install android-sdk` downloads the official platform-tools and
command-line-tools archives, a pinned JDK 17 distribution, and Gradle 8.10.2;
accepts the Android SDK licenses non-interactively; and installs the API 36
platform, emulator, and host-architecture Google APIs system image. Archives
are staged before activation, and SHA-256 pins are applied to the default Linux
amd64 JDK and Gradle archives. Other hosts may override the official archive
URLs and pins with `ANDROID_JDK_URL`, `ANDROID_JDK_SHA256`,
`ANDROID_GRADLE_URL`, and `ANDROID_GRADLE_SHA256`. A download, checksum,
extraction, license, package, or validation failure is non-zero and names the
failed step.

The resource exposes `adb`, `emulator`, `sdkmanager`, `avdmanager`, `java`,
`javac`, and a Gradle wrapper through `~/.vrooli/bin` when the installation is
healthy. The wrapper selects the governed JDK automatically. The default API level is 36
(`ANDROID_API_LEVEL` may select a newer level but cannot select an older one).
AVD create, list, start, stop, and delete are explicit lifecycle actions.
`resource-android-sdk avd-list --json` lists the configured AVDs available on a
Linux KVM host. To start a profile, run
`AVD_NAME=<profile> resource-android-sdk avd-start --json`. The resource launches
the selected profile without snapshots, or reuses the same running profile,
and returns its profile and ADB serial after verifying its identity and
`sys.boot_completed=1`. A failed or canceled boot cleans up the process started
by that command. Exit code 3 reports an unknown profile and 4 reports a lifecycle
operation already in progress.

`AVD_NAME=<profile> resource-android-sdk avd-stop` stops the verified running
profile. With no profile, stop requires an explicit emulator serial in
`ANDROID_SERIAL` or an unambiguous single running emulator. Both start and stop
use the configured loopback ADB server. For an isolated Android environment,
set the standard Android home variables, use a running private ADB server,
and reserve an even port pair with `ANDROID_EMULATOR_CONSOLE_PORT`.

### Temporary Android guests

`resource-android-sdk avd-session --check --json` reports local readiness
for Device Control. It checks KVM, SDK tools and the installed image without
starting ADB, creating profiles or enumerating the user's devices.

Device Control calls `resource-android-sdk avd-session --json` with an open
stdin pipe. The command uses the already installed image and a new empty
profile. It starts a private loopback ADB server with a USB selector that
matches no real device and launches the emulator outside the ordinary ADB
discovery range. The first line on stdout identifies the booted profile,
serial, private server port and temporary home for the calling provider.
Keep these coordinates internal to the provider.

Closing the pipe ends this guest and its private ADB server and removes the
temporary directory. Existing profiles and the operator's ADB server remain
independent. The command takes no profile or device selector. It never
installs or downloads a system image.

For hermetic unit tests, set `ANDROID_SDK_SKIP_COMPONENTS=1` and provide a
platform-tools test archive through `ANDROID_PLATFORM_TOOLS_URL`. This bypass
also skips the large JDK/Gradle archives and is intentionally not used by the
normal resource lifecycle. The standalone `toolchain-install` lifecycle verb
installs only the pinned build toolchain when the SDK is already present.
