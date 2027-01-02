import en from "../../i18n/locales/en.json";
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { Inspection } from "./index";
import { setLocale } from "../../i18n";

describe("social reader context review", () => {
  it("isolates the visible opening for a human review without sending text", async () => {
    await setLocale("en");
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    const { rerender } = renderWithProviders(<Inspection situation="social-post" text={'\n**That** changed.\n\nWhy it matters.\nThe later explanation.'} />);
    fireEvent.click(screen.getByText(en.contextReview.title));
    const opening = screen.getByLabelText(en.contextReview.opening);
    expect(opening.textContent).toBe("That changed.\nWhy it matters.");
    expect(within(opening).queryByText(/later explanation/)).toBeNull();
    expect(screen.getByText(/not a platform preview/)).toBeVisible();
    expect(fetch).not.toHaveBeenCalled();
    rerender(<Inspection situation="social-post" text="New opening\nNew explanation" />);
    fireEvent.click(screen.getByText(en.contextReview.title));
    expect(screen.getByLabelText(en.contextReview.opening)).toHaveTextContent("New opening");
    rerender(<Inspection situation="email" text="Email" />);
    expect(screen.queryByText(en.contextReview.title)).toBeNull();
    vi.unstubAllGlobals();
  });
});
