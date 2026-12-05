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
    expect(marks[0]).toHaveStyle({ left: "14px", top: "26px", width: "30px", height: "28px" });
    // Never collapses to nothing: a sub-pixel box is still outlined.
    expect(marks[1]).toHaveStyle({ width: "1px", height: "1px" });
  });
});
