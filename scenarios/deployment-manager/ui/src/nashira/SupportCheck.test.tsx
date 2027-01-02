import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { Message, type Question } from "./Message";
import { Wishes } from "./Wishes";
import { request } from "./shops";

vi.mock("./shops", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
const item: Question = {
  app: "a",
  shop: "Your Website",
  kind: "Request",
  id: 1,
  key: "ref",
  revision: 1,
  body: "Help",
  draft: "Checking",
  answered: false,
  due: "",
};
const walk = {
  walk_id: "w1",
  version: "1",
  digest: "d",
  platform: "linux",
  shop: "website",
  step: "opens",
  state: "failed" as const,
};

it("loads matching checks on demand and saves only the chosen ID", async () => {
  vi.mocked(request).mockResolvedValue({ walks: [walk] });
  renderWithProviders(<Message item={item} name="Test" />);
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByLabelText("Reply options"));
  await screen.findByRole("option", { name: /Opening the app · Linux/ });
  expect(request).toHaveBeenCalledWith(
    "business/people/repairs?app=a&shop=Your+Website",
  );
  fireEvent.change(screen.getByLabelText("Failed shopper check"), {
    target: { value: "w1" },
  });
  fireEvent.click(screen.getByText("Save draft"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "business/people",
      { ...item, link_walk_id: "w1" },
      "PUT",
    ),
  );
});
it("preserves older links until explicitly cleared and strips server evidence", async () => {
  vi.mocked(request).mockResolvedValue({ walks: [] });
  renderWithProviders(
    <Message
      item={{ ...item, repair_walk_id: "w1", repair: walk }}
      name="Test"
    />,
  );
  fireEvent.click(screen.getByLabelText("Reply options"));
  expect(screen.getByLabelText("Failed shopper check")).toHaveValue("w1");
  expect(screen.getByText("Save draft")).toBeDisabled();
  fireEvent.change(screen.getByRole("textbox", { name: /Your answer/ }), {
    target: { value: "Updated" },
  });
  fireEvent.click(screen.getByText("Save draft"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "business/people",
      { ...item, draft: "Updated" },
      "PUT",
    ),
  );
  fireEvent.change(screen.getByLabelText("Failed shopper check"), {
    target: { value: "" },
  });
  await waitFor(() => expect(screen.getByText("Save draft")).toBeEnabled());
  fireEvent.click(screen.getByText("Save draft"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "business/people",
      { ...item, draft: "Updated", link_walk_id: "" },
      "PUT",
    ),
  );
});
it("shows later evidence after answering and ranks recurring failures independently of bar scale", () => {
  const failed = { ...item, repair: walk, wish: "Open" };
  const passed = {
    ...item,
    answered: true,
    repair: { ...walk, state: "passed" as const, latest_version: "2" },
    wish: "Share",
  };
  const { container } = renderWithProviders(
    <>
      <Message item={passed} name="Test" />
      <Wishes
        names={new Map()}
        items={[passed, passed, passed, passed, failed, failed]}
      />
    </>,
  );
  expect(screen.getByText("Passed on 2")).toBeVisible();
  expect(request).not.toHaveBeenCalled();
  expect(screen.getByText(/2 still failing/)).toBeVisible();
  expect(screen.getByText(/4 since passed/)).toBeVisible();
  expect(container.querySelector(".asks b")).toHaveTextContent("Open");
  expect(container.querySelector(".asks u")).toHaveStyle({ width: "50%" });
});

it("keeps a missing link visible without counting a pass", () => {
  const missing = { ...item, answered: true, repair_walk_id: "missing-walk", wish: "Launch" };
  renderWithProviders(
    <>
      <Message item={missing} name="Test" />
      <Wishes names={new Map()} items={[missing]} />
    </>,
  );
  fireEvent.click(screen.getByText("Linked check unavailable"));
  expect(screen.getByText("missing-walk")).toBeVisible();
  expect(screen.getByText(/1 without a comparable result/)).toBeVisible();
  expect(screen.queryByText(/since passed/)).toBeNull();
});
