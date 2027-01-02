import { render } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../../../../components/Table/versions/1.0.10/Table";

describe("Table semantic mode", () => {
  it("renders an accessible native table and preserves interactive compound cells", async () => {
    const user = userEvent.setup();
    const onInspect = vi.fn();
    const { container, getByRole } = render(
      <Table mode="semantic" caption="Work queue">
        <TableHeader>
          <TableRow>
            <TableHead id="work-name">Name</TableHead>
            <TableHead>Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow>
            <TableCell headers="work-name">Draft</TableCell>
            <TableCell>
              <button type="button" onClick={onInspect}>Inspect</button>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>,
    );

    expect(container.querySelector("[data-rcl-table] > [data-rcl-table-scroll] > table")).toBeTruthy();
    expect(getByRole("table", { name: "Work queue" })).toBeTruthy();
    expect(getByRole("columnheader", { name: "Name" })).toHaveAttribute("scope", "col");
    expect(getByRole("cell", { name: "Draft" })).toHaveAttribute("headers", "work-name");
    const inspect = getByRole("button", { name: "Inspect" });
    await user.tab();
    expect(inspect).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onInspect).toHaveBeenCalledOnce();
  });

  it("keeps legacy rows and caller children on the existing table path", () => {
    const { container, rerender } = render(<Table rows={[{ Name: "Alpha" }, { Name: "Beta" }]} />);
    expect(container.querySelectorAll("[data-rcl-table] tbody tr")).toHaveLength(2);

    rerender(
      <Table>
        <table>
          <caption>Caller table</caption>
          <tbody><tr><td>Caller-owned content</td></tr></tbody>
        </table>
      </Table>,
    );
    expect(container.querySelector("[data-rcl-table] table caption")).toHaveTextContent("Caller table");
    expect(container.querySelector("[data-rcl-table] table tbody td")).toHaveTextContent("Caller-owned content");
  });

  it("forwards row and cell attributes without changing table semantics", () => {
    const { getByRole } = render(
      <Table mode="semantic">
        <TableBody>
          <TableRow data-state="selected">
            <TableCell colSpan={2}>Loading history…</TableCell>
          </TableRow>
        </TableBody>
      </Table>,
    );
    expect(getByRole("row")).toHaveAttribute("data-state", "selected");
    expect(getByRole("cell")).toHaveAttribute("colspan", "2");
  });
});
