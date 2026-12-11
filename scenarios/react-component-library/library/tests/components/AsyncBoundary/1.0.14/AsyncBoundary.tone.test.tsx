import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { AsyncBoundary } from "@vrooli/react-component-library/AsyncBoundary/1.0.14";

const css = () => Array.from(document.querySelectorAll("style")).map((node) => node.textContent ?? "").join("\n");

describe("AsyncBoundary tone text", () => {
  it("colours banner text with the tone's text-safe token, never the raw tone", () => {
    render(<AsyncBoundary status="stale" detectOffline={false}>content</AsyncBoundary>);
    const sheet = css();
    expect(sheet).toContain("[data-rcl-async-boundary]");
    for (const tone of ["warning", "danger", "success"]) {
      expect(sheet).toContain(`[data-tone="${tone}"] { color: var(--color-${tone}-foreground); }`);
    }
    expect(sheet).toContain('[data-tone="primary"] { color: var(--color-primary-text); }');
    expect(sheet).not.toMatch(/\[data-rcl-async-state\]\[data-tone="[a-z]+"\] \{ color: var\(--color-(warning|danger|success|primary)\);/);
  });

  it("offers retry on a stale banner and keeps the preserved content", () => {
    render(
      <AsyncBoundary status="stale" detectOffline={false} retry={() => undefined}>
        kept content
      </AsyncBoundary>,
    );
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
    expect(screen.getByText("kept content")).toBeTruthy();
  });
});
