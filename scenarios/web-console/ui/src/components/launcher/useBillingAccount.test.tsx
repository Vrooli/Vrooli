import { useState, type PropsWithChildren } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { getBusinessAccounts, getBusinessAccountUsage } from "../../api/monetization";
import { invalidateBusinessAccountData } from "../../hooks/useBusinessAccountData";
import { useBillingAccount } from "./useBillingAccount";

vi.mock("../../api/monetization", () => ({
  getBusinessAccounts: vi.fn(),
  getBusinessAccountUsage: vi.fn(),
}));

const account = (id: string) => ({ id, display_name: id, role: "owner", created_at: "" });
const usage = (id: string, credits = 100) => ({
  business_account_id: id, billing_period: "", tier: "", limits: {}, usage: {},
  reserved: {}, remaining: { ai_credits: credits }, display_credits: {},
});

function openLauncher(cap?: { defaultValue?: number; options?: number[] }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
  const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  const hook = renderHook((enabled: boolean) => {
    const [id, setId] = useState("");
    return useBillingAccount(enabled, id, setId, cap?.defaultValue, cap?.options);
  }, { wrapper, initialProps: true });
  return { ...hook, refresh: () => act(async () => { await invalidateBusinessAccountData(client); }) };
}

describe("useBillingAccount", () => {
  beforeEach(() => {
    vi.mocked(getBusinessAccounts).mockResolvedValue({ accounts: [account("a"), account("b")] });
    vi.mocked(getBusinessAccountUsage).mockImplementation(id => Promise.resolve(usage(id)));
  });

  it("keeps a chosen spending cap through reload and blocks an unsupported cap", async () => {
    const cap: { defaultValue?: number; options?: number[] } = {defaultValue: 5000, options: [1000, 5000]};
    const { result, rerender } = openLauncher(cap);
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    act(() => { result.current.setMaxCredits(1000); });
    cap.defaultValue = undefined;
    cap.options = undefined;
    rerender(true);
    cap.defaultValue = 5000;
    cap.options = [1000, 5000];
    rerender(true);
    expect(result.current).toMatchObject({maxCredits: 1000, blocked: false});
    cap.options = [5000];
    rerender(true);
    expect(result.current).toMatchObject({maxCredits: 1000, invalidCap: true, blocked: true});
    act(() => { result.current.setMaxCredits(5000); });
    expect(result.current).toMatchObject({maxCredits: 5000, invalidCap: false, blocked: false});
  });

  it("requires a new choice after membership loss, even across an empty list", async () => {
    const { result, refresh, rerender } = openLauncher();
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    vi.mocked(getBusinessAccounts).mockResolvedValue({ accounts: [] });
    await refresh();
    await waitFor(() => { expect(result.current.accountId).toBe(""); });
    vi.mocked(getBusinessAccounts).mockResolvedValue({ accounts: [account("b")] });
    await refresh();
    await waitFor(() => { expect(result.current.accounts).toEqual([account("b")]); });
    expect(result.current).toMatchObject({ accountId: "", blocked: true, usage: null });
    expect(getBusinessAccountUsage).not.toHaveBeenCalledWith("b");
    act(() => { result.current.setAccountId("b"); });
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    rerender(false);
    expect(result.current.accountId).toBe("");
    rerender(true);
    await waitFor(() => { expect(result.current.accountId).toBe("b"); });
  });

  it("never reuses the previous account's balance when a switch fails", async () => {
    const { result } = openLauncher();
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    let respond!: (summary: ReturnType<typeof usage>) => void;
    vi.mocked(getBusinessAccountUsage).mockReturnValueOnce(new Promise(resolve => { respond = resolve; }));
    act(() => { result.current.setAccountId("b"); });
    expect(result.current).toMatchObject({ accountId: "b", usageLoading: true, blocked: true, usage: null });
    respond(usage("a"));
    await waitFor(() => { expect(result.current.usageFailed).toBe(true); });
    expect(result.current).toMatchObject({ accountId: "b", blocked: true, usage: null });
    act(() => { result.current.setAccountId("a"); });
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    expect(result.current.usage).toEqual(usage("a"));
  });

  it("keeps the chosen account through an outage and checks its new balance before launch", async () => {
    const { result, refresh } = openLauncher();
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    act(() => { result.current.setAccountId("b"); });
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    vi.mocked(getBusinessAccounts).mockRejectedValueOnce(new Error("offline"));
    await refresh();
    await waitFor(() => { expect(result.current.accountsFailed).toBe(true); });
    expect(result.current).toMatchObject({ accountId: "b", blocked: true, usage: null });
    vi.mocked(getBusinessAccountUsage).mockImplementation(id => Promise.resolve(usage(id, 0)));
    await refresh();
    await waitFor(() => { expect(result.current.usage).toEqual(usage("b", 0)); });
    expect(result.current.blocked).toBe(true);
    vi.mocked(getBusinessAccountUsage).mockImplementation(id => Promise.resolve(usage(id, -1)));
    await refresh();
    await waitFor(() => { expect(result.current.blocked).toBe(false); });
    expect(result.current.usage).toEqual(usage("b", -1));
  });
});
