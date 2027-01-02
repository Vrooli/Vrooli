import { forgetKept } from "../hooks/useKept";
import { cleanup, expectNoA11yViolations, link, renderAt, screen, title } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

describe("ways to run Vrooli", () => {
  it("makes the small setup the clear primary and keeps the alternatives actionable", async () => {
    const { container, user } = renderAt("/welcome/ways");
    expect(await title("Choose how Vrooli runs.")).toBeInTheDocument();
    const small = await link(/^Apps on demand/);
    const windows = await link(/^Windows connection/);
    const full = await link(/^Full local Vrooli/);
    expect(small).toHaveClass("way-main");
    expect(small).toHaveTextContent("Recommended");
    expect(small).toHaveAttribute("href", "/welcome/look");
    expect(windows).toHaveTextContent("Open");
    expect(windows).toHaveTextContent("approved inventory");
    expect(windows).toHaveTextContent("does not add automatic remote access");
    expect(windows).toHaveAttribute("href", "/welcome/ways/windows");
    expect(full).toHaveTextContent("Review");
    expect(full).toHaveTextContent("optional developer setup");
    expect(full).toHaveTextContent("much more space");
    expect(full).toHaveAttribute("href", "/welcome/ways/full");
    expect(screen.getByText(/Included apps work offline/)).toBeInTheDocument();
    expect(screen.getByText(/adds no background service/)).toBeInTheDocument();
    expect(screen.getByText(/change your mind later/)).toBeInTheDocument();
    await expectNoA11yViolations(container);
    small.focus();
    await user.tab();
    expect(windows).toHaveFocus();
    await user.tab();
    expect(full).toHaveFocus();
  });

  it("keeps the same three ways in house rules with navigation in place", async () => {
    const { container } = renderAt("/rules/ways");
    expect(await title("Choose how Vrooli runs.")).toBeInTheDocument();
    expect(await link(/^Apps on demand/)).toHaveAttribute("href", "/");
    expect(await link(/^Windows connection/)).toHaveAttribute("href", "/rules/platform");
    expect(await link(/^Full local Vrooli/)).toHaveAttribute("href", "/rules/full");
    expect(screen.getByRole("navigation")).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });
});
