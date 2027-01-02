/**
 * The person sees which addresses let strangers in, and nothing is changed
 * before they have seen what would be done.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  type GetAccessHistoryResponse,
  GetAccessHistoryResponseSchema,
  RepairAccessResponseSchema,
  RepairOutcome,
  type SavedApplicationSchema,
  SignInState,
  type AddressFindingSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";

import { renderWithProviders } from "../../test-utils";

vi.mock("../../api/access", () => ({
  accessClient: {
    getAccessHistory: vi.fn(),
    auditAccess: vi.fn().mockResolvedValue({}),
    repairAccess: vi.fn(),
    restoreAccess: vi.fn().mockResolvedValue({}),
    declarePublic: vi.fn().mockResolvedValue({}),
  },
}));

import { accessClient } from "../../api/access";
import { SignInPanel } from "./SignInPanel";
import { selectors } from "../../consts/selectors";
import { setLocale } from "../../i18n";

type Finding = MessageInitShape<typeof AddressFindingSchema>;

const on = { published: true, inManifest: true };

function show(findings: Finding[], saved: MessageInitShape<typeof SavedApplicationSchema>[] = []) {
  vi.mocked(accessClient.getAccessHistory).mockResolvedValue(
    create(GetAccessHistoryResponseSchema, { lastAudit: { findings }, saved }),
  );
  renderWithProviders(<SignInPanel />);
}

describe("SignInPanel", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("names the state of every address that needs a look and counts the rest", async () => {
    show([
      { ...on, hostname: "open.example.com", state: SignInState.OPEN },
      { ...on, hostname: "home.example.com", state: SignInState.OPEN_TO_SOME, outside: { state: SignInState.OPEN } },
      { ...on, hostname: "unsure.example.com", state: SignInState.NOT_KNOWN },
      { ...on, hostname: "closed.example.com", state: SignInState.ASKS, closure: { reason: "Anyone got in." } },
      { ...on, hostname: "fine.example.com", state: SignInState.ASKS },
      { inManifest: true, hostname: "off.example.com", state: SignInState.ASKS },
    ]);
    await waitFor(() => expect(screen.getAllByTestId(selectors.signIn.address)).toHaveLength(4));
    expect(screen.getAllByTestId(selectors.signIn.state).map((e) => e.textContent)).toEqual([
      "Open to everyone",
      "Open from this network only",
      "Not known",
      "Closed",
    ]);
    expect(screen.getByTestId(selectors.signIn.fine)).toHaveTextContent("1 address asks for sign-in");
    expect(screen.getByTestId(selectors.signIn.panel)).not.toHaveTextContent("off.example.com");
  });

  it("says never only when that is the answer", async () => {
    let refuse: (reason: Error) => void = () => undefined;
    vi.mocked(accessClient.getAccessHistory).mockReturnValue(
      new Promise<GetAccessHistoryResponse>((_, reject) => {
        refuse = reject;
      }),
    );
    renderWithProviders(<SignInPanel />);
    const panel = screen.getByTestId(selectors.signIn.panel);
    expect(panel).toHaveTextContent("Loading the last check…");
    refuse(new Error("504"));
    await waitFor(() => expect(panel).toHaveTextContent("The last check couldn't be loaded."));
    expect(panel).not.toHaveTextContent("Not checked yet");
    cleanup();

    vi.mocked(accessClient.getAccessHistory).mockResolvedValue(create(GetAccessHistoryResponseSchema, {}));
    renderWithProviders(<SignInPanel />);
    expect(await screen.findByText(/Not checked yet/)).toBeInTheDocument();
  });

  it("shows the plan before it repairs", async () => {
    const user = userEvent.setup();
    vi.mocked(accessClient.repairAccess).mockImplementation((request) =>
      Promise.resolve(create(RepairAccessResponseSchema, {
        steps: [
          request.dryRun
            ? { detail: "It would be removed.", outcome: RepairOutcome.PLANNED }
            : { detail: "It was removed.", outcome: RepairOutcome.DONE },
        ],
      })),
    );
    show([{ inManifest: true, hostname: "off.example.com", state: SignInState.OPEN }]);

    await user.click(await screen.findByTestId(selectors.signIn.planButton));
    expect(await screen.findByTestId(selectors.signIn.steps)).toHaveTextContent("It would be removed.");
    expect(accessClient.repairAccess).toHaveBeenCalledTimes(1);

    await user.click(screen.getByTestId(selectors.signIn.repairButton));
    await waitFor(() => expect(screen.getByTestId(selectors.signIn.steps)).toHaveTextContent("It was removed."));
    expect(accessClient.repairAccess).toHaveBeenLastCalledWith({ hostname: "off.example.com" });
  });

  it("keeps an address public only with a reason", async () => {
    const user = userEvent.setup();
    show([{ ...on, hostname: "site.example.com", state: SignInState.OPEN }]);
    await user.click(await screen.findByTestId(selectors.signIn.declareButton));
    expect(screen.getByTestId(selectors.signIn.declareSubmit)).toBeDisabled();
    await user.type(screen.getByTestId(selectors.signIn.reasonInput), "Our shop");
    await user.click(screen.getByTestId(selectors.signIn.declareSubmit));
    await waitFor(() =>
      expect(accessClient.declarePublic).toHaveBeenCalledWith({
        hostname: "site.example.com",
        openToEveryone: true,
        reason: "Our shop",
      }),
    );
  });

  it("puts a removed rule back and says when that is refused", async () => {
    const user = userEvent.setup();
    vi.mocked(accessClient.restoreAccess).mockRejectedValueOnce(new Error("no"));
    show(
      [],
      [
        { id: "s1", application: { name: "demo", address: "a.example.com", own: true } },
        { id: "s2", application: { name: "all", address: "*.example.com" } },
      ],
    );
    await user.click(await screen.findByTestId(selectors.signIn.restoreButton));
    expect(accessClient.restoreAccess).toHaveBeenCalledWith({ savedId: "s1" });
    expect(await screen.findByTestId(selectors.signIn.error)).toBeInTheDocument();
  });
});
