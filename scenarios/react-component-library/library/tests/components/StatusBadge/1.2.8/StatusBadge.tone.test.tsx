import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { StatusBadge, statusBadgeStyles } from "@vrooli/react-component-library/StatusBadge/1.2.8";

const TEXT_TOKEN: Record<string, string> = {
  neutral: "--color-muted-foreground",
  primary: "--color-primary-text",
  success: "--color-success-foreground",
  warning: "--color-warning-foreground",
  danger: "--color-danger-foreground",
  info: "--color-info-foreground",
};

describe("StatusBadge tone colours", () => {
  it.each(Object.entries(TEXT_TOKEN))("%s text uses its text-safe token, not the raw tone", (tone, token) => {
    const rule = statusBadgeStyles.split("\n").find((line) => line.startsWith(`[data-rcl-status-badge][data-tone="${tone}"]`))!;
    expect(rule).toContain(`--rcl-status-text: var(${token})`);
  });

  it("paints label text from the text variable and the indicator from the accent", () => {
    expect(statusBadgeStyles).toMatch(/\[data-rcl-status-badge\] \{[^}]*color: var\(--rcl-status-text\)/);
    expect(statusBadgeStyles).toMatch(/\[data-rcl-status-badge-indicator\] \{[^}]*background: var\(--rcl-status-accent\)/);
  });

  it("renders the tone and its label", () => {
    render(<StatusBadge tone="primary">Scheduled</StatusBadge>);
    expect(screen.getByText("Scheduled").closest("[data-rcl-status-badge]")).toHaveAttribute("data-tone", "primary");
  });
});
