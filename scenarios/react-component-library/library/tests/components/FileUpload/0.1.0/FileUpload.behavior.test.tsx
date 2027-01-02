import { fireEvent, render, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { FileUpload } from "../../../../components/FileUpload/versions/0.1.0/FileUpload";

describe("FileUpload", () => {
  it("opens the picker from its keyboard-accessible action", async () => {
    const user = userEvent.setup();
    const { container, getByRole } = render(
      <FileUpload onFiles={vi.fn()}>Import JSON</FileUpload>,
    );
    const input = container.querySelector<HTMLInputElement>('input[type="file"]');
    if (!input) throw new Error("file input was not rendered");
    const pickerClick = vi.spyOn(input, "click").mockImplementation(() => {});

    const button = getByRole("button", { name: "Import JSON" });
    await user.tab();
    expect(button).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(pickerClick).toHaveBeenCalledOnce();
  });

  it("passes the FileList unchanged and clears selection for same-file reselection", async () => {
    const onFiles = vi.fn().mockResolvedValue(undefined);
    const file = new File(["{}"], "data.json", { type: "application/json" });
    const { container } = render(
      <FileUpload accept="application/json,.json" onFiles={onFiles}>
        Import JSON
      </FileUpload>,
    );
    const input = container.querySelector<HTMLInputElement>('input[type="file"]');
    if (!input) throw new Error("file input was not rendered");
    const fileList = Object.create(FileList.prototype) as FileList;
    Object.defineProperties(fileList, {
      0: { value: file, enumerable: true },
      length: { value: 1 },
      item: { value: (index: number) => (index === 0 ? file : null) },
    });
    let selectedValue = "C:\\fakepath\\data.json";
    Object.defineProperty(input, "files", { configurable: true, value: fileList });
    Object.defineProperty(input, "value", {
      configurable: true,
      get: () => selectedValue,
      set: (value: string) => { selectedValue = value; },
    });

    fireEvent.change(input);
    await waitFor(() => expect(onFiles).toHaveBeenCalledOnce());
    expect(onFiles.mock.calls[0][0]).toBe(fileList);
    expect(onFiles.mock.calls[0][0]).toBeInstanceOf(FileList);
    expect(fileList.item(0)).toBe(file);
    expect(input.value).toBe("");

    selectedValue = "C:\\fakepath\\data.json";
    fireEvent.change(input);
    await waitFor(() => expect(onFiles).toHaveBeenCalledTimes(2));
    expect(onFiles.mock.calls[1][0]).toBe(fileList);
    expect(input.value).toBe("");
  });

  it("keeps picker options and disabled state on their native controls", () => {
    const { container, getByRole } = render(
      <FileUpload accept=".json" multiple disabled onFiles={vi.fn()}>
        Import JSON
      </FileUpload>,
    );
    const input = container.querySelector<HTMLInputElement>('input[type="file"]');
    expect(input).toHaveAttribute("accept", ".json");
    expect(input).toHaveAttribute("multiple");
    expect(input).toBeDisabled();
    expect(getByRole("button", { name: "Import JSON" })).toBeDisabled();
  });
});
