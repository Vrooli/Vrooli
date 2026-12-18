import { create } from "@bufbuild/protobuf";
import type { ReactNode } from "react";
import { LogoutResponseSchema, RefreshResponseSchema, type LogoutResponse, type RefreshResponse } from "@vrooli/proto-types/scenario-authenticator/v1/accounts/accounts_pb";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { operatorClient } from "../../api/desktop";
import { ChatAccountProvider, useChatAccess } from "../chat/ChatAccount";
import { renderWithProviders } from "../../test-utils";
import { PortalAccountControl, PortalAccountSessionProvider, usePortalAccountSession } from "./PortalAccount";

vi.mock("../../consts/selectors", async importOriginal => {
  const actual = await importOriginal<typeof import("../../consts/selectors")>();
  return {
    ...actual,
    selectors: {
      ...actual.selectors,
      account: {
        control: "portal-account-control",
        email: "portal-account-email",
        password: "portal-account-password",
        secondFactor: "portal-account-second-factor",
        error: "portal-account-error",
        submit: "portal-account-submit",
        signOut: "portal-account-sign-out",
        dialog: "portal-account-dialog",
      },
    },
  };
});

vi.mock("../../consts/strings", async importOriginal => {
  const actual = await importOriginal<typeof import("../../consts/strings")>();
  const account = Object.fromEntries([
    "accountHeading", "authenticating", "authenticationError", "close", "createAccount",
    "email", "logoutError", "mfaRequired", "password", "register", "secondFactor",
    "sessionExpired", "signIn", "signInHeading", "signOut", "signedIn", "signingOut",
    "useExistingAccount",
  ].map(key => [key, `account.${key}`]));
  return { ...actual, strings: { ...actual.strings, account } };
});

const voiceSessionOptions = { headers: { "X-Portal-Voice-Session": "1" } };
const testAccount = { id: "actor-1", realm: "local", email: "operator@example.test" };
const sessionResponse = {
  account: testAccount,
  tokens: { accessToken: "access-1", refreshToken: "refresh-1", accessTokenExpiresAt: { seconds: BigInt(Math.floor(Date.now() / 1000) + 3600) } },
} as never;

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

function responseFor(id: string, token: string, expiresInSeconds: number) {
  return {
    account: { ...testAccount, id },
    tokens: { accessToken: token, refreshToken: `${token}-refresh`, accessTokenExpiresAt: { seconds: BigInt(Math.floor(Date.now() / 1000) + expiresInSeconds) } },
  } as never;
}

async function signIn(email: string) {
  if (!screen.queryByTestId("portal-account-email")) fireEvent.click(screen.getByTestId("portal-account-control"));
  await act(async () => {
    fireEvent.change(screen.getByTestId("portal-account-email"), { target: { value: email } });
    fireEvent.change(screen.getByTestId("portal-account-password"), { target: { value: "long-password" } });
    fireEvent.click(screen.getByTestId("portal-account-submit"));
    await Promise.resolve();
    await Promise.resolve();
  });
}

function AccessIdentity() {
  const access = useChatAccess();
  return <output data-testid="chat-actor">{access?.account ? access.actor : "missing"}</output>;
}

function SessionChatAccountProvider({ children }: { children: ReactNode }) {
  const { account } = usePortalAccountSession();
  return <ChatAccountProvider account={account}>{children}</ChatAccountProvider>;
}

