import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "./test-utils";
import { BrowserGrantReview } from "./BrowserGrantReview";
import { browserRunId } from "./lib/browserRun";
import { createGrant, type VaultItem } from "./lib/passwordManagerApi";

vi.mock("./lib/passwordManagerApi", () => ({ createGrant: vi.fn() }));
const runId = "124adc3c-dbd8-4dd3-8f6f-32185b6436db";
const item: VaultItem = {
  id: "item-1", vault_id: "personal", type: "login", name: "Private fixture",
  username: "alice", uri: "https://tasks.example.test/login", tags: [], favorite: false, trashed: false,
  revision: 1, created_at: "", updated_at: "",
};

afterEach(() => { cleanup(); vi.clearAllMocks(); });
describe("phone browser access", () => {
  it("rejects ambiguous and invalid run links", () => {
    expect(browserRunId("?browserRun=all")).toBe("");
    expect(browserRunId("?browserRun=" + runId + "&browserRun=" + runId)).toBe("");
    expect(browserRunId("?browserRun=" + runId + "&target=https://other.test")).toBe(runId);
  });

  it.each([false, true])("requires owner selection and explicit task consent %s", async count => {
    const refresh = vi.fn().mockResolvedValue(undefined);
    vi.mocked(createGrant).mockResolvedValue({id:"grant-1", status:"active", members:[], vault_id:item.vault_id, item_id:item.id, principal_type:"agent",principal_id:"agent-run:"+runId,selector_mode:"current_snapshot",operations:["inject"],expires_at:new Date(Date.now()+900000).toISOString()});
    renderWithProviders(<BrowserGrantReview runId={runId} items={[item,{...item,id:"unsafe",uri:"http://untrusted.test"}]} unlocked addLogin={vi.fn()} refresh={refresh} />);
    expect(screen.queryByRole("button", {name:"Allow for 15 minutes"})).toBeNull();
    fireEvent.change(screen.getByLabelText("Saved login"), { target: { value: item.id } });
    expect(screen.getByText("https://tasks.example.test")).toBeInTheDocument();
    expect(createGrant).not.toHaveBeenCalled();
    if (count) fireEvent.change(screen.getByLabelText("Optional record count path"),{target:{value:"/api/tasks/pending"}});
    const now = Date.now();
    fireEvent.click(screen.getByRole("button",{name:"Allow for 15 minutes"}));
    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1));
    const grant = vi.mocked(createGrant).mock.calls[0]?.[0];
    if (!grant) throw new Error("Missing grant");
    expect(grant).toMatchObject({target:"https://tasks.example.test", item_id:item.id, principal_id:"agent-run:"+runId, selector_mode:"current_snapshot", operations:count?["inject","count_records:/api/tasks/pending"]:["inject"]});
    expect(Date.parse(String(grant.expires_at)) - now).toBeGreaterThanOrEqual(900000);
    expect(Date.parse(String(grant.expires_at)) - Date.now()).toBeLessThanOrEqual(900000);
    expect(screen.getByText("grant-1")).toBeInTheDocument();
  });
});
