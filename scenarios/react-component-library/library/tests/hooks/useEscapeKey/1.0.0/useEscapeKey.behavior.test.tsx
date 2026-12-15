import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { useEscapeKey } from "@vrooli/react-component-library/useEscapeKey/1";

function Harness({ active, onEscape }: { active: boolean; onEscape: () => void }) {
  useEscapeKey(active, onEscape);
  return <div>ready</div>;
}

describe("useEscapeKey", () => {
  it("calls back for Escape while active and ignores other keys", () => {
    const onEscape = vi.fn();
    render(<Harness active onEscape={onEscape} />);

    fireEvent.keyDown(window, { key: "Enter" });
    expect(onEscape).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onEscape).toHaveBeenCalledTimes(1);
  });

  it("does not listen while inactive", () => {
    const onEscape = vi.fn();
    render(<Harness active={false} onEscape={onEscape} />);

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onEscape).not.toHaveBeenCalled();
  });
});
