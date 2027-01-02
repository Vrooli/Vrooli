import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const receivedFileLists = vi.hoisted(() => [] as FileList[]);

vi.mock("@vrooli/react-component-library/FileUpload/0", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@vrooli/react-component-library/FileUpload/0")>();
  const React = await import("react");

  return {
    ...actual,
    FileUpload: (props: Parameters<typeof actual.FileUpload>[0]) =>
      React.createElement(actual.FileUpload, {
        ...props,
        onFiles: (files: FileList) => {
          receivedFileLists.push(files);
          return props.onFiles(files);
        },
      }),
  };
});

import { DataPanel } from "../../../../src/components/chart/data-panel";

function renderPanel(onImport: (file: File) => Promise<void>) {
  return render(
    <main>
      <DataPanel
        value="[]"
        onChange={vi.fn()}
        onSampleSelect={vi.fn()}
        onValidate={vi.fn()}
        onClear={vi.fn()}
        onImport={onImport}
        samples={[]}
        dataPoints={0}
      />
    </main>,
  );
}

function attachSelection(container: HTMLElement, file: File) {
  const input = container.querySelector<HTMLInputElement>('input[type="file"]');
  if (!input) throw new Error("FileUpload did not render its file input");

  const fileList = Object.create(FileList.prototype) as FileList;
  Object.defineProperties(fileList, {
    0: { value: file, enumerable: true },
    length: { value: 1 },
    item: { value: (index: number) => (index === 0 ? file : null) },
  });
  let value = "C:\\fakepath\\data.json";
  Object.defineProperty(input, "files", { configurable: true, get: () => fileList });
  Object.defineProperty(input, "value", {
    configurable: true,
    get: () => value,
    set: (next: string) => { value = next; },
  });

  return { input, fileList, reselect: () => { value = "C:\\fakepath\\data.json"; fireEvent.change(input); } };
}

describe("Chart Generator DataPanel FileUpload", () => {
  beforeEach(() => { receivedFileLists.length = 0; });

  it("opens from the keyboard-accessible Import JSON label", async () => {
    const user = userEvent.setup();
    const { container } = renderPanel(vi.fn().mockResolvedValue(undefined));
    const input = container.querySelector<HTMLInputElement>('input[type="file"]');
    if (!input) throw new Error("FileUpload did not render its file input");
    const pickerClick = vi.spyOn(input, "click").mockImplementation(() => {});

    const importButton = screen.getByRole("button", { name: "Import JSON" });
    await user.tab(); // JSON textarea
    await user.tab(); // Validate data
    await user.tab(); // Clear
    await user.tab(); // Import JSON
    expect(document.activeElement).toBe(importButton);
    await user.keyboard("{Enter}");
    expect(pickerClick).toHaveBeenCalledOnce();
  });

  it("forwards the original FileList and passes its first File to onImport", async () => {
    const onImport = vi.fn().mockResolvedValue(undefined);
    const { container } = renderPanel(onImport);
    const file = new File(["{}"], "data.json", { type: "application/json" });
    const { input, fileList } = attachSelection(container, file);

    fireEvent.change(input);
    await waitFor(() => expect(onImport).toHaveBeenCalledOnce());

    expect(receivedFileLists).toHaveLength(1);
    expect(receivedFileLists[0]).toBe(fileList);
    expect(receivedFileLists[0]).toBeInstanceOf(FileList);
    expect(onImport).toHaveBeenCalledWith(file);
    expect(input.value).toBe("");
  });

  it("clears selection so the same file can be selected again", async () => {
    const onImport = vi.fn().mockResolvedValue(undefined);
    const { container } = renderPanel(onImport);
    const file = new File(["{}"], "data.json", { type: "application/json" });
    const { input, fileList, reselect } = attachSelection(container, file);

    fireEvent.change(input);
    await waitFor(() => expect(onImport).toHaveBeenCalledOnce());
    expect(input.value).toBe("");

    reselect();
    await waitFor(() => expect(onImport).toHaveBeenCalledTimes(2));
    expect(receivedFileLists).toEqual([fileList, fileList]);
    expect(onImport.mock.calls.map(([selected]) => selected)).toEqual([file, file]);
    expect(input.value).toBe("");
  });
});
