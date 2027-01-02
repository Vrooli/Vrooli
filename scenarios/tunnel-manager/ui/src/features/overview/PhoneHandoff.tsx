import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { QRCodeSVG } from "qrcode.react";
import { useNavigate } from "react-router-dom";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";
import { HomeScreenGuide } from "@vrooli/react-component-library/HomeScreenGuide/1";
import { configClient } from "../../api/config";
import { exposureClient, type Exposure } from "../../api/exposure";
import { useTranslation } from "../../i18n";
import { checkHostAccess } from "../../remote/accessActions";
import { strings } from "../../consts/strings";

async function protectedAddress(scenario: string, signal: AbortSignal) {
  const route = await exposureClient.isExposed({ scenario }, { signal });
  if (!route.exposed || !route.publicUrl) return null;
  const url = new URL(route.publicUrl);
  if (
    url.protocol !== "https:" ||
    url.username ||
    url.password ||
    url.search ||
    url.hash ||
    url.pathname !== "/"
  )
    return null;
  const { binding } = await configClient.getAuthenticationBinding(
    { scenario, hostname: url.hostname },
    { signal },
  );
  if (!binding?.teamDomain || !binding.audience) return null;
  await checkHostAccess(url.hostname, true, signal);
  return url.origin;
}

type HandoffProps =
  | { exposures: Exposure[]; target?: never; children?: never }
  | { target: string; exposures?: never; children?: ReactNode };

export function PhoneHandoff({ exposures, target, children }: HandoffProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const copy = strings.overview.quickSetup;
  const [choice, choose] = useState("");
  const apps = [
    ...new Set(exposures?.map((item) => item.scenario).filter(Boolean)),
  ].sort();
  const scenario = target ?? (apps.includes(choice) ? choice : "");
  const check = useQuery({
    queryKey: ["phone-address", scenario],
    enabled: !!scenario,
    queryFn: ({ signal }) => protectedAddress(scenario, signal),
    retry: false,
    refetchInterval: 60_000,
  });
  return (
    <Stack gap="md">
      {!target && (
        <Inline gap="md">
          {apps.length > 0 && (
            <Select
              value={scenario}
              aria-label={t(copy.localTitle)}
              onChange={(event) => choose(event.target.value)}
              options={[
                { value: "", label: t(copy.localTitle) },
                ...apps.map((value) => ({ value, label: value })),
              ]}
            />
          )}
          <Button
            variant="secondary"
            onClick={() =>
              void navigate(
                scenario
                  ? "/admin/settings?phone=" + encodeURIComponent(scenario)
                  : "/admin/settings",
              )
            }
          >
            {t(copy.open)}
          </Button>
        </Inline>
      )}
      {scenario && (
        <div aria-busy={check.isFetching}>
          {check.isFetching || check.isPending ? (
            t(copy.checking)
          ) : check.data && !check.error ? (
            <Inline align="center" gap="lg">
              <QRCodeSVG
                value={check.data}
                size={164}
                marginSize={4}
                title={t(copy.scan)}
              />
              <Stack gap="sm" style={{ overflowWrap: "anywhere", minWidth: 0 }}>
                <strong>{t(copy.scan)}</strong>
                <a href={check.data} target="_blank" rel="noreferrer">
                  {check.data}
                </a>
              </Stack>
            </Inline>
          ) : (
            <Stack gap="sm">
              <span role="status">{t(copy.unavailable)}</span>
              {children}
              {target && (
                <>
                  <a
                    className="underline"
                    href="https://one.dash.cloudflare.com/"
                    target="_blank"
                    rel="noreferrer"
                  >
                    {t(copy.protect)}
                  </a>
                  <Button
                    disabled={check.isFetching}
                    onClick={() => void check.refetch()}
                  >
                    {t(copy.recheck)}
                  </Button>
                </>
              )}
              <Button
                variant="secondary"
                onClick={() =>
                  void navigate(
                    "/exposure?scenario=" + encodeURIComponent(scenario),
                  )
                }
              >
                {t(copy.review)}
              </Button>
            </Stack>
          )}
        </div>
      )}
      <details>
        <summary>{t(copy.homeScreen)}</summary>
        <HomeScreenGuide appName={scenario || undefined} />
      </details>
    </Stack>
  );
}

export function DomainSteps() {
  const { t } = useTranslation();
  const copy = strings.overview.quickSetup;
  return (
    <ol className="list-decimal space-y-2 ps-6">
      <li>
        <a
          className="underline"
          href="https://developers.cloudflare.com/fundamentals/setup/manage-domains/add-site/"
          target="_blank"
          rel="noreferrer"
        >
          {t(copy.addDomain)}
        </a>
      </li>
      <li>
        <a
          className="underline"
          href="https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/get-started/create-remote-tunnel/"
          target="_blank"
          rel="noreferrer"
        >
          {t(copy.createTunnel)}
        </a>
      </li>
      <li>{t(copy.remoteBody)}</li>
    </ol>
  );
}
