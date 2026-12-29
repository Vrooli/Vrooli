import { afterEach, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { renderWithProviders } from "../test-utils";
import { reviewApi } from "../api/review";
import { ReviewLink } from "./ReviewLink";

function Destination() {
  const loc = useLocation();
  return <main>{loc.pathname + loc.search}</main>;
}
function open(path: string) {
  renderWithProviders(
    <MemoryRouter
      future={{ v7_startTransition: true, v7_relativeSplatPath: true }}
      initialEntries={[path]}
    >
      <Routes>
        <Route path="/review/:id?" element={<ReviewLink />} />
        <Route path="*" element={<Destination />} />
      </Routes>
    </MemoryRouter>,
    { withoutRouter: true },
  );
}
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});
it("keeps search and opens the review filter for a generic reminder", async () => {
  const bind = vi.spyOn(reviewApi, "piece");
  open("/review?q=ferry");
  expect(await screen.findByRole("main")).toHaveTextContent(
    "/?q=ferry&status=review",
  );
  expect(bind).not.toHaveBeenCalled();
});
it("opens only the bound deliverable and its version", async () => {
  const bind = vi.spyOn(reviewApi, "piece").mockResolvedValue({
    pieceId: "chapter",
    version: "copy 2",
    sha256: "hash",
    changed: false,
  });
  open("/review/letter?version=copy%202");
  expect(await screen.findByRole("main")).toHaveTextContent(
    "/pieces/chapter/write?deliverable_id=letter&version=copy%202",
  );
  expect(bind).toHaveBeenCalledWith("letter", "copy 2");
});
it("retains the version when the original must be opened in the ledger", async () => {
  vi.spyOn(reviewApi, "piece").mockRejectedValue(new Error("Unable to bind"));
  open("/review?deliverable_id=key%26value&version=2");
  expect(await screen.findByRole("link")).toHaveAttribute(
    "href",
    "/classic/review?deliverable_id=key%26value&version=2",
  );
  expect(await screen.findByTestId("review-retry")).toBeInTheDocument();
});
