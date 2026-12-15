import { describe, expect, it } from "vitest";
import { displayDocument, readDocument, recipientText } from "./visual";

describe("visual editing", () => {
  it("round trips the same source as the Word and PDF layout", () => {
    const root = document.createElement("div");
    const source =
      "Taylor\n[Portfolio](https://example.org)\t[Contact](mailto:lee@example.org)\n\n# Work\n• ***Designed*** checkout\n• **Tested** *mobile*\n\nNext\n";
    displayDocument(root, source);
    expect(root.querySelectorAll("ul li")).toHaveLength(2);
    expect(root.querySelector("strong em")?.textContent).toBe("Designed");
    expect(root.querySelector("h2")?.textContent).toBe("Work");
    expect(readDocument(root)).toBe(source);
  });
  it("leaves pasted markup and unsupported links as inert text", () => {
    const root = document.createElement("div");
    const input = '<img src="x"> [no](javascript:alert) [no](file:///tmp)';
    displayDocument(root, input);
    expect(root.querySelector("img,a")).toBeNull();
    expect(readDocument(root)).toBe(input);
  });
  it("handles browser inserted blocks, blank lines, inline formatting and soft breaks", () => {
    const root = document.createElement("div");
    root.innerHTML =
      "First<div><br></div><div>Next<br><b><i>line</i></b></div><ul><li>Last</li></ul>";
    expect(readDocument(root)).toBe("First\n\nNext\n***line***\n• Last");
  });
});

it("edits table cells without merging rows, labels or neighboring paragraphs", () => {
  const root = document.createElement("div");
  const input =
    "Taylor\n| **Role** | Dates |\n| Design &#124; QA |  |\n# Education";
  displayDocument(root, input);
  expect(root.querySelectorAll("td")).toHaveLength(4);
  expect(root.querySelector("td strong")?.textContent).toBe("Role");
  expect(readDocument(root)).toBe(input);
  const last = root.querySelectorAll("td")[3];
  if (!last) throw new Error("missing cell");
  last.textContent = "2023–2026";
  expect(readDocument(root)).toBe(input.replace("|  |", "| 2023–2026 |"));
});

it("keeps page boundaries editable without sending markup to detectors", () => {
  const root = document.createElement("div");
  const source = "• One\n[[page-break]]\n# Two\n| A | B |";
  displayDocument(root, source);
  expect(root.querySelector("hr")?.parentElement).toBe(root);
  expect(readDocument(root)).toBe(source);
  expect(recipientText(source)).toBe("• One\n\nTwo\nA\tB");
});
