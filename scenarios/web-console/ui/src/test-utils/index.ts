import { screen } from "@testing-library/react";

export {
  apiBaseMock,
  FakeWebSocket,
  createFakeSocketPair,
  createMockTerminal,
  createTerminalStub,
  createTerminalSessionStub,
  findWriteCall,
  makeSessions,
  createMockSession,
  mockFetchSuccess,
  mockFetchError,
} from "./mocks";
export type { MockTerminal, TerminalStub } from "./mocks";
export { createTestQueryClient } from "@vrooli/api-base/testing";
export { chooseOption } from "@vrooli/api-base/testing";
export { renderWithProviders } from "./renderWithProviders";
export { setViewportWidth, setDesktopViewport, setMobileViewport } from "./viewport";
export { expectNoA11yViolations } from "@vrooli/api-base/testing";
export { asMockedClient, type MockedConnectClient } from "./mockConnectClient";

export function nativeSelect(testId: string): HTMLSelectElement {
  const control = screen.getByTestId(testId);
  if (!(control instanceof HTMLSelectElement)) {
    throw new Error(`Expected ${testId} to be a native select`);
  }
  return control;
}
