/**
 * Electron's Linux relauncher cannot use the setuid fusermount helper.
 * Extract-and-run boots the verified image without mount privileges.
 */
type Schedule = (options: { execPath: string; args: string[] }) => void;

function launchArgs() {
    const mode = "--appimage-extract-and-run";
    return [mode, ...process.argv.slice(1).filter(arg => arg !== mode)];
}

export function relaunchAppImage(executable: string, relaunch: Schedule): void {
    relaunch({ execPath: executable, args: launchArgs() });
}

export interface StagedTrial {
    candidate: string;
    original: string;
    previous: string;
    digest: string;
}

// The app that starts the trial has already exited. This small parent survives
// even a crash before Electron loads. The commit point is the atomic rename
// onto the original shortcut. Never restart after that rename or if the old
// installation changed. Paths and desktop arguments are positional data.
const supervise = `
original=$1
candidate=$2
previous=$3
expected=$4
shift 4
matches() {
    [ -f "$1" ] && [ ! -L "$1" ] && [ -x "$1" ] || return 1
    actual=$(/usr/bin/sha512sum < "$1") || return 1
    [ "\${actual%% *}" = "$2" ]
}
if matches "$candidate" "$expected"; then
    "$candidate" "$@"
    [ -e "$candidate" ] || exit 0
fi
matches "$original" "$previous" || exit 0
exec "$original" "$@"
`;

function hex(ref: string) {
    if (!/^sha512:[A-Za-z0-9+/]{86}==$/.test(ref)) throw new Error("Expected a verified SHA-512 artifact");
    return Buffer.from(ref.slice(7), "base64").toString("hex");
}

export function relaunchTrial(trial: StagedTrial, relaunch: Schedule): void {
    relaunch({
        execPath: "/bin/sh",
        args: ["-c", supervise, "update-trial", trial.original, trial.candidate,
            hex(trial.previous), hex(trial.digest), ...launchArgs()],
    });
}
