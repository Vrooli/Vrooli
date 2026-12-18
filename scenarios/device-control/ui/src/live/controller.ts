import type { Surface } from "../api/surfaces";

export type Profile = NonNullable<Surface["controller_profile"]>;

const standard: Record<number, string[]> = {
  0: ["A", "BUTTON_A", "DPAD_CENTER"],
  1: ["B", "BUTTON_B", "BACK"],
  2: ["X", "BUTTON_X", "MENU"],
  3: ["Y", "BUTTON_Y", "HOME"],
  4: ["L1", "LB"],
  5: ["R1", "RB"],
  6: ["L2", "LT"],
  7: ["R2", "RT"],
  8: ["SELECT"],
  9: ["START", "MENU"],
  10: ["L3"],
  11: ["R3"],
  12: ["DPAD_UP", "UP"],
  13: ["DPAD_DOWN", "DOWN"],
  14: ["DPAD_LEFT", "LEFT"],
  15: ["DPAD_RIGHT", "RIGHT"],
  16: ["HOME"],
};

export function bindings(buttons: Profile["buttons"], commands: string[]): Record<number, string> {
  const names = new Map<string, string>();
  for (const name of commands) names.set(name.toUpperCase(), name);
  for (const button of buttons ?? []) {
    for (const alias of button.aliases ?? []) {
      const key = alias.toUpperCase();
      if (!names.has(key)) names.set(key, button.name);
    }
  }
  const mapped: Record<number, string> = {};
  for (const [key, aliases] of Object.entries(standard)) {
    const name = aliases.map((alias) => names.get(alias)).find(Boolean);
    if (name) mapped[Number(key)] = name;
  }
  return mapped;
}

export function limitButtons(profile: Profile | undefined, buttons: string[]) {
  const unique = [...new Set(buttons)];
  if (!profile?.simultaneous_buttons) return unique.slice(0, 1);
  const limit = profile.max_simultaneous_buttons ?? 0;
  return limit > 0 ? unique.slice(0, limit) : unique;
}

export function directions(axes: number[]) {
  const [x = 0, y = 0] = axes;
  const result: number[] = [];
  if (Math.abs(x) >= 0.7) result.push(x < 0 ? 14 : 15);
  if (Math.abs(y) >= 0.7) result.push(y < 0 ? 12 : 13);
  return result;
}

export function axisValues(profile: Profile | undefined, axes: number[]) {
  return (profile?.axes ?? []).flatMap(({ name, minimum, maximum }, index) => {
    const value = axes[index] ?? 0;
    if (!value || !Number.isFinite(value)) return [];
    const clipped = Math.max(-1, Math.min(1, value));
    return [{ name, value: minimum + ((clipped + 1) * (maximum - minimum)) / 2 }];
  });
}

// A dropped connection cannot leave a control pressed. Refresh inside the
// short window so a single delayed round trip does not interrupt a hold.
export const holdMilliseconds = 250;
export const updateMilliseconds = 100;

const controllerGlyphs = new Map([
  ["DPAD_LEFT", "←"],
  ["DPAD_RIGHT", "→"],
  ["DPAD_UP", "↑"],
  ["DPAD_DOWN", "↓"],
]);

export function formatController(input: {
  buttons?: string[];
  axes?: Array<{ name: string; value: number }>;
  duration_ms?: number;
}) {
  return [
    input.buttons?.map((button) => controllerGlyphs.get(button) ?? button).join(" + "),
    ...(input.axes?.map((axis) => axis.name + " " + String(axis.value)) ?? []),
    input.duration_ms !== undefined && String(input.duration_ms) + " ms",
  ]
    .filter(Boolean)
    .join(" · ");
}
