import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { create } from "@bufbuild/protobuf";
import { GetReviewScopeResponseSchema } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import { readinessApi } from "../../api/readiness";
import { ReviewScope } from "./ReviewScope";
import { useReviewScope } from "./useReviewScope";

vi.mock("../../api/readiness", () => ({ readinessApi: { getReviewScope: vi.fn() } }));

function Form({ destination = "staging" }: { destination?: string }) {
  const scope = useReviewScope({
    scenario: "web-console",
    profileId: "web-console/staging",
    candidateId: "candidate",
    artifactDigest: "manifest",
    candidateCommit: "a".repeat(40),
    targets: ["linux-x64"],
    channel: "staging",
    policyVersion: 4,
    destinationRevisionId: destination,
    authorizationEpoch: 3n,
  });
  return (
    <>
      <ReviewScope scope={scope} disabled={false} onChange={() => undefined} />
      <button type="button" disabled={!scope.complete}>
        Prepare review
      </button>
    </>
  );
}

afterEach(() => {
  cleanup();
  sessionStorage.clear();
  vi.resetAllMocks();
});

it("requires explicit answers for missing declarations, keeps draft scope across reloads and isolates destinations", async () => {
  vi.mocked(readinessApi.getReviewScope).mockResolvedValue(
    create(GetReviewScopeResponseSchema, {
      facts: {
        declared_features: "true",
        persistent_storage: "true",
        declared_enforcement: "true",
        packaged_platform: "false",
      },
    }),
  );
  const first = renderWithProviders(<Form />);
  fireEvent.change(await screen.findByLabelText("Audience"), {
    target: { value: "internal" },
  });
  fireEvent.change(screen.getByLabelText("Payment model"), { target: { value: "paid" } });
  expect(screen.getByRole("button", { name: "Prepare review" })).toBeDisabled();
  expect(screen.queryByLabelText("Packaged app")).toBeNull();
  expect(screen.getByText("Packaged app · No")).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("Usage meters"), { target: { value: "yes" } });
  expect(screen.getByRole("button", { name: "Prepare review" })).toBeEnabled();
  first.unmount();
  const second = renderWithProviders(<Form />);
  expect(await screen.findByLabelText("Usage meters")).toHaveValue("yes");
  expect(screen.getByLabelText("Payment model")).toHaveValue("paid");
  second.unmount();
  renderWithProviders(<Form destination="staging-v2" />);
  expect(await screen.findByLabelText("Usage meters")).toHaveValue("");
  expect(screen.getByLabelText("Audience")).toHaveValue("");
  expect(screen.getByRole("button", { name: "Prepare review" })).toBeDisabled();
});

it("keeps preparation closed on a failed owner read and retries the same identity", async () => {
  vi.mocked(readinessApi.getReviewScope)
    .mockRejectedValueOnce(new Error("Could not read commit"))
    .mockResolvedValueOnce(create(GetReviewScopeResponseSchema));
  renderWithProviders(<Form />);
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not read commit");
  expect(screen.getByRole("button", { name: "Prepare review" })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(await screen.findByLabelText("Audience")).toHaveValue("");
  const [first, second] = vi.mocked(readinessApi.getReviewScope).mock.calls;
  expect(first?.[0]).toEqual(second?.[0]);
});
