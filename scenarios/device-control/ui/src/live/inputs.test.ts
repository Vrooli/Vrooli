import { describe, expect, it } from "vitest";
import type { Surface } from "../api/surfaces";
import { keyCommand, logicalPoint, pointer, touch } from "./inputs";

const size = { width: 1920, height: 1080 };

it("sends a single ordinal per click and a single completed touch for a phone viewport", () => {
  const point = {x:40,y:120};
  const phone = {width:390,height:844};
  expect(pointer("click",point,size,"left",[],2)).toMatchObject({click_count:2});
  expect(pointer("up",point,size,"left",[],2)).not.toHaveProperty("click_count");
  expect(touch(point,point,phone,125,false)).toEqual({type:"touch",action:"tap",...point,expected_viewport_width:390,expected_viewport_height:844});
  expect(touch(point,point,phone,500,false)).toMatchObject({action:"long-press",duration_ms:500});
  expect(touch(point,point,phone,500,true)).toBeUndefined();
  expect(touch(point,{x:60,y:0},phone,270,true)).toMatchObject({action:"swipe",x2:60,y2:0,duration_ms:270});
});
const rect = { left: 40, top: 18, width: 480, height: 270 } as DOMRect;
const surface: Surface = {
  id: "id",
  kind: "device",
  name: "Fixture",
  availability: "ready",
  driver: "idle",
  capabilities: ["key", "text"],
};

describe("input coordinates and supported actions", () => {
  it("maps a scaled canvas to driver coordinates and clamps a captured pointer", () => {
    expect(logicalPoint(rect, size, 280, 153)).toEqual({ x: 960, y: 540 });
    expect(logicalPoint(rect, size, -5, 999)).toEqual({ x: 0, y: 1079 });
  });

  it("gates pointer effects on observed geometry while keeping button releases possible", () => {
    const point = { x: 450, y: 37 };
    expect(pointer("click", point, size)).toMatchObject({
      expected_viewport_width: 1920,
      expected_viewport_height: 1080,
    });
    expect(pointer("up", point, size)).not.toHaveProperty("expected_viewport_width");
  });

  it("keeps browser shortcuts separate from single desktop keys and Android commands", () => {
    expect(keyCommand(surface, "Enter")).toEqual({ type: "key", key: "KEYCODE_ENTER" });
    expect(keyCommand({ ...surface, kind: "tv" }, "Enter")).toEqual({ type: "key", key: "KEYCODE_DPAD_CENTER" });
    expect(keyCommand({ ...surface, kind: "desktop" }, " ")).toEqual({ type: "key", key: "Space" });
    expect(keyCommand({ ...surface, kind: "desktop" }, "q", ["Meta"])).toBeUndefined();
    expect(keyCommand({ ...surface, kind: "browser", capabilities: ["keyboard"] }, "r", ["Control"])).toEqual({
      type: "keyboard",
      key: "r",
      modifiers: ["Control"],
    });
    expect(keyCommand({ ...surface, capabilities: [] }, "Tab")).toBeUndefined();
  });
});
