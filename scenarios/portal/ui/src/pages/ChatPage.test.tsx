import { MemoryRouter, Route, Routes } from "react-router-dom";
import { screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderWithProviders } from "../test-utils";
import { StudioSessionProvider, useStudioSession } from "../features/surfaces/StudioSession";
import { ChatPage } from "./ChatPage";

function SessionProbe() {
  const session = useStudioSession();
  return <div data-testid="chat-route-session" data-draft={session.draft} data-chat-id={session.selectedChatId} data-app={session.applicationWidget?.application.label} data-url={session.applicationWidget?.url} />;
}

it("passes route-owned draft, conversation and resolved app to the working chat surface", async () => {
  const application = { application: { scenario: "notes", label: "Notes" }, url: "/apps/notes/proxy/" };
  renderWithProviders(
    <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={[{ pathname: "/chat", state: { draft: "Explain this project", chatId: "chat-17", application } }]}>
      <StudioSessionProvider><Routes><Route path="/chat" element={<><ChatPage /><SessionProbe /></>} /></Routes></StudioSessionProvider>
    </MemoryRouter>,
    { withoutRouter: true },
  );
  expect(await screen.findByTestId("chat-route-session")).toHaveAttribute("data-draft", "Explain this project");
  expect(screen.getByTestId("chat-route-session")).toHaveAttribute("data-chat-id", "chat-17");
  expect(screen.getByTestId("chat-route-session")).toHaveAttribute("data-app", "Notes");
  expect(screen.getByTestId("chat-route-session")).toHaveAttribute("data-url", "/apps/notes/proxy/");
});

it("drops malformed route state before it reaches the chat surface", () => {
  renderWithProviders(
    <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={[{ pathname: "/chat", state: { draft: 42, chatId: { unexpected: true }, application: { url: "javascript:alert(1)" } } }]}>
      <StudioSessionProvider><Routes><Route path="/chat" element={<><ChatPage /><SessionProbe /></>} /></Routes></StudioSessionProvider>
    </MemoryRouter>,
    { withoutRouter: true },
  );
  expect(screen.getByTestId("chat-route-session")).toHaveAttribute("data-draft", "");
  expect(screen.getByTestId("chat-route-session")).toHaveAttribute("data-chat-id", "");
  expect(screen.getByTestId("chat-route-session")).not.toHaveAttribute("data-url");
});

it("drops an application route target outside the catalog owner's URL policy", () => {
  renderWithProviders(
    <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={[{ pathname: "/chat", state: { application: { application: { scenario: "notes", label: "Notes" }, url: "https://untrusted.example/" } } }] }>
      <StudioSessionProvider><Routes><Route path="/chat" element={<><ChatPage /><SessionProbe /></>} /></Routes></StudioSessionProvider>
    </MemoryRouter>,
    { withoutRouter: true },
  );
  expect(screen.getByTestId("chat-route-session")).not.toHaveAttribute("data-url");
});
