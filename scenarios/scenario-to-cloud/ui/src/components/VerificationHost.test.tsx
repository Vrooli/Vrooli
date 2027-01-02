import "@testing-library/jest-dom";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { VerificationHost } from "./VerificationHost";

const review = () => {
  const now = Date.now();
  const cutoff = new Date(now + 5 * 60000).toISOString();
  return {
    state: "eligible_for_deployment_review",
    next_action: "Review through Deployment Manager.",
    workload: {
      offer_id: "website-verification",
      scenario: "device-control",
      browser_slots: 1,
      drain_seconds: 120,
      lease_seconds: 3600,
    },
    admit_before: cutoff,
    lease_ends_at: new Date(now + 7 * 60000).toISOString(),
    target_sha256: "a".repeat(64),
    binding_sha256: "b".repeat(64),
    reviewed_at: new Date(now).toISOString(),
    worker_environment: {
      DEVICE_CONTROL_VERIFICATION_SLOTS: "1",
      DEVICE_CONTROL_VERIFICATION_DRAIN_AT: cutoff,
    },
  };
};

function submit(id: string) {
  fireEvent.change(screen.getByLabelText("Compute Manager instance ID"), {
    target: { value: id },
  });
  fireEvent.click(screen.getByRole("button", { name: "Check host" }));
}

describe("Website verification host review", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });
  it("uses one read, invalidates a minute-old result and clears it when changing target", async () => {
    vi.useFakeTimers();
    const request = vi.fn<typeof fetch>().mockResolvedValue(Response.json(review()));
    vi.stubGlobal("fetch", request);
    render(<VerificationHost />);
    expect(request).not.toHaveBeenCalled();
    await act(async () => submit("42"));
    expect(request).toHaveBeenCalledOnce();
    const [url, options] = request.mock.calls[0] ?? [];
    if (!options) throw new Error("Missing fetch options");
    expect(url).toContain(
      "/preflight/capacity?offer_id=website-verification&instance_id=42",
    );
    expect(options).toMatchObject({ cache: "no-store", redirect: "error" });
    expect(options.method ?? "GET").toBe("GET");
    expect(options.headers).toBeUndefined();
    expect(screen.getByText("Ready for deployment review")).toBeInTheDocument();
    expect(screen.getByText("Lease ends")).toBeInTheDocument();
    await act(async () => {
      vi.advanceTimersByTime(61000);
    });
    expect(screen.getByText("Refresh the host check")).toBeInTheDocument();
    await act(async () => {
      vi.advanceTimersByTime(239000);
    });
    expect(screen.getByText("Admission closed")).toBeInTheDocument();
    expect(request).toHaveBeenCalledOnce();
    fireEvent.change(screen.getByLabelText("Compute Manager instance ID"), {
      target: { value: "43" },
    });
    expect(screen.queryByText("Lease ends")).toBeNull();
  });
  it.each(["missing", "stale", "future"])(
    "refuses a %s enrollment observation",
    async (condition) => {
      const value = review();
      if (condition === "missing") value.binding_sha256 = "";
      else {
        const age = condition === "stale" ? 120_000 : -60_000;
        value.reviewed_at = new Date(Date.now() - age).toISOString();
      }
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(value)));
      render(<VerificationHost />);
      submit("42");
      await screen.findByText("Review unavailable");
      expect(screen.queryByText("Ready for deployment review")).toBeNull();
    },
  );
  it("dismisses a late reply and shows only approved denial copy", async () => {
    let done!: (value: Response) => void;
    const request = vi
      .fn()
      .mockReturnValueOnce(
        new Promise<Response>((resolve) => {
          done = resolve;
        }),
      )
      .mockResolvedValueOnce(
        Response.json({ error: "private error message" }, { status: 403 }),
      )
      .mockResolvedValueOnce(Response.json({ ...review(), target_sha256: "" }));
    vi.stubGlobal("fetch", request);
    render(<VerificationHost />);
    submit("11");
    submit("12");
    await screen.findByText("Desktop session required");
    await act(async () => done(Response.json(review())));
    expect(screen.queryByText("private error message")).toBeNull();
    expect(screen.queryByText("Ready for deployment review")).toBeNull();
    submit("13");
    await screen.findByText("Review unavailable");
  });
});
