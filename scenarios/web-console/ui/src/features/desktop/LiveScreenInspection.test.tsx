import { createRef } from "react";
import { act, cleanup, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { setLocale } from "../../i18n";
import { LiveScreenInspection } from "./LiveScreenInspection";

describe("LiveScreenInspection", () => {
  afterEach(async () => {
    cleanup();
    await act(async () => { await setLocale("en"); });
  });

  it("localizes dialog controls and the unavailable state", async () => {
    await act(async () => { await setLocale("ja"); });
    render(<LiveScreenInspection open frame={undefined} canvasRef={() => {}} returnFocusRef={createRef()} onClose={() => {}} />);

    expect(screen.getByRole("dialog", { name: "ライブ画面を確認" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "縮小" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "拡大" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "画面に合わせる" })).toBeInTheDocument();
    expect(screen.getByText("ライブ画面を利用できません。")).toHaveAttribute("role", "status");
  });
});
