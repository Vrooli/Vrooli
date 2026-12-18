import { fireEvent, screen } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { ApplicationSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { ScenarioApplicationWidget } from "./ScenarioApplicationWidget";

const target = {
  application: create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" }),
  url: "/apps/notes/proxy/",
  variant: "live" as const,
};

it("previews the exact Portal app proxy in an opaque-origin sandbox", () => {
  const { container } = renderWithProviders(<ScenarioApplicationWidget target={target} />);
  const frame = container.querySelector("iframe");
  expect(frame).toHaveAttribute("src", "/apps/notes/proxy/");
  expect(frame).toHaveAttribute("sandbox", "allow-scripts allow-forms");
});

it("keeps an owner-origin preview non-interactive with explicit viewer and direct-open selectors", () => {
  const targetWithOwnerURL = { ...target, url: "http://localhost:4301/" };
  const { container } = renderWithProviders(<ScenarioApplicationWidget target={targetWithOwnerURL} onExpand={vi.fn()} onOpen={vi.fn()} onPin={vi.fn()} />);
  const frame = container.querySelector("iframe");
  expect(frame).toHaveAttribute("src", "http://localhost:4301/");
  expect(frame).toHaveAttribute("aria-hidden", "true");
  expect(frame).toHaveAttribute("tabindex", "-1");
  expect(frame).toHaveAttribute("sandbox", "allow-scripts allow-forms allow-same-origin");
  expect(container.querySelector(`[data-testid="${selectors.chat.applicationExpand}"]`)).toBeInTheDocument();
  expect(container.querySelector(`[data-testid="${selectors.chat.applicationOpen}"]`)).toBeInTheDocument();
  expect(container.querySelector(`[data-testid="${selectors.chat.applicationPin}"]`)).toBeInTheDocument();
});

it("[REQ:OT-P0-007] retries the same validated owner preview without losing direct routes", () => {
  const onExpand = vi.fn();
  const onOpen = vi.fn();
  const { container } = renderWithProviders(<ScenarioApplicationWidget target={{ ...target, url: "http://localhost:4301/" }} onExpand={onExpand} onOpen={onOpen} />);
  const firstFrame = container.querySelector("iframe");
  expect(firstFrame).toHaveAttribute("src", "http://localhost:4301/");

  fireEvent.click(screen.getByTestId(selectors.chat.applicationRetry));

  const retriedFrame = container.querySelector("iframe");
  expect(retriedFrame).not.toBe(firstFrame);
  expect(retriedFrame).toHaveAttribute("src", "http://localhost:4301/");
  expect(screen.getByTestId(selectors.chat.applicationRetry)).toBeEnabled();
  expect(screen.getByTestId(selectors.chat.applicationExpand)).toBeEnabled();
  expect(screen.getByTestId(selectors.chat.applicationOpen)).toBeEnabled();
  expect(onExpand).not.toHaveBeenCalled();
  expect(onOpen).not.toHaveBeenCalled();
});

it("continues rejecting arbitrary same-origin documents", () => {
  const { container } = renderWithProviders(<ScenarioApplicationWidget target={{ ...target, url: "/settings/" }} />);
  expect(container.querySelector("iframe")).not.toBeInTheDocument();
  expect(screen.getByRole("status")).toHaveTextContent(strings.appLibrary.previewUnavailable);
});

it("does not offer an Open action for an unsafe route-state target", () => {
  const onOpen = vi.fn();
  const { container } = renderWithProviders(<ScenarioApplicationWidget target={{ ...target, url: "javascript:alert(1)" }} onOpen={onOpen} />);
  const open = screen.getByRole("button", { name: strings.appLibrary.widgetOpen });
  expect(open).toBeDisabled();
  expect(container.querySelector("iframe")).not.toBeInTheDocument();
  expect(onOpen).not.toHaveBeenCalled();
});

it("clears an unavailable preview when the selected scenario changes", () => {
  const { container, rerender } = renderWithProviders(<ScenarioApplicationWidget target={{ ...target, url: "/settings/" }} />);
  expect(screen.getByRole("status")).toHaveTextContent(strings.appLibrary.previewUnavailable);

  rerender(<ScenarioApplicationWidget target={{
    application: create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" }),
    url: "/apps/calendar/proxy/",
  }} />);
  expect(container.querySelector("iframe")).toHaveAttribute("src", "/apps/calendar/proxy/");
  expect(screen.getByRole("status")).toHaveTextContent(strings.appLibrary.previewResolving);
});
