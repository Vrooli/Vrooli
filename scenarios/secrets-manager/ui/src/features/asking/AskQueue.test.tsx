import { renderWithProviders } from "../../test-utils";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AskQueue } from "./AskQueue";
import { askPlaces, describeHowLong, describeWait } from "./askWords";
import type { AccessRequest } from "../../lib/passwordManagerApi";

function ask(overrides: Partial<AccessRequest> = {}): AccessRequest {
  return {
    id: "request-1",
    grant_id: "",
    item_id: "item-1",
    operation: "use",
    request_digest: "digest-1",
    status: "pending",
    requested_by: "agent-echo",
    created_at: "2026-12-24T20:00:00Z",
    expires_at: "2026-12-25T08:00:00Z",
    ...overrides,
  };
}

afterEach(() => cleanup());

describe("the plain picture of an ask", () => {
  // [REQ:SEC-NOTICE-001]
  it("keeps the selected job first and warns when only unrelated requests remain", () => {
    const urgent = ask({ id: "soon", request_digest: "soon", expires_at: "2026-12-24T21:00:00Z" });
    const props = {
      selectedId: "request-1", names: new Map<string, string>(), pendingId: null,
      now: new Date("2026-12-24T20:05:00Z"), onDecide: vi.fn(),
    };
    const view = renderWithProviders(<AskQueue {...props} requests={[urgent, ask()]} />);
    expect(screen.getAllByRole("article")[0]).toBe(screen.getByTestId("ask-request-1"));
    view.rerender(<AskQueue {...props} requests={[urgent]} />);
    expect(screen.getByText(/That request is no longer waiting/)).toBeVisible();
    expect(screen.getByTestId("ask-soon")).not.toHaveFocus();
    expect(props.onDecide).not.toHaveBeenCalled();
  });

  // [REQ:SEC-ASK-UI-001]
  it("reads a job with several places and never leaks a forbidden word", () => {
    const names = new Map([
      ["item-1", "GitHub"],
      ["item-2", "Stripe"],
    ]);
    renderWithProviders(
      <AskQueue
        requests={[
          ask({
            reason: "finish the release",
            places: [
              { item_id: "item-1", operation: "use" },
              { item_id: "item-2", operation: "reveal" },
            ],
          }),
        ]}
        names={names}
        now={new Date("2026-12-24T20:12:00Z")}
        pendingId={null}
        onDecide={() => {}}
      />,
    );
    expect(screen.getByText("agent-echo is asking")).toBeInTheDocument();
    expect(screen.getByText("2 places")).toBeInTheDocument();
    expect(screen.getByText("GitHub")).toBeInTheDocument();
    expect(screen.getByText("Stripe")).toBeInTheDocument();
    expect(screen.getByText("finish the release")).toBeInTheDocument();
    expect(screen.getByText("waiting 12m")).toBeInTheDocument();
    expect(
      screen.getByText("Once signed in, agent-echo may be able to do anything you can there."),
    ).toBeInTheDocument();
    // The design keeps these words off the screen.
    for (const banned of ["vault", "secret", "credential", "grant", "scope", "token", "policy"]) {
      expect(screen.queryByText(new RegExp(banned, "i"))).not.toBeInTheDocument();
    }
  });

  // [REQ:SEC-ASK-UI-001]
  it("tells yes and no in the design's words", () => {
    const onDecide = vi.fn();
    renderWithProviders(
      <AskQueue requests={[ask()]} names={new Map()} now={new Date()} pendingId={null} onDecide={onDecide} />,
    );
    expect(screen.getByText("a login")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Let in" }));
    expect(onDecide).toHaveBeenCalledWith(expect.objectContaining({ id: "request-1" }), "approve", "job");
    fireEvent.click(screen.getByRole("button", { name: "Keep out" }));
    expect(onDecide).toHaveBeenCalledWith(expect.objectContaining({ id: "request-1" }), "deny");
  });

  // [REQ:SEC-ASK-UI-001]
  it("disables both answers while one is being recorded", () => {
    renderWithProviders(
      <AskQueue
        requests={[ask()]}
        names={new Map()}
        now={new Date()}
        pendingId="request-1"
        onDecide={() => {}}
      />,
    );
    expect(screen.getByRole("button", { name: "Let in" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Keep out" })).toBeDisabled();
  });

  // [REQ:SEC-ASK-UI-001]
  it("says so plainly when nobody is waiting", () => {
    renderWithProviders(
      <AskQueue
        requests={[ask({ status: "approved" })]}
        names={new Map()}
        now={new Date()}
        pendingId={null}
        onDecide={() => {}}
      />,
    );
    expect(
      screen.getByText("Nobody is waiting. An agent that needs a login will appear here."),
    ).toBeInTheDocument();
  });
});

describe("ask helpers", () => {
  // [REQ:SEC-ASK-UI-001]
  it("falls back to one place when an older ask has no list", () => {
    expect(askPlaces(ask())).toEqual([{ itemId: "item-1", operation: "use" }]);
  });

  // [REQ:SEC-ASK-UI-001]
  it("says Always ends after 30 quiet days, and the rest is this job", () => {
    expect(describeHowLong(ask({ rolling: true }))).toContain("30 quiet days");
    expect(describeHowLong(ask())).toContain("This job");
  });

  // [REQ:SEC-ASK-UI-001]
  it("describes the wait in minutes, hours, then days", () => {
    const created = "2026-12-24T20:00:00Z";
    expect(describeWait(created, new Date("2026-12-24T20:00:20Z"))).toBe("just now");
    expect(describeWait(created, new Date("2026-12-24T20:45:00Z"))).toBe("waiting 45m");
    expect(describeWait(created, new Date("2026-12-24T23:00:00Z"))).toBe("waiting 3h");
    expect(describeWait(created, new Date("2026-12-26T20:00:00Z"))).toBe("waiting 2d");
  });
});

// [REQ:SEC-ASK-UI-001]
it("shows the old limit, restricts duration choices and sends the selected duration", () => {
  const onDecide = vi.fn();
  renderWithProviders(
    <AskQueue
      requests={[
        ask({ id: "previous", item_id: "before", status: "approved" }),
        ask({ grant_id: "", replaces_id: "previous", always_allowed: true }),
      ]}
      names={new Map([["before", "Earlier place"]])}
      now={new Date()}
      pendingId={null}
      onDecide={onDecide}
    />,
  );
  expect(screen.getByText(/Earlier place/).tagName).toBe("S");
  fireEvent.click(screen.getByRole("button", { name: "Always" }));
  fireEvent.click(screen.getByRole("button", { name: "Let in" }));
  expect(onDecide).toHaveBeenCalledWith(expect.objectContaining({ id: "request-1" }), "approve", "always");
});
// [REQ:SEC-ASK-UI-001]
it("cannot broaden a bounded request", () => {
  renderWithProviders(
    <AskQueue
      requests={[ask({ grant_id: "bounded" })]}
      names={new Map()}
      now={new Date()}
      pendingId={null}
      onDecide={() => undefined}
    />,
  );
  expect(screen.queryByRole("button", { name: "Always" })).toBeNull();
  expect(screen.queryByRole("button", { name: "One visit" })).toBeNull();
});

// [REQ:SEC-ASK-UI-001]
it.each(["money", "hands", "odd"])("acknowledges %s without offering access", (kind) => {
  renderWithProviders(
    <AskQueue
      requests={[ask({ kind, item_id: "", places: [] })]}
      names={new Map()}
      now={new Date()}
      pendingId={null}
      onDecide={() => undefined}
    />,
  );
  expect(screen.getByText(/No access or money/)).toBeInTheDocument();
  expect(screen.queryByText("Let in")).toBeNull();
  expect(screen.queryByText("This job")).toBeNull();
  expect(screen.queryByText("a login")).toBeNull();
});
// [REQ:SEC-ASK-UI-001]
it("collects a password only for a missing login and clears it on submission", () => {
  const onDecide = vi.fn();
  renderWithProviders(
    <AskQueue
      requests={[
        ask({ kind: "missing_login", origin: "https://mail.example.test", username: "robin", item_id: "" }),
      ]}
      names={new Map()}
      now={new Date()}
      pendingId={null}
      onDecide={onDecide}
    />,
  );
  const save = screen.getByText("Save and let in");
  expect(save.closest("button")).toBeDisabled();
  const field = screen.getByLabelText("Existing password");
  fireEvent.change(field, { target: { value: "invented" } });
  fireEvent.click(save);
  expect(onDecide).toHaveBeenCalledWith(
    expect.objectContaining({ username: "robin" }),
    "approve",
    "job",
    "invented",
  );
  expect(field).toHaveValue("");
});
// [REQ:SEC-ASK-UI-001]
it("requires a new review and sends the retained positions in order", () => {
  const onNarrow = vi.fn(),
    onDecide = vi.fn();
  const job = ask({
    places: ["A", "B", "C"].map((id) => ({ item_id: id, operation: "use" })),
    sensitive_action: "change_password",
    always_allowed: true,
  });
  renderWithProviders(
    <AskQueue
      requests={[job]}
      names={new Map()}
      now={new Date()}
      pendingId={null}
      onNarrow={onNarrow}
      onDecide={onDecide}
    />,
  );
  expect(screen.queryByText("Always")).toBeNull();
  const buttons = screen.getAllByText("Leave out");
  const second = buttons[1];
  if (!second) throw new Error("Missing second place");
  fireEvent.click(second);
  expect(screen.queryByText("Let in")).toBeNull();
  fireEvent.click(screen.getByText("Left out · Undo"));
  expect(screen.getByText("Let in")).toBeVisible();
  fireEvent.click(screen.getAllByText("Leave out").find((b) => b === second) ?? second);
  fireEvent.click(screen.getByText("Review smaller job"));
  expect(onNarrow).toHaveBeenCalledWith(job, [0, 2]);
  expect(onDecide).not.toHaveBeenCalled();
});

it("announces the selected request and describes both decisions with its current duration", () => {
  const job = ask({ displayName: "Echo", reason: "Write notes" });
  renderWithProviders(
    <AskQueue
      requests={[job]}
      names={new Map([["item-1", "Notion"]])}
      now={new Date()}
      pendingId={null}
      onDecide={vi.fn()}
    />,
  );
  const selected = screen.getByTestId("ask-request-1");
  expect(selected).toHaveFocus();
  expect(selected).toHaveAccessibleDescription(/Echo needs Notion.*Write notes.*This job/);
  fireEvent.click(screen.getByRole("button", { name: "One visit" }));
  for (const name of ["Let in", "Keep out"]) {
    expect(screen.getByRole("button", { name })).toHaveAccessibleDescription(/Echo needs Notion.*One visit/);
  }
});
