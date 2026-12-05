// [REQ:PLAN-P1-012]
import { act, fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { TodayDraftDictation } from "./TodayDraftDictation";

function start() {
  const link = screen.getByRole("link", { name: "Dictate title" });
  if (!(link instanceof HTMLAnchorElement)) throw new Error("Expected a dictation anchor");
  const request = new URL(link.href).searchParams.get("request");
  expect(request).toMatch(/^[a-f0-9]{32}$/);
  fireEvent.click(link);
  return request;
}

function reply(request: string | null, status: string, text: string, source: Window | null = null) {
  act(() => window.dispatchEvent(new MessageEvent("message", {
    data: JSON.stringify({ kind: "vrooli-planner-dictation", request, status, text }),
    source,
  })));
}

describe("native Planner title dictation", () => {
  it("accepts the current native transcript as an editable draft without submitting", () => {
    const onTitleChange = vi.fn();
    const onReview = vi.fn();
    const onSubmit = vi.fn();
    renderWithProviders(<form onClick={(event) => event.preventDefault()} onSubmit={onSubmit}>
      <TodayDraftDictation title="" locked={false} onTitleChange={onTitleChange} onReview={onReview} />
    </form>);
    const request = start();
    reply("previous", "ready", "stale");
    reply(request, "ready", "from another window", window);
    expect(onTitleChange).not.toHaveBeenCalled();

    reply(request, "ready", "Put the recycling out");
    expect(onTitleChange).toHaveBeenCalledExactlyOnceWith("Put the recycling out");
    expect(onReview).toHaveBeenCalledOnce();
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent("Review the dictated title");
    reply(request, "ready", "duplicate");
    expect(onTitleChange).toHaveBeenCalledOnce();
  });

  it("keeps typed text when the editable title changed while the response was pending", () => {
    const onTitleChange = vi.fn();
    const onReview = vi.fn();
    const view = (title: string) => <div onClick={(event) => event.preventDefault()}>
      <TodayDraftDictation title={title} locked={false} onTitleChange={onTitleChange} onReview={onReview} />
    </div>;
    const { rerender } = renderWithProviders(view("Earlier draft"));
    const request = start();
    rerender(view("New typed text"));
    reply(request, "ready", "Old response");
    expect(onTitleChange).not.toHaveBeenCalled();
    expect(onReview).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent("on-screen keyboard");
  });
});
