// @vitest-environment-options {"url":"http://192.168.1.20/apps/personal-planner/proxy/"}
import { renderWithShell } from "../../observatory/testing/rig";
import { screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { WorkspaceAccess } from "./WorkspaceAccess";

afterEach(() => vi.unstubAllGlobals());

it("leaves private content closed when a LAN launch has no verified workspace", async () => {
  const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ session: null })));
  vi.stubGlobal("fetch", fetch);
  renderWithShell(<WorkspaceAccess><p data-testid="private">Private workspace content</p></WorkspaceAccess>);

  expect(await screen.findByText(strings.workspaceAccess.workspaceUnavailable)).toBeInTheDocument();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.queryByTestId("private")).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(1);
});
