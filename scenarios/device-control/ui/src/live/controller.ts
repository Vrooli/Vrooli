import type { Surface } from "../api/surfaces";

export type ControllerLayout = "xbox" | "switch" | "wii";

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

// Resolve an on-screen stick position into the signed axis values the
// selected transport publishes. Common names (left-x/left-y/right-x/right-y)
// are honored before falling back to the standard [left, right] ordering.
export function stickAxisValues(
  profile: Profile | undefined,
  left: { x: number; y: number },
  right: { x: number; y: number },
) {
  const raw = (profile?.axes ?? []).map((axis, index) => {
    const name = axis.name.toLowerCase();
    const side = /left|^l/.test(name) ? "left" : /right|^r/.test(name) ? "right" : index < 2 ? "left" : "right";
    const component = /y/.test(name) ? "y" : /x/.test(name) ? "x" : index % 2 ? "y" : "x";
    const stick = side === "left" ? left : right;
    return Math.max(-1, Math.min(1, stick[component]));
  });
  return axisValues(profile, raw);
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

export type ControllerFaceSlot = "south" | "east" | "west" | "north";

export interface ControllerSlots {
  pad: Partial<Record<"DPAD_UP" | "DPAD_DOWN" | "DPAD_LEFT" | "DPAD_RIGHT", string>>;
  face: Partial<Record<ControllerFaceSlot, string>>;
  shoulders: Partial<Record<"l1" | "r1" | "l2" | "r2", string>>;
  center: Partial<Record<"select" | "start" | "home", string>>;
  sticks: Partial<Record<"l3" | "r3", string>>;
  extra: string[];
}

// Resolve profile button names and aliases once so the on-screen controller can
// use the same commands as the hardware mapping and native recording contract.
export function controllerSlots(profile: Profile | undefined, commands: string[]): ControllerSlots {
  const names = new Map<string, string>();
  for (const command of commands) names.set(command.toUpperCase(), command);
  for (const button of profile?.buttons ?? []) {
    const command = names.get(button.name.toUpperCase()) ?? (commands.includes(button.name) ? button.name : undefined);
    if (!command) continue;
    for (const alias of [button.name, ...(button.aliases ?? [])]) {
      const key = alias.toUpperCase();
      if (!names.has(key)) names.set(key, command);
    }
  }
  const used = new Set<string>();
  const pick = (...aliases: string[]) => {
    for (const alias of aliases) {
      const command = names.get(alias.toUpperCase());
      if (command && !used.has(command)) {
        used.add(command);
        return command;
      }
    }
    return undefined;
  };
  const pad: ControllerSlots["pad"] = {
    DPAD_UP: pick("DPAD_UP", "UP"),
    DPAD_DOWN: pick("DPAD_DOWN", "DOWN"),
    DPAD_LEFT: pick("DPAD_LEFT", "LEFT"),
    DPAD_RIGHT: pick("DPAD_RIGHT", "RIGHT"),
  };
  const face: ControllerSlots["face"] = {
    south: pick("CROSS", "A", "BUTTON_A", "SOUTH") ?? pick("DPAD_CENTER"),
    east: pick("CIRCLE", "B", "BUTTON_B", "EAST") ?? pick("BACK"),
    west: pick("SQUARE", "X", "BUTTON_X", "WEST") ?? pick("MENU"),
    north: pick("TRIANGLE", "Y", "BUTTON_Y", "NORTH") ?? pick("HOME"),
  };
  const shoulders = {
    l1: pick("L1", "LB", "BUMPER_LEFT"),
    r1: pick("R1", "RB", "BUMPER_RIGHT"),
    l2: pick("L2", "LT", "TRIGGER_LEFT"),
    r2: pick("R2", "RT", "TRIGGER_RIGHT"),
  };
  const center = {
    select: pick("SELECT", "VIEW", "SHARE", "BACK"),
    start: pick("START", "MENU", "OPTIONS", "PAUSE"),
    home: pick("HOME", "GUIDE"),
  };
  const sticks = { l3: pick("L3", "LEFT_STICK"), r3: pick("R3", "RIGHT_STICK") };
  const extra = commands.filter((command) => !used.has(command));
  return { pad, face, shoulders, center, sticks, extra };
}
