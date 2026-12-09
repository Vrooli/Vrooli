import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { renderWithProviders as render } from "../../test-utils";
import type { SnippetDTO } from "../../api/snippets";
import { SnippetVariableSheet } from "./SnippetVariableSheet";

const snippet: SnippetDTO = { id: "s", name: "Probe", body: "Check {{scenario}} with {{owner}}", color: "", pinned: false, use_count: 0, last_used_at: "", sort_order: 0, created_at: "", updated_at: "" };

describe("SnippetVariableSheet", () => {
  it("shows unresolved tokens verbatim in the live preview", () => {
    render(<SnippetVariableSheet open snippet={snippet} autoValues={{}} onClose={vi.fn()} onInsert={vi.fn()} />);
    expect(screen.getByTestId("snippet-variable-preview")).toHaveTextContent("Check {{scenario}} with {{owner}}");
    expect(screen.getAllByRole("textbox")).toHaveLength(2);
  });

  it("shows an example as a hint and inserts the operator's multiline value", () => {
    const onInsert = vi.fn();
    const brief = { ...snippet, body: "<brief>\n{{brief|Get the job runner production ready.}}\n</brief>" };
    render(<SnippetVariableSheet open snippet={brief} autoValues={{}} onClose={vi.fn()} onInsert={onInsert} />);
    const input = screen.getByPlaceholderText("Get the job runner production ready.");
    expect(input).toHaveValue("");
    expect(screen.getByTestId("snippet-variable-preview")).toHaveTextContent("{{brief}}");
    expect(screen.getByTestId("snippet-variable-preview")).not.toHaveTextContent("Get the job runner production ready.");
    fireEvent.change(input, { target: { value: "Improve retries.\nUse fake workers." } });
    fireEvent.click(screen.getByTestId("snippet-variable-insert"));
    expect(onInsert).toHaveBeenCalledWith("<brief>\nImprove retries.\nUse fake workers.\n</brief>");
  });

  it("renders an auto-resolved name read-only with no matching input", () => {
    render(<SnippetVariableSheet open snippet={snippet} autoValues={{ scenario: "web-console" }} onClose={vi.fn()} onInsert={vi.fn()} />);
    expect(screen.getByTestId("snippet-variable-readonly-scenario")).toHaveTextContent("web-console");
    expect(screen.queryByTestId("snippet-variable-input-scenario")).toBeNull();
    expect(screen.getByTestId("snippet-variable-input-owner")).toBeTruthy();
  });
});
