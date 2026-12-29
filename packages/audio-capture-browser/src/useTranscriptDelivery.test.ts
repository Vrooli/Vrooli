import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useTranscriptDelivery } from "./useTranscriptDelivery";

afterEach(() => document.body.replaceChildren());

function fixture() {
  const field = document.body.appendChild(document.createElement("textarea"));
  const other = document.body.appendChild(document.createElement("textarea"));
  let active = field;
  let writes = 0;
  const view = renderHook(({ scope }) => useTranscriptDelivery({
    field: () => active,
    read: () => active.value,
    write: (value) => {
      writes++;
      active.value = value;
    },
    scope,
  }), { initialProps: { scope: "one" } });
  return { ...view, field, other, writes: () => writes, replace() { active = other; } };
}

it("uses the initial selection, survives an ACK lost after writing and undoes just the owned edit", () => {
  const field = document.body.appendChild(document.createElement("textarea"));
  field.value = "Ship red boxes.";
  field.setSelectionRange(5, 8, "backward");
  const write = vi.fn((value: string) => { field.value = value; throw Error("ack lost"); });
  const { result } = renderHook(() => useTranscriptDelivery({ field: () => field, read: () => field.value, write }));
  act(() => result.current.start());
  act(() => result.current.setPartial("blew"));
  expect(field.value).toBe("Ship red boxes.");
  field.setSelectionRange(0, 0);
  act(() => {
    result.current.finish("blue");
    result.current.finish("blue");
  });
  expect(write).toHaveBeenCalledTimes(1);
  expect(field.value).toBe("Ship blue boxes.");
  expect(result.current.canUndo).toBe(true);
  expect(result.current.recovery).toBeUndefined();
  act(() => result.current.undo());
  expect(result.current.recovery).toBeUndefined();
  expect(field.value).toBe("Ship red boxes.");
  expect([field.selectionStart, field.selectionEnd, field.selectionDirection]).toEqual([5, 8, "backward"]);
});

it("never retries an undo whose write cannot be confirmed", () => {
  const field = document.body.appendChild(document.createElement("textarea"));
  const write = vi.fn((value: string) => { field.value = value; });
  const { result } = renderHook(() => useTranscriptDelivery({ field: () => field, read: () => field.value, write }));
  act(() => { result.current.start(); result.current.finish("Wait."); });
  write.mockImplementation(() => { throw Error("disconnected"); });
  act(() => { result.current.undo(); result.current.undo(); });
  expect(write).toHaveBeenCalledTimes(2);
  expect(field.value).toBe("Wait.");
  expect(result.current.recovery).toEqual({ text: "Wait.", uncertain: true });
  expect(result.current.canUndo).toBe(false);
});

it("retains an unconfirmed result without allowing a repeated callback to write again", () => {
  const field = document.body.appendChild(document.createElement("textarea"));
  const write = vi.fn();
  const { result } = renderHook(() => useTranscriptDelivery({ field: () => field, read: () => field.value, write }));
  act(() => { result.current.start(); result.current.finish("Wait."); });
  act(() => { result.current.finish("Wait."); result.current.undo(); });
  expect(write).toHaveBeenCalledTimes(1);
  expect(result.current.recovery).toEqual({ text: "Wait.", uncertain: true });
  expect(result.current.canUndo).toBe(false);
});

it.each(["focus", "replacement", "hidden", "disabled", "readonly", "detached", "edit-undone", "too-long", "surrogate"])(
  "withholds a conflicted edit on %s without discarding the transcript", fault => {
    const { field, other, replace, result, writes } = fixture();
    field.value = "🙂";
    if (fault === "surrogate") field.setSelectionRange(1, 1);
    act(() => result.current.start());
    act(() => {
      switch (fault) {
        case "focus": other.focus(); field.focus(); break;
        case "replacement": replace(); break;
        case "hidden": field.hidden = true; break;
        case "disabled": field.disabled = true; break;
        case "readonly": field.readOnly = true; break;
        case "detached": field.remove(); break;
        case "edit-undone": field.dispatchEvent(new InputEvent("input")); break;
        case "too-long": field.maxLength = 3; break;
      }
      result.current.finish("Wait.");
    });
    expect(writes()).toBe(0);
    expect(result.current.recovery).toEqual({ text: "Wait.", uncertain: false });
  },
);

it("does not carry draft authority or recoveries across identities", () => {
  const { field, result, rerender, writes } = fixture();
  act(() => result.current.start());
  rerender({ scope: "two" });
  act(() => { result.current.finish("old text"); result.current.undo(); });
  expect(result.current.recovery).toBeUndefined();
  expect(field.value).toBe("");
  expect(writes()).toBe(0);
});

it("replays 1,000 seeded preview, edit, cancellation, duplicate-final and undo traces", () => {
  const { result, field, writes } = fixture();
  let state = 61228;
  const next = () => (state = (Math.imul(1664525, state) + 1013904223) >>> 0);
  let count = 0;
  for (let i = 0; i < 1000; i++) {
    const mask = next() >>> 16;
    const edit = mask & 1, cancel = mask & 2, undo = mask & 4, subsequent = mask & 8;
    const delivered = !edit && !cancel;
    field.value = "Keep.";
    act(() => {
      field.dispatchEvent(new InputEvent("input"));
      result.current.start();
      for (let j = 0; j < (mask >>> 12); j++) result.current.setPartial("unconfirmed");
      if (cancel) result.current.endTurn();
      if (edit) field.value = "New draft.";
      result.current.finish("Wait.");
      result.current.finish("duplicate");
    });
    if (delivered) count++;
    act(() => {
      if (subsequent) {
        field.value = "Later edit.";
        field.dispatchEvent(new InputEvent("input"));
      }
      if (undo) { result.current.undo(); result.current.undo(); }
    });
    if (delivered && undo && !subsequent) count++;
    expect(writes(), "trace " + i).toBe(count);
    expect(field.value, "trace " + i).toBe(subsequent ? "Later edit." : edit ? "New draft." :
      delivered && !undo ? "Keep. Wait." : "Keep.");
  }
  expect(count).toBeGreaterThan(200);
});
