import { renderWithProviders as render } from "../test-utils";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import BannerRegion from "../components/banners/BannerRegion";
import { useCrashRecoveryBanner } from "../components/banners/useRecoveryBanners";
import { INSTANT_DAMPING } from "../components/banners/damping";

const countMock = vi.hoisted(() => vi.fn());
vi.mock("../api/sessions", () => ({ countRecoverableSessions: countMock }));

function Host({ onOpenArchive }: { onOpenArchive: () => void }) {
  return <BannerRegion banners={[useCrashRecoveryBanner(onOpenArchive)]} damping={INSTANT_DAMPING} />;
}

describe("crash recovery banner", () => {
  beforeEach(() => {
    countMock.mockReset();
  });

  it("renders nothing when no crash orphans exist", async () => {
    countMock.mockResolvedValue(0);
    const { container } = render(<Host onOpenArchive={vi.fn()} />);
    await waitFor(() => { expect(countMock).toHaveBeenCalled(); });
    expect(container.querySelector("[data-testid='crash-recovery-notice']")).toBeNull();
  });

  it("reports the count compactly and opens the archive", async () => {
    countMock.mockResolvedValue(2);
    const onOpenArchive = vi.fn();
    render(<Host onOpenArchive={onOpenArchive} />);
    const notice = await screen.findByTestId("crash-recovery-notice");
    expect(notice).toHaveTextContent("recoverableSessions.heading");
    // The top safe-area inset is owned by TopSafeArea around the whole region
    // now, not bolted onto this one notice with a `topSafe` prop.
    expect(notice).toHaveAttribute("data-rcl-banner");
    fireEvent.click(screen.getByTestId("crash-recovery-notice-view-archive"));
    expect(onOpenArchive).toHaveBeenCalledOnce();
  });

  it("keeps the latest archive refresh when requests finish out of order", async () => {
    let resolveInitial!: (total: number) => void;
    countMock.mockReturnValueOnce(new Promise((resolve) => { resolveInitial = resolve; }));
    countMock.mockResolvedValueOnce(1);
    render(<Host onOpenArchive={vi.fn()} />);
    act(() => window.dispatchEvent(new Event("web-console:recoverable-changed")));
    expect(await screen.findByTestId("crash-recovery-notice")).toBeInTheDocument();
    expect(countMock.mock.calls[0]?.[0].aborted).toBe(true);
    await act(async () => { resolveInitial(0); });
    expect(screen.getByTestId("crash-recovery-notice")).toBeInTheDocument();
  });

});
