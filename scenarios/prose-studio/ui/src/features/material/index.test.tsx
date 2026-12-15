import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { useState } from "react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { jobsApi } from "../../api/jobs";
import type { Run, WritingSelection } from "../../api/studio";
import { ClaimNotes, WritingMaterials } from "./index";

const w = en.workspace;
const first = {
  id: "a",
  label: "Checkout",
  content: "Tested 12 checkout flows",
};
const second = { id: "b", label: "Design", content: "Designed a landing page" };
const opening = { id: "role", title: "Analyst", company: "Studio" };
function Picker() {
  const [selection, setSelection] = useState<WritingSelection>({});
  return (
    <WritingMaterials
      selection={selection}
      onChange={setSelection}
      disabled={false}
      localOnly={false}
    />
  );
}
describe("Writing material", () => {
  beforeEach(async () => {
    await setLocale("en");
    vi.spyOn(jobsApi, "openings").mockResolvedValue({ openings: [opening] });
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });
  it("loads on demand and selects only the checked evidence", async () => {
    const facts = vi
      .spyOn(jobsApi, "facts")
      .mockResolvedValue({ facts: [first] });
    const add = vi
      .spyOn(jobsApi, "addFact")
      .mockResolvedValue({ fact: second });
    renderWithProviders(<Picker />);
    expect(facts).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText(w.savedMaterial));
    const box = await screen.findByRole("checkbox");
    fireEvent.click(box);
    expect(box).toBeChecked();
    expect(screen.getByText(w.materialPrivacy)).toBeInTheDocument();
    fireEvent.click(box);
    expect(screen.queryByText(w.materialPrivacy)).toBeNull();
    fireEvent.change(screen.getByLabelText(w.selectedOpening), {
      target: { value: opening.id },
    });
    fireEvent.click(screen.getByText(w.newFact));
    fireEvent.change(screen.getByLabelText(w.factLabel), {
      target: { value: second.label },
    });
    fireEvent.change(screen.getByLabelText(w.factBody), {
      target: { value: second.content },
    });
    fireEvent.click(screen.getByText(w.saveFact));
    expect(
      await screen.findByRole("checkbox", { name: /Design/ }),
    ).toBeChecked();
    expect(add).toHaveBeenCalledWith({
      label: second.label,
      content: second.content,
    });
    expect(screen.getByLabelText(w.selectedOpening)).toHaveValue(opening.id);
  });
  it("keeps bank failures visible", async () => {
    vi.spyOn(jobsApi, "facts").mockRejectedValue(new Error("offline"));
    renderWithProviders(<Picker />);
    fireEvent.click(screen.getByText(w.savedMaterial));
    expect(await screen.findByRole("alert")).toHaveTextContent(w.evidenceLoad);
  });
  it("identifies unmatched claims and hides obsolete matches after edits", () => {
    const text = "Tested 12 checkout flows. Found 12 bugs.";
    const run: Run = {
      id: "draft",
      status: "done",
      createdAt: "now",
      request: { message: "Draft", factIds: ["a"] },
      drafts: [text],
      material: { facts: [first] },
      claims: [
        [
          { text: first.content, factIds: ["a"] },
          { text: "Found 12 bugs", factIds: [] },
        ],
      ],
    };
    const props = { index: 0, run, selection: { factIds: ["a"] } };
    const { rerender } = renderWithProviders(
      <ClaimNotes {...props} text={text} />,
    );
    fireEvent.click(screen.getByText(new RegExp(w.reviewClaims)));
    expect(screen.getByText(/Found 12 bugs/)).toBeVisible();
    expect(screen.getByText(first.label)).toBeVisible();
    rerender(<ClaimNotes {...props} text="edited" />);
    expect(screen.getByText(w.refreshClaims)).toBeVisible();
  });
});
