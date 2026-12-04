import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Tabs } from "../../../../components/Tabs/versions/1.3.9/Tabs";
import { renderWithProviders } from "../../../../../ui/src/test-utils";

describe("Tabs panel relationships", () => {
  it("keeps ARIA targets valid while mounting only the active panel contents", async () => {
    const user = userEvent.setup();
    renderWithProviders(
      <Tabs
        items={["Overview", "Activity"]}
        panels={{
          Overview: <p>Workspace summary</p>,
          Activity: <p>Recent activity</p>,
        }}
      />,
    );

    const overview = screen.getByRole("tab", { name: "Overview" });
    const activity = screen.getByRole("tab", { name: "Activity" });
    const activityPanel = document.getElementById(
      activity.getAttribute("aria-controls")!,
    );
    expect(activityPanel).toHaveAttribute("hidden");
    expect(activityPanel).toBeEmptyDOMElement();
    expect(activityPanel).toHaveAttribute("aria-labelledby", activity.id);

    await user.tab();
    expect(overview).toHaveFocus();
    await user.keyboard("{End}");

    expect(activity).toHaveFocus();
    expect(activity).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tabpanel", { name: "Activity" })).toBe(
      activityPanel,
    );
    expect(activityPanel).toHaveTextContent("Recent activity");
    expect(screen.queryByText("Workspace summary")).not.toBeInTheDocument();
  });
});
