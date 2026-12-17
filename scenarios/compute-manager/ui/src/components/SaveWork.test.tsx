import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { renderWithProviders } from "../test-utils";
import { strings } from "../consts/strings";
import { SaveWork, transferMinutes } from "./SaveWork";

afterEach(cleanup);

it("rounds up decimal GB at measured Mbps", () => {
  expect(transferMinutes(3, 100)).toBe(4);
  expect(transferMinutes(3.01, 100)).toBe(5);
  expect(transferMinutes(3, 0)).toBeUndefined();
  expect(transferMinutes(-1, 200)).toBeUndefined();
});

it("warns when the transfer leaves less than five minutes for verification", () => {
  renderWithProviders(<SaveWork id="vm-1" due={Date.now() + 8 * 60_000} />);
  fireEvent.click(screen.getByText(strings.pages.instance.saveTitle));
  const size = screen.getByLabelText(strings.pages.instance.dataSize);
  const speed = screen.getByLabelText(strings.pages.instance.speed);
  fireEvent.change(size, { target: { value: "3" } });
  fireEvent.change(speed, { target: { value: "100" } });
  expect(screen.getByText(strings.pages.instance.tooLate)).toBeVisible();
  fireEvent.change(speed, { target: { value: "200" } });
  expect(screen.getByText(strings.pages.instance.startBy)).toBeVisible();
});

it("excludes unsafe identifiers from the CLI prompt", () => {
  renderWithProviders(<SaveWork id="vm-1; echo" due={Date.now() + 60_000} />);
  expect(screen.queryByText(strings.pages.instance.copyPlan)).toBeNull();
});
