import { fireEvent, screen } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { RelatedAskSchema } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { PacketCover } from "./PacketCover";
import { makeAsk } from "./mocks/askFactory";

describe("PacketCover title", () => {
  it("shows a family peer next to the decision context and keeps other suggestions separate", () => {
    const ask = makeAsk({
      decisionFamily: "portal-screenshots",
      decisionCause: "Portal screenshot access",
      related: [
        create(RelatedAskSchema, { askId: "capture", title: "Set capture access", basis: "family", score: 1 }),
        create(RelatedAskSchema, { askId: "other", title: "Review another report", basis: "lexical", score: 0.5 }),
      ],
    });
    renderWithProviders(<PacketCover ask={ask} links={{ attachments: [], onOpenAttachment: vi.fn() }} onOpenAttachment={vi.fn()} />);
    expect(screen.getByRole("region", { name: "Portal screenshot access" })).toHaveTextContent("Set capture access");
    expect(screen.getByTestId("packet-related")).toHaveTextContent("Review another report");
    expect(screen.getByTestId("packet-related")).not.toHaveTextContent("Set capture access");
  });
  it("shows the conversation title while retaining the question", () => {
    const ask = makeAsk({ title: "Opportunity roadmap · 16 Nov", question: "Review the opportunity roadmap" });
    renderWithProviders(<PacketCover ask={ask} links={{ attachments: [], onOpenAttachment: () => undefined }} onOpenAttachment={() => undefined} />);
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(ask.title);
    expect(screen.getByText(ask.question)).toBeInTheDocument();
    expect(screen.getByText(strings.packet.cover.history)).toBeInTheDocument();
  });

  it("keeps the decision context in a compact embedded document", () => {
    const ask = makeAsk({
      title: "Archive release", question: "Ship this version?", sender: "Web Console",
      deadline: "2099-12-14T10:00:00Z",
    });
    renderWithProviders(<PacketCover embeddedDocument ask={ask}
      links={{ attachments: [], onOpenAttachment: vi.fn() }} onOpenAttachment={vi.fn()} />);
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(ask.title);
    expect(screen.getByText(ask.question)).toBeInTheDocument();
    expect(screen.getByText(ask.sender)).toBeInTheDocument();
    expect(document.querySelector("time")).toHaveAttribute("datetime", ask.deadline);
    expect(screen.getByText(strings.packet.cover.history)).toBeInTheDocument();
    expect(screen.queryByText(strings.packet.cover.decision)).not.toBeInTheDocument();
  });

  it("omits the internal prompt from a briefing with optional steering", () => {
    const ask = makeAsk({
      kind: "status", templateName: "daily-briefing", title: "Daily briefing",
      question: "What should the portfolio plan account for today?", questions: [],
    });
    renderWithProviders(<PacketCover ask={ask} links={{ attachments: [], onOpenAttachment: vi.fn() }} onOpenAttachment={vi.fn()} />);
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(ask.title);
    expect(screen.queryByText(ask.question)).not.toBeInTheDocument();
  });

  it("opens a structured decision brief through the existing file viewer", () => {
    const packet = "/research/topic/work/BRIEF.md";
    const onOpenLinkedArtifact = vi.fn();
    renderWithProviders(<PacketCover ask={makeAsk({ packet, technicalDetails: `Packet: ${packet}` })} links={{ attachments: [], onOpenAttachment: vi.fn(), onOpenLinkedArtifact }} onOpenAttachment={vi.fn()} />);

    fireEvent.click(screen.getByRole("button", { name: strings.packet.cover.openBrief }));

    expect(onOpenLinkedArtifact).toHaveBeenCalledWith(packet);
  });

  it("keeps a producer-only packet off the operator cover", () => {
    renderWithProviders(<PacketCover ask={makeAsk({ packet: "/research/topic/work/BRIEF.md" })} links={{ attachments: [], onOpenAttachment: vi.fn(), onOpenLinkedArtifact: vi.fn() }} onOpenAttachment={vi.fn()} />);
    expect(screen.queryByRole("button", { name: strings.packet.cover.openBrief })).not.toBeInTheDocument();
  });
});
