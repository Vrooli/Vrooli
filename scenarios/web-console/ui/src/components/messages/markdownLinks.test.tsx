// @vitest-environment jsdom
// @vitest-environment-options {"url":"https://console.example.test/"}
import { MarkdownRenderer } from "@vrooli/file-viewer";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { getLinkDestinations } from "../../api/linkDestinations";
import { FileViewerHost } from "../FileViewerHost";
import { ConsoleLinkProvider } from "../ConsoleLinkProvider";
import { useMarkdownLinkClick } from "./markdownLinks";

vi.mock("../../api/linkDestinations", () => ({ getLinkDestinations: vi.fn() }));

function Example() {
  const open = useMarkdownLinkClick();
  return (
    <MarkdownRenderer
      content="[Devices](http://localhost:20698/control?tab=screen#phone)"
      onLinkClick={open}
    />
  );
}

it("offers the tunnel first for a local scenario link when reading from a remote browser", async () => {
  vi.mocked(getLinkDestinations).mockResolvedValue([
    {
      scenario: "web-console",
      local: "http://localhost:21233",
      external: "https://console.example.test",
    },
    {
      scenario: "device-control",
      local: "http://localhost:20698",
      external: "https://devices.example.test",
    },
  ]);
  const launch = vi.spyOn(window, "open").mockImplementation(() => null);
  try {
    render(
      <ConsoleLinkProvider>
        <FileViewerHost>
          <Example />
        </FileViewerHost>
      </ConsoleLinkProvider>,
    );
    const link = await screen.findByText("Devices");
    await waitFor(() =>
      expect(link).toHaveAttribute(
        "href",
        "https://devices.example.test/control?tab=screen#phone",
      ),
    );
    fireEvent.click(link);
    await screen.findByTestId("link-open-alternative");
    expect(screen.getByTestId("link-open-url")).toHaveTextContent(
      "Open via secure tunnel",
    );
    expect(screen.getByTestId("link-open-alternative")).toHaveTextContent(
      "Open through Web Console",
    );
    fireEvent.click(screen.getByTestId("link-open-url"));
    expect(launch).toHaveBeenLastCalledWith(
      "https://devices.example.test/control?tab=screen#phone",
      "_blank",
      "noopener,noreferrer",
    );
  } finally {
    launch.mockRestore();
  }
});

it.each(["natural", "demonstration"])("previews the %s recording from a file URL", async (mode) => {
  const path = `/home/matthalloran8/Videos/Aquila/device-control-${mode}.mp4`;
  const preview = vi.fn();
  function Recording() {
    const open = useMarkdownLinkClick();
    return (
      <MarkdownRenderer
        content={`[Watch](file://${path})`}
        onLinkClick={(href, event) => open(href, event, preview)}
      />
    );
  }
  render(<FileViewerHost><Recording /></FileViewerHost>);
  const link = await screen.findByRole("link", { name: "Watch" });
  expect(link).toHaveAttribute("href", "https://console.example.test/?file=" + encodeURIComponent(path));
  expect(fireEvent.click(link)).toBe(false);
  expect(preview).toHaveBeenCalledWith(path, "message_link");
});
