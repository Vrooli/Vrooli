import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { ArrowLeft, Check, Copy, Loader2, Radio, Server } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import { strings } from "../../consts/strings";
import { machineTestID } from "./testids";
import type { IssuedCode, JoinRequest } from "../../api/machines";
import { humanAge, humanCountdown } from "./age";
import { MachineSetup } from "./MachineSetup";

interface AddMachineProps {
  requests: JoinRequest[];
  code: IssuedCode | null;
  issuing: boolean;
  onIssueCode: () => void;
  onReview: (request: JoinRequest) => void;
  onBack: () => void;
  /**
   * The control plane's own interface, resolved by the server against this
   * browser's origin. Empty when it could not be located — the handoff link is
   * then not rendered at all, because a link that cannot work is worse than an
   * absent one.
   */
  controlPlaneConsoleUrl: string;
  onOnboardingFinished?: (nodeID: string, desktop: boolean) => void;
}

function groupCode(code: string): string {
  return (code.match(/.{1,4}/g) ?? [code]).join(" ");
}

function JoinCode({
  code,
  issuing,
  onIssueCode,
}: {
  code: IssuedCode | null;
  issuing: boolean;
  onIssueCode: () => void;
}) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const [now, setNow] = useState(Date.now);
  const remaining = code ? Math.max(0, Math.ceil((code.expiresAt - now) / 1000)) : 0;
  const expired = remaining === 0;
  useEffect(() => {
    if (!code || expired) return;
    const update = () => {
      setNow(Date.now());
    };
    update();
    const timer = window.setInterval(update, 1000);
    document.addEventListener("visibilitychange", update);
    return () => {
      document.removeEventListener("visibilitychange", update);
      window.clearInterval(timer);
    };
  }, [code, expired]);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => {
      setCopied(false);
    }, 2000);
    return () => {
      window.clearTimeout(timer);
    };
  }, [copied]);

  if (!code || expired) {
    return (
      <>
        {code && (
          <p role="status" className="text-sm">
            {t(strings.machines.codeExpired)}
          </p>
        )}
        <Button data-testid="machines-issue-code" onClick={onIssueCode} disabled={issuing}>
          {issuing ? <Loader2 className="me-1.5 h-4 w-4 animate-spin" aria-hidden /> : null}
          {issuing ? t(strings.machines.issuingCode) : t(strings.machines.issueCode)}
        </Button>
      </>
    );
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-3">
        <code
          data-testid="machines-join-code"
          className={`select-all break-all rounded-lg border px-3 py-2 font-mono text-sm tracking-[0.12em] border-wc-accent/40 bg-wc-accent/10 text-wc-text-primary`}
        >
          {groupCode(code.code)}
        </code>
        <button
          type="button"
          data-testid="machines-copy-code"
          onClick={() => {
            // Clipboard access is absent in insecure contexts, so the button
            // must simply do nothing rather than throw.
            if (Date.now() >= code.expiresAt || !navigator.clipboard) return;
            void navigator.clipboard
              .writeText(code.code)
              .then(() => {
                setCopied(true);
              })
              .catch(() => {
                setCopied(false);
              });
          }}
          className="inline-flex min-h-11 items-center gap-1.5 rounded-lg border border-wc-default px-3 text-xs font-medium text-wc-text-secondary transition hover:border-wc-accent hover:text-wc-text-primary"
        >
          {copied ? (
            <Check className="h-3.5 w-3.5" aria-hidden />
          ) : (
            <Copy className="h-3.5 w-3.5" aria-hidden />
          )}
          {copied ? t(strings.machines.copied) : t(strings.machines.copy)}
        </button>
      </div>
      <p
        data-testid="machines-code-expiry"
        data-expired={expired ? "true" : "false"}
        className="text-xs text-wc-text-faint"
      >
        {t(strings.machines.codeSingleUse, { expiry: humanCountdown(remaining) })}
      </p>
    </div>
  );
}

