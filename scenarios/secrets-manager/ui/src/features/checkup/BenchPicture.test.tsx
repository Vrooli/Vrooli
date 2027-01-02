import {renderWithProviders} from "../../test-utils";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Bench } from "./bench";
import { BenchPicture } from "./BenchPicture";

const BENCH: Bench = {
  doors: [
    { id: "a", name: "Notion", flaw: "shares-a-password" },
    { id: "c", name: "Bank", flaw: "old-password" }
  ],
  toPutRight: 2
};

afterEach(cleanup);

describe("the workbench", () => {
  // [REQ:SEC-PICTURE-003]
  it("shows a door for each login to put right, with its flaw", () => {
    renderWithProviders(<BenchPicture bench={BENCH} />);
    expect(screen.getByTestId("bench-door-a")).toHaveTextContent("Notion");
    expect(screen.getByTestId("bench-flaw-a")).toHaveTextContent("shares a password");
    expect(screen.getByTestId("bench-flaw-c")).toHaveTextContent("old password");
    expect(screen.getByTestId("bench")).toHaveTextContent("2 doors to put right");
  });

  // [REQ:SEC-PICTURE-003]
  it("opens the login when a door is pressed", () => {
    const opened: string[] = [];
    renderWithProviders(<BenchPicture bench={BENCH} onOpenItem={(id) => opened.push(id)} />);
    fireEvent.click(screen.getByText("Notion"));
    expect(opened).toEqual(["a"]);
  });

  // [REQ:SEC-PICTURE-003]
  it("draws nothing when the bench is bare", () => {
    const { container } = renderWithProviders(<BenchPicture bench={{ doors: [], toPutRight: 0 }} />);
    expect(container).toBeEmptyDOMElement();
  });
});
