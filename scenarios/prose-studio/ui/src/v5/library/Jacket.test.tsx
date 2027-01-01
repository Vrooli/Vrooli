import { expect, it } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { design, readArtwork } from "./artwork";
import { Jacket } from "./Jacket";

it.each([
  ["Newsletter", "news"],
  ["Essay", "mag"],
  ["Email", "mail"],
  ["Field notes", "field"],
  ["Guide", "book"],
  ["Slides", "folder"],
  ["Launch-video", "script"],
  ["Poem", "poem"],
  ["Decision memo", "file"],
  ["Transcript", "file"],
  ["Chapter", "book"],
])("represents %s with a decorative, labelled %s jacket", (format, kind) => {
  const { container } = renderWithProviders(
    <Jacket
      format={format}
      name="Harbour"
      title="The harbour at night"
      artwork="auto:7:2"
      pinned
      words={205}
    />,
  );
  const jacket = container.querySelector(".jacket");
  expect(jacket).toHaveClass("obj-" + kind);
  expect(jacket).toHaveAttribute("aria-hidden", "true");
  expect(jacket).toHaveTextContent("Harbour");
  expect(jacket?.querySelector(".ribbon")).not.toBeNull();
  for (const image of container.querySelectorAll("image"))
    expect(image.getAttribute("href")).toBeTruthy();
});
it("keeps invalid imported cover choices within the available palette", () => {
  expect(readArtwork("constructor:39:-1")).toEqual({
    shape: "auto",
    motif: 0,
    dye: 0,
  });
  expect(
    ["Night train", "Code guide", "City council", "Bay", "Ridge"].map(
      (name) => design(name, "Book").choice,
    ),
  ).toEqual([2, 3, 6, 1, 4]);
  expect(design("City council", "Book", "news:7:2")).toMatchObject({
    kind: "news",
    choice: 7,
    illustrated: true,
  });
});
