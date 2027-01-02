import { cleanup, screen } from "@testing-library/react";
import { createElement } from "react";
import { Route, Routes, useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApplicationNeedsGetError } from "../../api/applications";
import { renderWithProviders } from "../../test-utils";
import { ApplicationViewerPage } from "./ApplicationViewerPage";

const api = vi.hoisted(() => ({ openApplicationTarget: vi.fn() }));
vi.mock("../../api/applications", async (importOriginal) => ({ ...(await importOriginal<typeof import("../../api/applications")>()), ...api }));

function Apps() {
  return createElement("p", null, `apps${useLocation().search}`);
}

const asked = "apps?get=notes";

const show = () => renderWithProviders(createElement(Routes, null,
  createElement(Route, { path: "/apps", element: createElement(Apps) }),
  createElement(Route, { path: "/apps/:scenario", element: createElement(ApplicationViewerPage) }),
), { initialEntries: ["/apps/notes"] });

describe("arriving at an app", () => {
  afterEach(cleanup);

  it("says on the library page how to get it when the app has to be got", async () => {
    api.openApplicationTarget.mockRejectedValue(new ApplicationNeedsGetError("notes"));
    show();
    expect(await screen.findByText(asked)).toBeTruthy();
  });
});
