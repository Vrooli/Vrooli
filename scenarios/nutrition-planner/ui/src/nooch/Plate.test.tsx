import { act, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Plate } from "./Plate";

afterEach(() => vi.unstubAllGlobals());

it("reserves a lazy plate without building its SVG until it approaches the viewport", () => {
  const observe = vi.fn();
  const unobserve = vi.fn();
  let enter: (() => void) | undefined;
  vi.stubGlobal("IntersectionObserver", class Observer {
    unobserve = unobserve;
    constructor(private callback: (entries: { target: Element; isIntersecting: boolean }[], source: Observer) => void) {}
    observe(target: Element) {
      observe(target);
      enter = () => this.callback([{ target, isIntersecting: true }], this);
    }
  });
  const { container } = render(<Plate lazy seed="apple" size={104} />);
  const plate = container.querySelector(".art");
  expect(observe).toHaveBeenCalledWith(plate);
  expect(plate).toHaveStyle("--s: 104px");
  expect(container.querySelector("svg")).toBeNull();
  act(() => enter?.());
  expect(container.querySelector("svg")).toBeInTheDocument();
  expect(unobserve).toHaveBeenCalledWith(plate);
});
