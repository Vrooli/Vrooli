import { createRef, useState } from "react";
import { fireEvent } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import type { Surface } from "../api/surfaces";
import type { Viewer } from "./useViewer";
import type { Control } from "./useControl";
import { Display } from "./Display";

it("keeps a shared Chrome click through a state refresh and sends shifted text", () => {
  const surface: Surface = {
    id: "tab", kind: "browser", name: "Tab", availability: "ready", driver: "human",
    capabilities: ["pointer", "atomic-pointer", "keyboard", "frame-revision"],
  };
  const canvas = createRef<HTMLCanvasElement>();
  const viewer = {
    observable: true, canvas, mark: vi.fn(), painted: { current: { revision: "doc" } },
    view: { mode: "frame", size: { width: 100, height: 100 } },
  } as unknown as Viewer;
  const display = (send: Control["send"]) => <Display surface={surface} viewer={viewer}
    control={{ send, enabled: true, mine: true, routes: {} } as Control}
    description="Browser" activity={createRef()} />;
  const first = vi.fn();
  const latest = vi.fn();
  function Refresh() {
    const [fresh, setFresh] = useState(false);
    return <div onPointerDown={() => setFresh(true)}>{display(fresh ? latest : first)}</div>;
  }
  renderWithProviders(<Refresh />);
  const el = canvas.current!;
  el.setPointerCapture = vi.fn();
  vi.spyOn(el, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 100));
  const contact = { pointerType: "mouse", pointerId: 2, isPrimary: true, button: 0, clientX: 30, clientY: 20 };
  for (const type of ["pointerdown", "pointerup"]) {
    fireEvent(el, Object.assign(new MouseEvent(type, { bubbles: true, ...contact }), {
      pointerType: "mouse", pointerId: 2, isPrimary: true,
    }));
  }
  fireEvent.keyDown(el, { key: "!", shiftKey: true });
  expect(first).not.toHaveBeenCalled();
  expect(latest.mock.calls.map(([input]) => input)).toEqual([
    expect.objectContaining({ type: "pointer", action: "click", x: 30, y: 20 }),
    { type: "keyboard", text: "!" },
  ]);
});
