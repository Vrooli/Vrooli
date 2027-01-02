import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Fingerprint, ShieldAlert, Store } from "lucide-react";
import { Folio } from "./Folio";
import { Row } from "./WebsiteRow";
import { request } from "./shops";
import { inspectSite, type useWebsite } from "./websiteStatus";
import type { WebsiteStatus } from "./websiteStatus";

type CustomerProps = {
  domain: string;
  observation: ReturnType<typeof useWebsite>;
  overview: () => void;
};

function checks(site?: WebsiteStatus) {
  const deps = site?.api.dependencies;
  function signal(keys: string[]) {
    if (keys.some((key) => deps?.[key] === false))
      return "Service check failed";
    return keys.every((key) => deps?.[key])
      ? "Services connected · Unverified"
      : "Unverified";
  }
  return [
    [
      "Install a download",
      site?.downloads === 401
        ? "Linux · Sign-in required"
        : site?.downloads === 200
          ? "Linux · Download offered, installation unverified"
          : site?.downloads
            ? "Download returned HTTP " + String(site.downloads)
            : "Unverified",
    ],
    [
      "Sign in",
      (site?.sign_in === 401
        ? "Session required · "
        : site?.sign_in
          ? "Session check HTTP " + String(site.sign_in) + " · "
          : "") +
        signal([
          "sign_in_email",
          "sign_in_email_dns",
          "sign_in_provider_credentials",
        ]),
    ],
    [
      "Complete checkout",
      (site?.catalog ? "Catalog in " + site.catalog + " mode · " : "") +
        signal(["payments", "payments_credentials"]),
    ],
  ] as const;
}

export function CustomerChecks({
  domain,
  observation,
  overview,
  ask,
}: CustomerProps & { ask: (issues: string[]) => void }) {
  const status = observation.data;
  const cache = useQueryClient();
  const check = useMutation({
    mutationFn: () =>
      request<WebsiteStatus>(
        "website?checks=customer&domain=" + encodeURIComponent(domain),
      ),
    onSuccess: (site) => cache.setQueryData(["website", site.domain], site),
  });
  return (
    <Folio
      page="checks"
      count={0}
      title="Customer checks"
      sub={domain + " · Separate from site uptime"}
      back={overview}
      backLabel="Website"
    >
      {checks(status).map(([label, info]) => (
        <Row icon={ShieldAlert} key={label} title={label} sub={info} />
      ))}
      {observation.error && <p role="alert">{observation.error.message}</p>}
      <div className="dbtn">
        <button
          className="b pri"
          disabled={check.isPending}
          onClick={() => check.mutate()}
        >
          {check.isPending ? "Checking…" : "Run checks"}
        </button>
        <button
          className="b"
          onClick={() =>
            ask([
              "Test a download and installation",
              "Verify sign-in with a test account",
              "Test checkout without a live charge",
            ])
          }
        >
          Resolve gaps
        </button>
      </div>
      {check.error && <p role="alert">{check.error.message}</p>}
      {check.isSuccess && (
        <p role="status">
          Checked {domain} at{" "}
          {new Date(check.data.checked_at).toLocaleTimeString()}.
        </p>
      )}
      <p>Service checks don’t install software, sign in or make a purchase.</p>
    </Folio>
  );
}

export function PublicMode({
  domain,
  observation,
  overview,
  show,
}: CustomerProps & { show: (view: string) => void }) {
  const cache = useQueryClient();
  const status = observation.data;
  const [confirm, setConfirm] = useState<boolean>();
  const waitlist = useMutation({
    mutationFn: async (enabled: boolean) => {
      await request("website/mode", {
        domain,
        enabled,
        confirm: "change-public-waitlist",
      });
      const site = await inspectSite(domain);
      if (site.mode === "Unknown" || (site.mode === "Waitlist") !== enabled)
        throw new Error(
          "The public site hasn’t confirmed the change. Check again before retrying.",
        );
      return site;
    },
    onSuccess: (site) => {
      cache.setQueryData(["website", site.domain], site);
      setConfirm(undefined);
    },
    onError: () => {
      setConfirm(undefined);
      void observation.refetch();
    },
  });
  return (
    <Folio
      page="mode"
      title="Public mode"
      sub={domain + " · " + (status?.mode || "Unknown")}
      back={overview}
      backLabel="Website"
    >
      <Row icon={Store} title="Waitlist" sub="Collect interest only">
        {status?.mode === "Waitlist"
          ? "Enabled"
          : status && status.mode !== "Unknown"
            ? "Off"
            : "Unknown"}
      </Row>
      <Row
        icon={Fingerprint}
        title="Testing"
        sub={
          status?.catalog === "test"
            ? String(status.plans) + " subscription options · Test catalog"
            : "Test catalog unverified"
        }
      />
      <Row
        icon={ShieldAlert}
        title="Open sales"
        sub={
          status?.catalog === "live"
            ? "Live catalog · Checkout unverified"
            : "Requires verified checkout"
        }
      />
      <div className="dbtn">
        {status?.live && status.mode !== "Unknown" && (
          <>
            {confirm === undefined ? (
              <button
                className="b pri"
                disabled={waitlist.isPending}
                onClick={() => setConfirm(status.mode !== "Waitlist")}
              >
                {status.mode === "Waitlist"
                  ? "Show landing page"
                  : "Enable waitlist"}
              </button>
            ) : (
              <>
                <p>
                  {confirm
                    ? "Show the waitlist instead of the landing page on "
                    : "Restore the public landing page on "}
                  {domain}?
                </p>
                <button
                  className="b pri"
                  disabled={waitlist.isPending}
                  onClick={() => waitlist.mutate(confirm)}
                >
                  {waitlist.isPending ? "Checking…" : "Confirm change"}
                </button>
                <button
                  className="b"
                  disabled={waitlist.isPending}
                  onClick={() => setConfirm(undefined)}
                >
                  Cancel
                </button>
              </>
            )}
            {waitlist.error && <p role="alert">{waitlist.error.message}</p>}
            {waitlist.isSuccess && (
              <p role="status">Public setting verified.</p>
            )}
            <a
              className="b"
              href={"https://" + status.domain + "/admin/waitlist"}
              target="_blank"
              rel="noopener noreferrer"
            >
              Manage in site admin
            </a>
          </>
        )}
        <button className="b" onClick={() => show("checks")}>
          Customer checks
        </button>
      </div>
    </Folio>
  );
}