function ListeningList({
  requests,
  onReview,
}: {
  requests: JoinRequest[];
  onReview: (request: JoinRequest) => void;
}) {
  const { t } = useTranslation();
  return (
    <section className="space-y-2">
      <h4 className="text-[11px] font-semibold uppercase tracking-[0.14em] text-wc-text-faint">
        {t(strings.machines.listening)}
      </h4>
      {requests.length === 0 ? (
        <p
          data-testid="machines-listening-empty"
          className="rounded-xl border border-dashed border-wc-default bg-wc-surface-base/40 px-4 py-5 text-center text-xs leading-5 text-wc-text-faint"
        >
          {t(strings.machines.listeningEmpty)}
        </p>
      ) : (
        <ul className="space-y-2">
          {requests.map((request) => (
            <li
              key={request.id}
              data-testid={`machines-listening-${machineTestID(request.id)}`}
              className="flex flex-wrap items-center gap-3 rounded-xl border border-wc-default bg-wc-surface-input px-4 py-3"
            >
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium text-wc-text-primary">
                  {request.name}
                </span>
                <span className="mt-0.5 block truncate text-xs text-wc-text-faint">
                  {[
                    request.os,
                    request.arch,
                    request.endpoint,
                    t(strings.machines.askedToJoin, { age: humanAge(request.requestedAgeSeconds) }),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </span>
              <Button
                size="sm"
                shape="square"
                data-testid={`machines-listening-review-${machineTestID(request.id)}`}
                onClick={() => {
                  onReview(request);
                }}
              >
                {t(strings.machines.review)}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <p className="text-xs leading-5 text-wc-text-faint">{t(strings.machines.onlyYourAccount)}</p>
    </section>
  );
}

function PairingIllustration() {
  return (
    <svg aria-hidden="true" viewBox="0 0 340 126" className="mx-auto w-full max-w-sm">
      <ellipse cx="170" cy="112" rx="156" ry="6" fill="currentColor" opacity=".06" />
      <path d="M74 85h22l4 24H70z" fill="#749889" />
      <path d="M58 110h54" stroke="#3f635b" strokeWidth="5" strokeLinecap="round" />
      <rect x="14" y="8" width="142" height="86" rx="11" fill="#204943" />
      <rect x="20" y="14" width="130" height="74" rx="6" fill="#b1e3d3" />
      <circle cx="107" cy="47" r="20" fill="#fff4c9" />
      <path d="M20 66Q40 33 82 61T150 50V85H20Z" fill="#509c86" />
      <path d="M20 53C70 90 90 51 150 84H20Z" fill="#206758" />
      <rect x="201" y="31" width="117" height="79" rx="10" fill="#254840" />
      <rect x="207" y="37" width="105" height="66" rx="5" fill="#ffdfa6" />
      <circle cx="242" cy="65" r="16" fill="#fff5cf" />
      <path d="M207 88Q243 49 268 73T312 63V103H207Z" fill="#e8936f" />
      <path d="M207 92Q248 75 312 92V103H207Z" fill="#9d5655" />
      <path d="M188 104H330L323 112H195Z" fill="#749889" />
      <path d="M132 64H224" stroke="#2c8870" strokeWidth="4" strokeLinecap="round" strokeDasharray="1 8" />
      <circle cx="178" cy="64" r="18" fill="#148065" stroke="#f6faf7" strokeWidth="4" />
      <g className="motion-safe:animate-pulse" stroke="white" strokeWidth="3" strokeLinecap="round">
        <path d="M171 64h14M178 57v14" />
      </g>
    </svg>
  );
}

export default function AddMachine(props: AddMachineProps) {
  const {
    requests,
    code,
    issuing,
    onIssueCode,
    onReview,
    onBack,
    onOnboardingFinished,
    controlPlaneConsoleUrl,
  } = props;
  const { t } = useTranslation();
  const copy = strings.machines;
  const [door, setDoor] = useState("network");
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="mx-auto grid w-full max-w-2xl gap-3 px-5 pt-4">
        <div className="flex items-center gap-2">
          <IconButton
            data-testid="machines-add-back"
            onClick={onBack}
            aria-label={t(copy.back)}
            shape="rounded"
          >
            <ArrowLeft aria-hidden />
          </IconButton>
          <h2 className="text-lg font-semibold text-wc-text-primary">{t(copy.addTitle)}</h2>
        </div>
        <Tabs
          variant="segmented"
          ariaLabel={t(copy.addTitle)}
          active={door}
          onChange={setDoor}
          itemTestId={(item) => "machines-door-" + item}
          items={[
            { id: "network", label: t(copy.doorNetwork), icon: <Radio size={16} aria-hidden /> },
            { id: "server", label: t(copy.doorServer), icon: <Server size={16} aria-hidden /> },
          ]}
        />
      </div>
      {door === "network" ? (
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className="mx-auto grid w-full max-w-2xl gap-6 p-5">
            {requests.length === 0 && <PairingIllustration />}
            <div className="grid justify-items-center gap-3 text-center">
              <p className="max-w-sm text-base font-semibold text-balance">{t(copy.networkBody)}</p>
              <p className="max-w-sm text-sm leading-5 text-pretty text-wc-text-muted">
                {t(copy.networkFallbackBody)}
              </p>
              <JoinCode key={code?.expiresAt} code={code} issuing={issuing} onIssueCode={onIssueCode} />
            </div>
            <ListeningList requests={requests} onReview={onReview} />
          </div>
        </div>
      ) : (
        <MachineSetup consoleUrl={controlPlaneConsoleUrl} onDone={onOnboardingFinished} />
      )}
    </div>
  );
}
