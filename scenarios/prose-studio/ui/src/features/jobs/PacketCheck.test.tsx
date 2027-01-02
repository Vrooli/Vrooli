import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { PacketCheck } from "./PacketCheck";

const letter = {
  id: "letter",
  title: "Team letter",
  opening_id: "role",
  content: "Private letter",
};
const baseline = { id: "base", title: "Baseline", content: "Private résumé" };
const resumes = [
  baseline,
  {
    ...baseline,
    id: "other",
    opening_id: "different",
    title: "Different employer",
  },
  { ...baseline, id: "match", opening_id: "role", title: "Role version" },
];
const copy = en.jobsDesk;
const uncalibrated = "Uncalibrated";

describe("Saved application review", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("pairs by opening, retries a failure, and clears stale findings when changing versions", async () => {
    const user = userEvent.setup();
    const request = vi
      .spyOn(globalThis, "fetch")
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            verdict: "fail",
            resume: {
              verdict: "review",
              checks: [
                {
                  id: "ai-detection",
                  label: "Writing check",
                  detail: "Advisory only",
                  status: "warn",
                },
              ],
              limitations: [uncalibrated],
            },
            coverLetter: {
              verdict: "fail",
              checks: [
                {
                  id: "used-facts",
                  label: "Facts",
                  status: "fail",
                  detail: "Missing evidence",
                },
              ],
              claimSources: [
                { claim: "Raised sales by 80%", supported: false },
              ],
            },
          }),
          { status: 200 },
        ),
      );
    renderWithProviders(<PacketCheck letter={letter} resumes={resumes} />);
    expect(screen.queryByText(resumes[1]!.title)).toBeNull();
    const button = screen.getByRole("button", { name: copy.checkPair });
    expect(button).toBeDisabled();
    const picker = screen.getByLabelText(copy.pairChoice);
    await user.selectOptions(picker, "match");
    await user.click(button);
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.pairError);
    await user.click(button);
    expect(await screen.findByRole("status")).toHaveTextContent(copy.pairFail);
    expect(screen.getByText(uncalibrated)).toBeVisible();
    expect(screen.getByText(/Raised sales by 80%/)).toBeVisible();
    expect(request).toHaveBeenCalledTimes(2);
    for (const [url, init] of request.mock.calls) {
      expect(url).toContain("/api/v1/jobs/packet/acceptance");
      if (typeof init?.body !== "string")
        throw new Error("Missing packet body");
      expect(JSON.parse(init.body)).toEqual({
        openingId: "role",
        resumeId: "match",
        coverLetterId: "letter",
      });
    }
    await user.selectOptions(picker, "base");
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByText(/Raised sales/)).toBeNull();
  });

  it("explains how to create a matching résumé", () => {
    renderWithProviders(
      <PacketCheck letter={letter} resumes={[resumes[1]!]} />,
    );
    expect(screen.getByText(copy.noPair)).toBeVisible();
    expect(screen.queryByRole("button", { name: copy.checkPair })).toBeNull();
  });
});