describe("PortalAccountControl", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("validates credentials and signs in by Enter through OperatorSessionService", async () => {
    const user = userEvent.setup();
    vi.spyOn(operatorClient, "login").mockResolvedValue(sessionResponse);
    renderWithProviders(
      <PortalAccountSessionProvider>
        <SessionChatAccountProvider>
          <PortalAccountControl />
          <AccessIdentity />
        </SessionChatAccountProvider>
      </PortalAccountSessionProvider>,
    );

    fireEvent.click(screen.getByTestId("portal-account-control"));
    expect(within(screen.getByRole("form", { name: "account.signInHeading" })).getByRole("status")).toHaveTextContent("account.signInHeading");
    const email = screen.getByTestId("portal-account-email");
    await user.click(email);
    await user.keyboard("{Enter}");
    expect(operatorClient.login).not.toHaveBeenCalled();
    await user.type(email, "operator@example.test");
    await user.type(screen.getByTestId("portal-account-password"), "long-password{Enter}");

    await waitFor(() => expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify(["local", "actor-1"])));
    expect(operatorClient.login).toHaveBeenCalledWith({ email: "operator@example.test", password: "long-password" }, voiceSessionOptions);
    expect(screen.getByTestId("portal-account-control")).toHaveTextContent("account.signedIn");
    expect(localStorage.length).toBe(0);
  });

  it("keeps an MFA challenge available for the second login request", async () => {
    vi.spyOn(operatorClient, "login")
      .mockResolvedValueOnce({ mfaRequired: true, mfaChallenge: "challenge-1" } as never)
      .mockResolvedValueOnce(sessionResponse);
    renderWithProviders(<PortalAccountSessionProvider><PortalAccountControl /></PortalAccountSessionProvider>);

    fireEvent.click(screen.getByTestId("portal-account-control"));
    fireEvent.change(screen.getByTestId("portal-account-email"), { target: { value: "operator@example.test" } });
    fireEvent.change(screen.getByTestId("portal-account-password"), { target: { value: "long-password" } });
    fireEvent.click(screen.getByTestId("portal-account-submit"));
    await screen.findByTestId("portal-account-second-factor");
    fireEvent.change(screen.getByTestId("portal-account-second-factor"), { target: { value: "123456" } });
    fireEvent.click(screen.getByTestId("portal-account-submit"));

    await waitFor(() => expect(operatorClient.login).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByTestId("portal-account-dialog")).not.toBeInTheDocument());
    expect(operatorClient.login).toHaveBeenLastCalledWith({ email: "operator@example.test", password: "long-password", mfaChallenge: "challenge-1", totpCode: "123456" }, voiceSessionOptions);
  });

  it("refreshes the in-memory access token before the account session expires", async () => {
    vi.useFakeTimers();
    const nowSeconds = Math.floor(Date.now() / 1000);
    vi.spyOn(operatorClient, "login").mockResolvedValue({
      account: testAccount,
      tokens: { accessToken: "access-1", refreshToken: "refresh-1", accessTokenExpiresAt: { seconds: BigInt(nowSeconds + 1) } },
    } as never);
    vi.spyOn(operatorClient, "refresh").mockResolvedValue({
      tokens: { accessToken: "access-2", refreshToken: "refresh-2", accessTokenExpiresAt: { seconds: BigInt(nowSeconds + 3600) } },
    } as never);

    function TokenProbe() {
      const access = useChatAccess();
      return <output data-testid="chat-token">{access?.account?.token ?? "missing"}</output>;
    }
    renderWithProviders(<PortalAccountSessionProvider><SessionChatAccountProvider><PortalAccountControl /><TokenProbe /></SessionChatAccountProvider></PortalAccountSessionProvider>);
    fireEvent.click(screen.getByTestId("portal-account-control"));
    fireEvent.change(screen.getByTestId("portal-account-email"), { target: { value: "operator@example.test" } });
    fireEvent.change(screen.getByTestId("portal-account-password"), { target: { value: "long-password" } });
    fireEvent.click(screen.getByTestId("portal-account-submit"));
    await act(async () => { await Promise.resolve(); });
    expect(screen.getByTestId("chat-token")).toHaveTextContent("access-1");

    await act(async () => { await vi.advanceTimersByTimeAsync(0); });
    expect(operatorClient.refresh).toHaveBeenCalledWith({ refreshToken: "refresh-1" }, { ...voiceSessionOptions, signal: expect.any(AbortSignal) });
    expect(screen.getByTestId("chat-token")).toHaveTextContent("access-2");
  });

  it("clears local credentials when sign-out cannot be confirmed", async () => {
    vi.spyOn(operatorClient, "login").mockResolvedValue(sessionResponse);
    vi.spyOn(operatorClient, "logout").mockRejectedValue(new Error("offline"));
    renderWithProviders(<PortalAccountSessionProvider><PortalAccountControl /></PortalAccountSessionProvider>);

    fireEvent.click(screen.getByTestId("portal-account-control"));
    fireEvent.change(screen.getByTestId("portal-account-email"), { target: { value: "operator@example.test" } });
    fireEvent.change(screen.getByTestId("portal-account-password"), { target: { value: "long-password" } });
    fireEvent.click(screen.getByTestId("portal-account-submit"));
    await waitFor(() => expect(screen.getByTestId("portal-account-control")).toHaveTextContent("account.signedIn"));
    fireEvent.click(screen.getByTestId("portal-account-control"));
    await screen.findByTestId("portal-account-sign-out");
    fireEvent.click(screen.getByTestId("portal-account-sign-out"));

    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(screen.getByTestId("portal-account-control")).toHaveTextContent("account.signIn");
    expect(screen.getByTestId("portal-account-error")).toBeInTheDocument();
    expect(operatorClient.logout).toHaveBeenCalledWith({ accessToken: "access-1" }, voiceSessionOptions);
  });

  it("does not restore a session when refresh succeeds after sign-out starts", async () => {
    vi.useFakeTimers();
    const refresh = deferred<RefreshResponse>();
    const logout = deferred<LogoutResponse>();
    vi.spyOn(operatorClient, "login").mockResolvedValue(responseFor("actor-old", "access-old", 1));
    vi.spyOn(operatorClient, "refresh").mockReturnValue(refresh.promise);
    vi.spyOn(operatorClient, "logout").mockReturnValue(logout.promise);
    renderWithProviders(<PortalAccountSessionProvider><SessionChatAccountProvider><PortalAccountControl /><AccessIdentity /></SessionChatAccountProvider></PortalAccountSessionProvider>);

    await signIn("old@example.test");
    await act(async () => { await Promise.resolve(); });
    expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify(["local", "actor-old"]));
    await act(async () => { await vi.advanceTimersByTimeAsync(0); });
    expect(operatorClient.refresh).toHaveBeenCalledOnce();

    fireEvent.click(screen.getByTestId("portal-account-control"));
    fireEvent.click(screen.getByTestId("portal-account-sign-out"));
    expect(screen.getByTestId("chat-actor")).toHaveTextContent("missing");
    expect(vi.mocked(operatorClient.refresh).mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
    await act(async () => {
      refresh.resolve(create(RefreshResponseSchema, { tokens: { accessToken: "late-old", refreshToken: "late-refresh", accessTokenExpiresAt: { seconds: BigInt(Math.floor(Date.now() / 1000) + 3600) } } }));
      await Promise.resolve();
    });
    expect(screen.getByTestId("chat-actor")).toHaveTextContent("missing");
    await act(async () => { logout.resolve(create(LogoutResponseSchema)); await Promise.resolve(); });
    expect(screen.getByTestId("chat-actor")).toHaveTextContent("missing");
  });

  it("does not let a late refresh failure clear a newer signed-in actor", async () => {
    vi.useFakeTimers();
    const refresh = deferred<RefreshResponse>();
    vi.spyOn(operatorClient, "login")
      .mockResolvedValueOnce(responseFor("actor-old", "access-old", 1))
      .mockResolvedValueOnce(responseFor("actor-new", "access-new", 3600));
    vi.spyOn(operatorClient, "refresh").mockReturnValue(refresh.promise);
    vi.spyOn(operatorClient, "logout").mockResolvedValue({} as never);
    renderWithProviders(<PortalAccountSessionProvider><SessionChatAccountProvider><PortalAccountControl /><AccessIdentity /></SessionChatAccountProvider></PortalAccountSessionProvider>);

    await signIn("old@example.test");
    await act(async () => { await Promise.resolve(); });
    await act(async () => { await vi.advanceTimersByTimeAsync(0); });
    expect(operatorClient.refresh).toHaveBeenCalledOnce();

    fireEvent.click(screen.getByTestId("portal-account-control"));
    fireEvent.click(screen.getByTestId("portal-account-sign-out"));
    await act(async () => { await Promise.resolve(); });
    expect(screen.getByTestId("portal-account-control")).toHaveTextContent("account.signIn");
    await signIn("new@example.test");
    await act(async () => { await Promise.resolve(); });
    expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify(["local", "actor-new"]));

    await act(async () => { refresh.reject(new Error("late refresh denial")); await Promise.resolve(); });
    expect(screen.getByTestId("chat-actor")).toHaveTextContent(JSON.stringify(["local", "actor-new"]));
    expect(screen.queryByTestId("portal-account-error")).not.toBeInTheDocument();
  });

  it("focuses the account form and returns focus when Escape closes it", () => {
    renderWithProviders(<PortalAccountSessionProvider><PortalAccountControl /></PortalAccountSessionProvider>);
    const trigger = screen.getByTestId("portal-account-control");
    fireEvent.click(trigger);
    expect(screen.getByTestId("portal-account-email")).toHaveFocus();
    fireEvent.keyDown(screen.getByTestId("portal-account-dialog"), { key: "Escape" });
    expect(screen.queryByTestId("portal-account-dialog")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });
});
