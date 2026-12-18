// @vitest-environment-options {"url":"http://192.168.1.20/apps/personal-planner/proxy/"}
import { renderWithProviders } from "../../test-utils";
import { screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { WorkspaceAccess } from "./WorkspaceAccess";

afterEach(() => vi.unstubAllGlobals());

it("leaves private content closed when a LAN launch has no verified workspace", async () => {
  const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ session: null })));
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(<WorkspaceAccess><p>Private workspace content</p></WorkspaceAccess>);

  expect(await screen.findByText(strings.workspaceAccess.workspaceUnavailable)).toBeInTheDocument();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.queryByText("Private workspace content")).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(1);
});
