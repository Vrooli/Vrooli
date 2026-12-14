import { useEffect, useState } from "react";
import { DEFAULT_SHORTCUTS, type ShortcutEntry } from "../../consts/shortcuts";
import { shortcutsClient } from "../../api/shortcuts";
import { logActionFailure } from "../../lib/errors";

/**
 * Wire shortcuts to the UI shape. Proto string fields are never undefined, so
 * blank optionals are normalized here rather than at every read site.
 */
function decodeShortcuts(wire: readonly { label: string; command: string; description: string; agentId: string }[]): ShortcutEntry[] {
  return wire.map((entry) => ({
    label: entry.label,
    command: entry.command,
    description: entry.description || undefined,
    agentId: entry.agentId || undefined,
  }));
}

/** The shortcuts a launcher shows: the caller's list, or the effective profile's with its id. */
export function useEffectiveShortcuts(open: boolean, shortcutsProp: ShortcutEntry[] | undefined) {
  const [profile, setProfile] = useState<{ shortcuts: ShortcutEntry[]; profileId: string | null } | null>(null);

  useEffect(() => {
    if (!open || shortcutsProp) {
      setProfile(null);
      return;
    }
    let cancelled = false;
    shortcutsClient.getEffective({})
      .then((response) => {
        if (!cancelled) setProfile({ shortcuts: decodeShortcuts(response.shortcuts), profileId: response.profileId });
      })
      .catch((cause: unknown) => {
        if (cancelled) return;
        logActionFailure("launcher.shortcuts.get_effective", cause);
        setProfile({ shortcuts: DEFAULT_SHORTCUTS, profileId: null });
      });
    return () => { cancelled = true; };
  }, [open, shortcutsProp]);

  if (shortcutsProp) return { shortcuts: shortcutsProp, profileId: null, loading: false };
  return { shortcuts: profile?.shortcuts ?? EMPTY, profileId: profile?.profileId ?? null, loading: open && !profile };
}

const EMPTY: ShortcutEntry[] = [];
