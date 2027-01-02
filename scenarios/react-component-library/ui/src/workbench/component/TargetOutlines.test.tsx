import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TargetOutlines } from "./TargetOutlines";

describe("TargetOutlines", () => {
  it("draws nothing when the harness reported no undersized target", () => {
    render(<TargetOutlines boxes={[]} />);
    expect(screen.queryByTestId("target-outlines")).not.toBeInTheDocument();
  });

  it("places each box relative to the subject's corner inside the parent", () => {
    render(
      <TargetOutlines
        boxes={[
          { x: 4, y: 6, width: 30, height: 28 },
          { x: 0, y: 0, width: 0.2, height: 0.2 },
        ]}
        origin={{ x: 10, y: 20 }}
      />,
    );
    const marks = screen.getByTestId("target-outlines").querySelectorAll<HTMLElement>(".ic-mark");
    expect(marks).toHaveLength(2);
    expect((marks[0] as HTMLElement).style.left).toBe("14px");
    expect((marks[0] as HTMLElement).style.top).toBe("26px");
    expect((marks[0] as HTMLElement).style.width).toBe("30px");
    expect((marks[0] as HTMLElement).style.height).toBe("28px");
    // Never collapses to nothing: a sub-pixel box is still outlined.
    expect((marks[1] as HTMLElement).style.width).toBe("1px");
    expect((marks[1] as HTMLElement).style.height).toBe("1px");
  });
});
