import { Code } from "@connectrpc/connect";
import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, fireEvent, link, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const MINI = { id: "mini", name: "Mac mini" };
const INVITATION = JSON.stringify({
  version: "vrooli-join-invitation/v1",
  control_plane_url: "https://studio.example.test",
  controller_public_key: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
  release_version: "v1.2.3",
  install_base_url: "https://releases.example.test/v1.2.3/install",
  profile: "minimal",
  limit: "look-only",
  scopes: ["vrooli:read", "vrooli-bridge:read"],
  components: ["vrooli-cli", "vrooli-bridge-cli", "vrooli-bridge-agent"],
  target: "windows",
});

describe("optional desktop availability", () => {
  it("explains Device Control, reviews opt-in and turn-off separately, and never overclaims", async () => {
    const { user, library, container } = renderAt("/rules/platform");
    expect(await title("Windows connection.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Desktop availability" })).toBeInTheDocument();
    expect(screen.getByText(/Device Control should show a linked computer even before anyone shares a screen/)).toBeInTheDocument();
    expect(screen.getByText(/active sign-in, consent, sharing status and permissions granted separately/)).toBeInTheDocument();
    expect(await screen.findByText(/Making this computer available for Device Control needs the full local Vrooli installation with the desktop companion/)).toBeInTheDocument();
    expect(await link("Full local Vrooli")).toHaveAttribute("href", "/rules/full");
    expect(await screen.findByText("Off for this computer")).toBeInTheDocument();
    expect(library.managed.companion.reads.length).toBeGreaterThan(0);
    expect(library.managed.companion.reviews).toEqual([]);
    expect(library.managed.companion.confirms).toEqual([]);
    await user.click(await button("Preview turning on"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText(/Turns on desktop availability for this computer/)).toBeInTheDocument();
    expect(screen.getByText(/Nothing is shared, no session starts and no permission is granted by this choice/)).toBeInTheDocument();
    expect(screen.getByText("Restarts after you confirm")).toBeInTheDocument();
    expect(screen.getByText("Allow one session or remember this pairing on Windows")).toBeInTheDocument();
    expect(screen.getByText("Grants access").parentElement).toHaveTextContent("No");
    expect(library.managed.companion.reviews).toEqual([{ available: true }]);
    expect(library.managed.companion.confirms).toEqual([]);
    await user.click(await button("Turn on desktop availability"));
    await waitFor(() => { expect(library.managed.companion.confirms).toEqual([{ available: true, reviewSha256: "e".repeat(64) }]); });
    expect(await screen.findByText(/Turned on desktop availability for this computer/)).toBeInTheDocument();
    expect(await screen.findByText("On for this computer")).toBeInTheDocument();
    expect(library.managed.companion.state).toBe("available");
    await user.click(await button("Preview turning off"));
    expect(await screen.findByText(/Turns off desktop availability for this computer/)).toBeInTheDocument();
    expect(screen.getByText(/Turning off stops this choice for this computer. It does not revoke permissions already granted or end a session that is already open/)).toBeInTheDocument();
    expect(library.managed.companion.confirms).toHaveLength(1);
    await user.click(await button("Turn off desktop availability"));
    await waitFor(() => { expect(library.managed.companion.confirms).toHaveLength(2); });
    expect(await screen.findByText(/Turned off desktop availability for this computer. Existing permissions and open sessions are unchanged/)).toBeInTheDocument();
    expect(await screen.findByText("Off for this computer")).toBeInTheDocument();
    expect(library.managed.companion.state).toBe("off");
    await expectNoA11yViolations(container);
  });

  it("keeps blocked states truthful for the small look-only connection, unsupported platforms and missing signed media", async () => {
    const managed = renderAt("/rules/platform", { managed: "installed" });
    expect(await screen.findByText("Cannot turn on yet")).toBeInTheDocument();
    expect((await screen.findAllByText(/small look-only Windows connection cannot be turned on for desktop sharing/)).length).toBeGreaterThan(0);
    expect(screen.getByText(/Use the full local Windows installation with the desktop companion option/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Preview turning on" })).toBeNull();
    expect(managed.library.managed.companion.reviews).toEqual([]);
    cleanup();
    const unsupported = renderAt("/rules/platform", { companionChoice: "unsupported", companionVerified: false });
    expect(await screen.findByText("Not for this computer")).toBeInTheDocument();
    expect((await screen.findAllByText(/only for Windows x64/)).length).toBeGreaterThan(0);
    expect(screen.getByText(/GNOME or KDE Wayland/)).toBeInTheDocument();
    expect(screen.queryByText(/The small Windows connection cannot turn it on/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Preview turning on" })).toBeNull();
    expect(unsupported.library.managed.companion.reviews).toEqual([]);
    cleanup();
    const missing = renderAt("/rules/platform", {
      companionChoice: "blocked",
      companionVerified: false,
      companionCanEnable: false,
      companionBlockers: [{
        code: "companion_not_verified",
        detail: "The matching signed release with the desktop companion is not verified here.",
        setupPath: "Review the matching signed release above or install full local Vrooli.",
      }],
    });
    expect(await screen.findByText("The matching signed release with the desktop companion is not verified here.")).toBeInTheDocument();
    expect(screen.getByText("Review the matching signed release above or install full local Vrooli.")).toBeInTheDocument();
    expect(document.body.textContent).not.toContain("companion_not_verified");
    expect(screen.queryByRole("button", { name: "Preview turning on" })).toBeNull();
    expect(missing.library.managed.companion.reviews).toEqual([]);
  });

  it("refuses safely with no internal errors and rechecks without claiming revocation", async () => {
    const review = renderAt("/rules/platform", {
      companionReviewError: "internal table missing at /private/state/path",
      companionReviewErrorCode: Code.Unavailable,
    });
    expect(await screen.findByText("Off for this computer")).toBeInTheDocument();
    const before = review.library.managed.companion.reads.length;
    await review.user.click(await button("Preview turning on"));
    expect(await screen.findByText("Desktop availability could not be checked. Nothing was changed.")).toBeInTheDocument();
    await waitFor(() => { expect(review.library.managed.companion.reads.length).toBeGreaterThan(before); });
    expect(document.body.textContent).not.toContain("internal table missing");
    expect(review.library.managed.companion.confirms).toEqual([]);
    cleanup();
    const confirm = renderAt("/rules/platform", {
      companionChoice: "available",
      companionConfirmError: "raw database constraint failure at /private/state/path",
    });
    expect(await screen.findByText("On for this computer")).toBeInTheDocument();
    await confirm.user.click(await button("Preview turning off"));
    await confirm.user.click(await button("Turn off desktop availability"));
    expect(await screen.findByText("This changed while you were reading. Check the status and review it again.")).toBeInTheDocument();
    expect(document.body.textContent).not.toContain("raw database constraint failure");
    expect(confirm.library.managed.companion.confirms).toHaveLength(1);
    expect(confirm.library.managed.companion.selected).toBe(true);
    expect(await screen.findByText("On for this computer")).toBeInTheDocument();
    expect(screen.queryByText(/Turned off desktop availability for this computer/)).toBeNull();
  });

  it("stays local only and never triggers a review or change from list refresh, joining or a remote page", async () => {
    const computers = renderAt("/computers");
    expect(await link("Add a computer")).toBeInTheDocument();
    await computers.client.invalidateQueries({ queryKey: ["computers"] });
    expect(computers.library.managed.companion.reads).toEqual([]);
    expect(computers.library.managed.companion.reviews).toEqual([]);
    expect(computers.library.managed.companion.confirms).toEqual([]);
    await computers.user.click(await link("Desktop availability"));
    expect(await screen.findByRole("heading", { name: "Desktop availability" })).toBeInTheDocument();
    expect(computers.library.managed.companion.reviews).toEqual([]);
    expect(computers.library.managed.companion.confirms).toEqual([]);
    cleanup();
    const join = renderAt("/computers/join", { joinRequiresManaged: true }, false);
    const field = await screen.findByLabelText("Invitation details");
    fireEvent.change(field, { target: { value: INVITATION } });
    await join.user.click(await button("Review invitation"));
    expect(await screen.findByText("The Bridge agent is not installed on this computer. Install the matching release first.")).toBeInTheDocument();
    expect(join.library.managed.companion.reads).toEqual([]);
    expect(join.library.managed.companion.reviews).toEqual([]);
    expect(join.library.managed.companion.confirms).toEqual([]);
    cleanup();
    const remote = renderAt("/rules/platform?target=mini", { others: [MINI] });
    expect(await screen.findByText(/Desktop availability is set on the computer itself/)).toBeInTheDocument();
    expect(remote.library.managed.companion.reads).toEqual([]);
    expect(remote.there.mini?.managed.companion.reads).toEqual([]);
    expect(remote.library.managed.companion.reviews).toEqual([]);
  });
});
