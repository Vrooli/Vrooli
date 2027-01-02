/**
 * Axe-based accessibility scan of every `components/ui/` primitive.
 *
 * The plan calls for a `.a11y.test.tsx` per primitive; consolidating them into
 * one file keeps the scan list visible at a glance and removes 14 near-identical
 * boilerplate files. Each primitive is rendered in a representative
 * configuration and scanned via `expectNoA11yViolations`. New primitives must
 * register here.
 */
import { renderWithProviders } from "../../test-utils";
import { Search } from "lucide-react";
import { afterEach, describe, it } from "vitest";

import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { CodeBlock } from "./CodeBlock";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Icon } from "./Icon";
import { Dialog } from "@vrooli/react-component-library/Dialog/1";
import { ProgressBar } from "./ProgressBar";
import { RouteSkeleton } from "./RouteSkeleton";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Skeleton } from "@vrooli/react-component-library/Skeleton/1";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { Table, type ColumnDef } from "./Table";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider } from "@vrooli/react-component-library/ToastManager/1";

describe("ui primitives — axe", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("Button: primary, ghost, danger have no violations", async () => {
    const { container } = renderWithProviders(
      <div>
        <Button>Primary</Button>
        <Button variant="ghost">Ghost</Button>
        <Button variant="danger">Danger</Button>
      </div>,
    );
    await expectNoA11yViolations(container);
  });

  it("Card: full composition", async () => {
    const { container } = renderWithProviders(
      <Card>
        <CardHeader>
          <CardTitle>Title</CardTitle>
          <CardDescription>Desc</CardDescription>
        </CardHeader>
        <CardContent>body</CardContent>
      </Card>,
    );
    await expectNoA11yViolations(container);
  });

  it("Badge", async () => {
    const { container } = renderWithProviders(<Badge tone="success">ok</Badge>);
    await expectNoA11yViolations(container);
  });

  it("StatusBadge", async () => {
    const { container } = renderWithProviders(<StatusBadge tone="success">Healthy</StatusBadge>);
    await expectNoA11yViolations(container);
  });

  it("Skeleton + RouteSkeleton", async () => {
    const { container } = renderWithProviders(
      <div>
        <Skeleton className="h-6 w-32" />
        <RouteSkeleton label="loading" />
      </div>,
    );
    await expectNoA11yViolations(container);
  });

  it("EmptyState", async () => {
    const { container } = renderWithProviders(
      <EmptyState title="Nothing here" description="Try a different filter." />,
    );
    await expectNoA11yViolations(container);
  });

  it("Table", async () => {
    interface Row { id: string; name: string }
    const cols: ColumnDef<Row>[] = [
      { key: "name", header: "Name", cell: (r) => r.name, sortable: true },
    ];
    const { container } = renderWithProviders(
      <Table
        columns={cols}
        rows={[{ id: "a", name: "Alpha" }]}
        rowKey={(r) => r.id}
        caption="People"
      />,
    );
    await expectNoA11yViolations(container);
  });

  it("Modal (open)", async () => {
    const { container } = renderWithProviders(
      <Dialog
        open
        onClose={() => {}}
        title="Title"
        description="desc"
        closeLabel="close"
      >
        <p>body</p>
      </Dialog>,
    );
    await expectNoA11yViolations(container);
  });

  it("Toast host", async () => {
    const { container } = renderWithProviders(
      <ToastManagerProvider><Toast label="Notifications" /></ToastManagerProvider>,
    );
    await expectNoA11yViolations(container);
  });

  it("SearchInput", async () => {
    const { container } = renderWithProviders(
      <SearchInput
        value=""
        onValueChange={() => {}}
        aria-label="Search"
        clearLabel="Clear"
        placeholder="Search…"
      />,
    );
    await expectNoA11yViolations(container);
  });

  it("Select", async () => {
    const { container } = renderWithProviders(
      <Select
        aria-label="Choose"
        value="a"
        onChange={() => {}}
        options={[
          { value: "a", label: "Alpha" },
          { value: "b", label: "Beta" },
        ]}
      />,
    );
    await expectNoA11yViolations(container);
  });

  it("CodeBlock", async () => {
    const { container } = renderWithProviders(
      <CodeBlock
        code={"{\n  \"ok\": true\n}"}
        language="json"
        showLineNumbers
        copyLabel="Copy code"
        copiedLabel="Copied"
        copyShortLabel="Copy"
      />,
    );
    await expectNoA11yViolations(container);
  });

  it("ProgressBar", async () => {
    const { container } = renderWithProviders(<ProgressBar value={42} label="Indexing surfaces" />);
    await expectNoA11yViolations(container);
  });

  it("Icon (labelled + decorative)", async () => {
    const { container } = renderWithProviders(
      <div>
        <Icon icon={Search} label="search" />
        <Icon icon={Search} />
      </div>,
    );
    await expectNoA11yViolations(container);
  });
});
