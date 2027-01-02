import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { RecallResponseSchema } from "@vrooli/proto-types/vrooli-memory/v1/recall/recall_pb";

import { recallMemory } from "../../api/recall";
import { selectors } from "../../consts/selectors";
import { expectNoA11yViolations, renderWithProviders } from "../../test-utils";
import { ThemeProvider } from "../../theme/ThemeProvider";
import { RecallPanel } from "./RecallPanel";

vi.mock("../../api/recall", () => ({ recallMemory: vi.fn() }));

describe("[REQ:VMEM-P1-003] [REQ:VMEM-P1-006] RecallPanel", () => {
  afterEach(() => { cleanup(); vi.clearAllMocks(); });

  it("searches, labels a summary, and renders accessibly in light and dark themes", async () => {
    vi.mocked(recallMemory).mockResolvedValueOnce(create(RecallResponseSchema, {
      hits: [{ nodeId: "summary", entryId: "entry", facetId: "episode", text: "Compressed memory", score: 0.9, depth: 1, summary: true, span: 3 }],
      degradations: [{ reason: "semantic_unavailable", leg: "semantic", detail: "Lexical results only." }],
    }));
    const user = userEvent.setup();
    const ready = renderWithProviders(<RecallPanel />);
    await user.type(screen.getByRole("textbox"), "shared memory");
    await user.click(screen.getByRole("button"));
    await screen.findByTestId(selectors.recall.list);
    expect(screen.getByRole("status")).toHaveTextContent("Lexical results only.");
    expect(recallMemory).toHaveBeenCalledWith("shared memory", 10);
    await expectNoA11yViolations(ready.container);
    ready.unmount();

    vi.mocked(recallMemory).mockResolvedValueOnce(create(RecallResponseSchema));
    const empty = renderWithProviders(<RecallPanel />, {
      extraProviders: (children) => <ThemeProvider initialChoice="dark">{children}</ThemeProvider>,
    });
    await user.type(screen.getByRole("textbox"), "missing");
    await user.click(screen.getByRole("button"));
    await screen.findByTestId(selectors.recall.empty);
    await expectNoA11yViolations(empty.container);

    empty.unmount();
    vi.mocked(recallMemory).mockRejectedValueOnce(new Error("recall unavailable"));
    renderWithProviders(<RecallPanel />);
    await user.type(screen.getByRole("textbox"), "failure");
    await user.click(screen.getByRole("button"));
    await waitFor(() => expect(screen.getByTestId(selectors.recall.error)).toBeInTheDocument());
  });

  it("hides previously returned evidence when the same search is refused", async () => {
    vi.mocked(recallMemory).mockResolvedValueOnce(create(RecallResponseSchema, { hits: [{ nodeId: "old", text: "Watched evidence" }] }));
    vi.mocked(recallMemory).mockRejectedValueOnce(new Error("Access revoked"));
    const user = userEvent.setup();
    renderWithProviders(<RecallPanel />);
    await user.type(screen.getByRole("textbox"), "watched");
    await user.click(screen.getByRole("button"));
    expect(await screen.findByTestId(selectors.recall.list)).toHaveTextContent("Watched evidence");
    await user.click(screen.getByRole("button"));
    expect(await screen.findByTestId(selectors.recall.error)).toHaveTextContent("Access revoked");
    expect(screen.queryByTestId(selectors.recall.list)).not.toBeInTheDocument();
  });
});
