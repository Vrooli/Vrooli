import { renderWithProviders } from "../test-utils";
import { create } from "@bufbuild/protobuf";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, screen, cleanup, waitFor } from "@testing-library/react";
import { it, expect, afterEach, beforeEach, vi } from "vitest";
import {
  BootstrapCloudflareResponseSchema,
  GetConfigResponseSchema,
  VerifyCredentialsResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import { configClient } from "../api/config";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { CloudflareSetup } from "./CloudflareSetup";

beforeEach(() => setLocale("en"));
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const copy = en.remote;
const click = (name: string) => fireEvent.click(screen.getByText(name));
function enter(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}
function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const close = vi.fn(),
    ready = vi.fn();
  const read = vi
    .spyOn(configClient, "getConfig")
    .mockResolvedValue(create(GetConfigResponseSchema, { readiness: { remoteAvailable: true } }));
  const bootstrap = vi
    .spyOn(configClient, "bootstrapCloudflare")
    .mockRejectedValue(new Error("unexpected write"));
  const verify = vi
    .spyOn(configClient, "verifyCredentials")
    .mockResolvedValue(create(VerifyCredentialsResponseSchema, { ready: true }));
  renderWithProviders(
    <QueryClientProvider client={client}>
      <CloudflareSetup close={close} ready={ready} />
    </QueryClientProvider>,
  );
  return { close, ready, read, bootstrap, verify, client };
}

it("recovers after a rejected preview, trims the selected identifiers, and clears token input on back", async () => {
  const { bootstrap, verify, client } = mount();
  const secret = "fake-token-never-echo";
  const ids = { accountId: "a", tunnelId: "b" };
  bootstrap
    .mockRejectedValueOnce(new Error(secret))
    .mockResolvedValueOnce(create(BootstrapCloudflareResponseSchema, ids));
  click(copy.guideMeThroughIt);
  expect(screen.getByText(copy.scopedAPIToken)).toHaveAttribute(
    "href",
    "https://dash.cloudflare.com/profile/api-tokens",
  );
  click(copy.enterToken);
  enter(copy.accountIDOptional, " a ");
  enter(copy.tunnelIDOptional, " b ");
  enter(copy.cloudflareAPIToken, " " + secret + " ");
  click(copy.previewConnection);
  expect(await screen.findByText(copy.couldnTPreviewThisAccountCheck)).toBeInTheDocument();
  expect(screen.queryByText(secret)).toBeNull();
  expect(bootstrap).toHaveBeenLastCalledWith({ ...ids, apiToken: secret, dryRun: true });
  click(copy.previewConnection);
  await screen.findByText(copy.useExistingTunnel);
  expect(screen.queryByText(copy.couldnTPreviewThisAccountCheck)).toBeNull();
  fireEvent.click(screen.getByLabelText(copy.back));
  click(copy.setItUpMyself);
  expect(screen.getByLabelText(copy.cloudflareAPIToken)).toHaveValue("");
  expect(screen.getByText(copy.previewConnection)).toBeDisabled();
  expect(verify).not.toHaveBeenCalled();
  expect(JSON.stringify(client.getQueriesData({}))).not.toContain(secret);
});

it("waits for confirmation before creating a tunnel and retries an unconfirmed write without jumping to verification", async () => {
  const { bootstrap, verify, read, ready } = mount();
  const accountId = "previewed-account";
  bootstrap
    .mockResolvedValueOnce(create(BootstrapCloudflareResponseSchema, { accountId }))
    .mockResolvedValueOnce(create(BootstrapCloudflareResponseSchema, { written: false }))
    .mockResolvedValueOnce(create(BootstrapCloudflareResponseSchema, { written: true }));
  click(copy.setItUpMyself);
  enter(copy.cloudflareAPIToken, "placeholder");
  click(copy.previewConnection);
  await screen.findByText(copy.createTunnel);
  expect(bootstrap).toHaveBeenCalledTimes(1);
  click(copy.createTunnelAndSave);
  await screen.findByText(copy.couldnTConfirmSetupCheckCloudflare);
  expect(verify).not.toHaveBeenCalled();
  expect(ready).not.toHaveBeenCalled();
  click(copy.createTunnelAndSave);
  await screen.findByText(copy.requiredChecksPassed);
  expect(bootstrap).toHaveBeenLastCalledWith({
    accountId,
    tunnelId: "",
    apiToken: "placeholder",
    dryRun: false,
  });
  expect(read).toHaveBeenCalledTimes(2);
  click(copy.continue);
  expect(ready).toHaveBeenCalledOnce();
});

it("keeps saved credentials on failed verification and surfaces capability details before retrying", async () => {
  const { verify, ready, bootstrap } = mount();
  const reason = "Zone permission missing";
  verify.mockRejectedValueOnce(new Error("provider offline")).mockResolvedValueOnce(
    create(VerifyCredentialsResponseSchema, {
      capabilities: [
        { name: "dns_automation", reason },
        { name: "remote_ingress", ready: true },
        { name: "access_metadata" },
      ],
    }),
  );
  fireEvent.click(await screen.findByText(copy.checkSavedCloudflareToken));
  await screen.findByText(copy.verificationFailedCheckYourConnectionAnd);
  click(copy.checkAgain);
  expect(await screen.findByText(reason)).toBeInTheDocument();
  expect(screen.getByText(copy.ready)).toBeInTheDocument();
  expect(screen.getByText(copy.needsAttention)).toBeInTheDocument();
  expect(screen.getByText(copy.reviewCloudflareAccess)).toHaveAttribute(
    "href",
    "https://one.dash.cloudflare.com/",
  );
  expect(screen.queryByText(copy.continue)).toBeNull();
  click(copy.checkAgain);
  await screen.findByText(copy.requiredChecksPassed);
  click(copy.continue);
  expect(ready).toHaveBeenCalledOnce();
  expect(bootstrap).not.toHaveBeenCalled();
});

it("prevents dismissal or a second submit while the account preview is pending", async () => {
  const { bootstrap, close } = mount();
  const preview = create(BootstrapCloudflareResponseSchema, { accountId: "preview" });
  let complete: (result: typeof preview) => void = () => {
    throw new Error("missing request");
  };
  bootstrap.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        complete = resolve;
      }),
  );
  click(copy.setItUpMyself);
  enter(copy.cloudflareAPIToken, "placeholder");
  click(copy.previewConnection);
  expect(screen.getByText(copy.previewConnection)).toBeDisabled();
  fireEvent.click(screen.getByLabelText(copy.close));
  expect(close).not.toHaveBeenCalled();
  expect(bootstrap).toHaveBeenCalledOnce();
  complete(preview);
  await waitFor(() => expect(screen.getByText(copy.reviewConnection)).toBeInTheDocument());
  fireEvent.click(screen.getByLabelText(copy.close));
  expect(close).toHaveBeenCalledOnce();
});

it("offers the private network guide without requesting credentials", () => {
  const { bootstrap, close } = mount();
  click(copy.iDonTHaveADomain);
  expect(screen.getByText(copy.connectYourDevices)).toBeInTheDocument();
  click(copy.done);
  expect(close).toHaveBeenCalledOnce();
  expect(bootstrap).not.toHaveBeenCalled();
});
