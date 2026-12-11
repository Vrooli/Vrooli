import { createRef } from "react";
import { screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
import { setLocale } from "../../i18n";
import { WorkspaceTargetHeader } from "./WorkspaceTargetHeader";

function renderHeader() {
  render(<WorkspaceTargetHeader
    isDevice={false}
    driving="idle"
    busy={false}
    onClose={() => undefined}
    onSwitch={() => undefined}
    commands={[]}
    menuTrigger={createRef<HTMLButtonElement>()}
    sidebarToggle={{ open: false, onToggle: () => undefined }}
    detail={{ id: "target-id", label: "Browser" }}
  />);
}

it("uses locale keys for shared target chrome in pseudo-locale tests", () => {
  renderHeader();
  expect(screen.getByRole("button", { name: strings.workspaceTargetHeader.back })).toBeVisible();
  expect(screen.getByRole("button", { name: strings.workspaceTargetHeader.chooseTarget })).toBeVisible();
  expect(screen.getByRole("button", { name: strings.workspaceTargetHeader.showSidebar })).toBeVisible();
  expect(screen.getByRole("button", { name: strings.workspaceTargetHeader.options })).toBeVisible();
});

it.each([
  ["en", "Back to workspace", "Choose a target", "Show sessions sidebar", "Target options"],
  ["ar", "العودة إلى مساحة العمل", "اختر هدفًا", "إظهار الشريط الجانبي للجلسات", "خيارات الهدف"],
  ["ja", "ワークスペースに戻る", "ターゲットを選択", "セッションサイドバーを表示", "ターゲットのオプション"],
] as const)("renders accessible target chrome in %s", async (locale, back, choose, sidebar, options) => {
  await setLocale(locale);
  renderHeader();
  expect(screen.getByRole("button", { name: back })).toBeVisible();
  expect(screen.getByRole("button", { name: choose })).toBeVisible();
  expect(screen.getByRole("button", { name: sidebar })).toBeVisible();
  expect(screen.getByRole("button", { name: options })).toBeVisible();
});
