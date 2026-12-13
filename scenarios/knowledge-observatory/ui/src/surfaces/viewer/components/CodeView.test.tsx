import { describe, expect, it } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import { selectors } from "../../../consts/selectors";
import { renderWithProviders } from "../../../test-utils";
import { CodeView } from "./CodeView";

describe("CodeView", () => {
  it("highlights code using the file language and keeps line numbers aligned", async () => {
    renderWithProviders(
      <CodeView
        content={'const answer = "ready";\nreturn answer;'}
        path="src/status.ts"
        isLoading={false}
        hasError={false}
        errorMessage=""
      />,
    );

    const codeView = screen.getByTestId(selectors.viewer.codeView);
    await waitFor(() =>
      expect(codeView.querySelector(".hljs-keyword")).toHaveTextContent("const"),
    );

    const lines = within(codeView).getAllByText(/./, { selector: ".ko-code-line-number" });
    expect(lines.map((line) => line.textContent)).toEqual(["1", "2"]);
    expect(codeView.querySelectorAll(".ko-code-line")).toHaveLength(2);
    expect(codeView).toHaveTextContent('const answer = "ready";');
    expect(codeView).toHaveTextContent("return answer;");
  });

  it("renders a blank numbered line when the source ends with a newline", async () => {
    renderWithProviders(
      <CodeView
        content={"first line\n"}
        path="README.unknown"
        isLoading={false}
        hasError={false}
        errorMessage=""
      />,
    );

    const codeView = screen.getByTestId(selectors.viewer.codeView);
    await waitFor(() => expect(codeView.querySelectorAll(".ko-code-line")).toHaveLength(2));
    const lineNumbers = within(codeView).getAllByText(/./, {
      selector: ".ko-code-line-number",
    });
    expect(lineNumbers.map((line) => line.textContent)).toEqual(["1", "2"]);
    expect(codeView.querySelectorAll(".ko-code-line-content")[1]?.innerHTML).toBe("&nbsp;");
  });

  it("shows the loading state before content or errors", () => {
    renderWithProviders(
      <CodeView
        isLoading
        hasError
        errorMessage="A previous request failed"
      />,
    );

    expect(screen.getByText("Loading document...")).toBeInTheDocument();
    expect(screen.queryByText("A previous request failed")).not.toBeInTheDocument();
    expect(screen.queryByTestId(selectors.viewer.codeView)).not.toBeInTheDocument();
  });

  it("shows the supplied error message", () => {
    renderWithProviders(
      <CodeView
        path="src/status.ts"
        isLoading={false}
        hasError
        errorMessage="Could not read this file"
      />,
    );

    expect(screen.getByText("Could not read this file")).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.viewer.codeView)).not.toBeInTheDocument();
  });

  it("prompts for a document when content is missing", () => {
    renderWithProviders(
      <CodeView
        isLoading={false}
        hasError={false}
        errorMessage=""
      />,
    );

    expect(screen.getByText("Select a document to view its contents.")).toBeInTheDocument();
  });
});
