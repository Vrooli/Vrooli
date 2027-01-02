import { describe, expect, it } from "vitest";
import { axisValues, formatController, bindings, controllerSlots, directions, limitButtons, stickAxisValues } from "./controller";

describe("controller profile mapping", () => {
  it("describes recorded holds using profile button IDs and signed axis values", () => {
    expect(
      formatController({ buttons: ["DPAD_LEFT", "A"], axes: [{ name: "x", value: -0.4 }], duration_ms: 250 }),
    ).toBe("← + A · x -0.4 · 250 ms");
  });
  it("uses native names and aliases before the directional remote defaults", () => {
    const buttons = [
      { name: "confirm", aliases: ["BUTTON_A"] },
      { name: "DPAD_CENTER" },
      { name: "cancel", aliases: ["BACK"] },
      { name: "UP" },
    ];
    const result = bindings(
      buttons,
      buttons.map((item) => item.name),
    );
    expect(result[0]).toBe("confirm");
    expect(result[1]).toBe("cancel");
    expect(result[12]).toBe("UP");
    expect(result[15]).toBeUndefined();
  });

  it("maps a stick to standard directional buttons on digital controllers", () => {
    expect(directions([-0.7, 0.8])).toEqual([14, 13]);
    expect(directions([0.2, 0.1])).toEqual([]);
    expect(directions([1, -1])).toEqual([15, 12]);
  });

  it("deduplicates input and enforces the current profile limit", () => {
    const buttons = ["LEFT", "LEFT", "UP", "A"];
    expect(limitButtons({ simultaneous_buttons: false }, buttons)).toEqual(["LEFT"]);
    expect(limitButtons({ simultaneous_buttons: true, max_simultaneous_buttons: 2 }, buttons)).toEqual([
      "LEFT",
      "UP",
    ]);
    expect(limitButtons({ simultaneous_buttons: true, max_simultaneous_buttons: 0 }, buttons)).toEqual([
      "LEFT",
      "UP",
      "A",
    ]);
  });

  it("keeps normalized analog input inside the range the device published", () => {
    const axes = [
      { name: "x", minimum: -1, maximum: 1 },
      { name: "y", minimum: -0.5, maximum: 0.5 },
    ];
    expect(axisValues({ simultaneous_buttons: true, axes }, [2, -0.8])).toEqual([
      { name: "x", value: 1 },
      { name: "y", value: -0.4 },
    ]);
    expect(axisValues({ simultaneous_buttons: true, axes }, [0, NaN])).toEqual([]);
    expect(axisValues({ simultaneous_buttons: true }, [1, 1])).toEqual([]);
  });

  it("maps virtual stick positions onto the published analog axes", () => {
    const profile = {
      simultaneous_buttons: true,
      axes: [
        { name: "left-x", minimum: -1, maximum: 1 },
        { name: "left-y", minimum: -1, maximum: 1 },
        { name: "right-x", minimum: -1, maximum: 1 },
        { name: "right-y", minimum: -1, maximum: 1 },
      ],
    };
    expect(stickAxisValues(profile, { x: 0.5, y: -1 }, { x: 0, y: 0.25 })).toEqual([
      { name: "left-x", value: 0.5 },
      { name: "left-y", value: -1 },
      { name: "right-y", value: 0.25 },
    ]);
    expect(stickAxisValues({ simultaneous_buttons: true, axes: [{ name: "right-y", minimum: -2, maximum: 2 }] }, { x: 0, y: 0 }, { x: 0, y: -0.5 })).toEqual([
      { name: "right-y", value: -1 },
    ]);
  });

  it("maps profile buttons and aliases onto an on-screen controller layout", () => {
    const commands = ["confirm", "cancel", "menu", "home", "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "L1", "R2", "SELECT", "START", "L3"];
    const profile = {
      simultaneous_buttons: true,
      buttons: [
        { name: "confirm", aliases: ["BUTTON_A", "SOUTH"] },
        { name: "cancel", aliases: ["BUTTON_B", "EAST"] },
        { name: "menu", aliases: ["BUTTON_X", "WEST"] },
        { name: "home", aliases: ["BUTTON_Y", "NORTH"] },
      ],
    };
    const slots = controllerSlots(profile, commands);
    expect(slots.face).toEqual({ south: "confirm", east: "cancel", west: "menu", north: "home" });
    expect(slots.pad.DPAD_UP).toBe("DPAD_UP");
    expect(slots.shoulders).toEqual({ l1: "L1", r1: undefined, l2: undefined, r2: "R2" });
    expect(slots.center).toEqual({ select: "SELECT", start: "START", home: undefined });
    expect(slots.sticks).toEqual({ l3: "L3", r3: undefined });
    expect(slots.extra).toEqual([]);
  });

  it("falls back to remote directional labels and extra controls when the profile is partial", () => {
    const slots = controllerSlots({ simultaneous_buttons: false }, ["DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_CENTER", "BACK", "MENU", "HOME", "CUSTOM"]);
    expect(slots.face).toEqual({ south: "DPAD_CENTER", east: "BACK", west: "MENU", north: "HOME" });
    expect(slots.extra).toEqual(["CUSTOM"]);
  });
});
