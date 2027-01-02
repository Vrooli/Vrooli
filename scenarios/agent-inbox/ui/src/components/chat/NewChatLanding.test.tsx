import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

vi.mock("./MessageInput", () => ({ MessageInput: () => <button>Message input</button> }));
vi.mock("./AgentStartModal", () => ({ AgentStartModal: () => null }));
vi.mock("./AttachRunModal", () => ({ AttachRunModal: () => null }));
vi.mock("../../hooks/useAgentSettings", () => ({ useAgentSettings: () => ({ settings: { defaultProjectPath: "" } }) }));

import { EmptyState } from "./NewChatLanding";

describe("new chat landing", () => {
  it("uses the released EmptyState region and keeps the inbox entry affordances", () => {
    localStorage.clear();
    render(
      <EmptyState
        onStartChat={() => undefined}
        onStartAgentChat={() => undefined}
        isCreating={false}
        models={[]}
      />,
    );

    expect(screen.getByRole("region", { name: "What can I help you with?" })).toBeInTheDocument();
    expect(screen.getByText("Quick Tips")).toBeInTheDocument();
    expect(screen.getByTestId("empty-state")).toBeInTheDocument();
  });
});
