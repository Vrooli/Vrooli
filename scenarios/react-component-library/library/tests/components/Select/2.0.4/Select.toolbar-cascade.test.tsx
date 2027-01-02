import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Select } from "../../../../components/Select/versions/2.0.4/Select";

describe("Select 2.0.4 draft toolbar styling", () => {
  it("keeps the shared hover border off the integrated toolbar variant", () => {
    render(
      <Select
        aria-label="Time range"
        variant="toolbar"
        options={[{ value: "day", label: "Last day" }]}
      />,
    );

    const sheet = document.head.querySelector<HTMLStyleElement>(
      'style[data-rcl-sheet="react-component-library-select-2.0.4-draft.1"]',
    );
    expect(sheet?.textContent).toMatch(
      /\[data-rcl-select\]:hover:not\(:disabled\):not\(\[data-variant="toolbar"\]\)\s*\{\s*border-color:\s*var\(--color-border-strong\);\s*\}/,
    );
    expect(sheet?.textContent).toMatch(
      /\[data-rcl-select\]\[data-variant="toolbar"\]:hover:not\(:disabled\)\s*\{\s*background:\s*var\(--color-surface-muted\);\s*\}/,
    );
  });
});
