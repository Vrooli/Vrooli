import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { filePreviewClient } from "../../api/filePreview";
import { ProjectPicker } from "./ProjectPicker";

vi.mock("../../api/filePreview", () => ({ filePreviewClient: { listProjectFolders: vi.fn() } }));

describe("project folders", () => {
  it("keeps navigation pending until the operator chooses a directory", async () => {
    const choose = vi.fn();
    vi.mocked(filePreviewClient.listProjectFolders).mockImplementation(async ({path}) => ({
      $typeName: "vrooli.web_console.v1.file_preview.ListProjectFoldersResponse" as const,
      path: path || "/home/me", folders: path ? [] : ["My project"], parent: path ? "/home/me" : "", truncated: false,
    }));
    render(<ProjectPicker local current="" recent={[]} choose={choose} />);
    fireEvent.click(await screen.findByText("My project"));
    await screen.findByText("/home/me/My project");
    expect(choose).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Use this folder"));
    expect(choose).toHaveBeenCalledWith("/home/me/My project");
  });

  it("does not list local directories for a remote machine", () => {
    vi.mocked(filePreviewClient.listProjectFolders).mockClear();
    const choose = vi.fn();
    render(<ProjectPicker local={false} current="" recent={["/remote/project"]} choose={choose} />);
    fireEvent.click(screen.getByText("/remote/project"));
    expect(filePreviewClient.listProjectFolders).not.toHaveBeenCalled();
    expect(choose).toHaveBeenCalledWith("/remote/project");
  });
});
