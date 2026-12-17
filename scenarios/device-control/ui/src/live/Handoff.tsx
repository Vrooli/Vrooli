import { temporaryAndroid, type Surface } from "../api/surfaces";
import { AgentInstructions, BrowserInstructions } from "../components/AgentInstructions";
import { Sheet } from "../components/Feedback";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { ConnectionDetails } from "../devices/DeviceDetails";
import { useTranslation } from "../i18n";
import { matchesRequest, matchesTurn, type AgentTurn, type TurnRequest } from "./agentTurn";
import type { Control } from "./useControl";

export type Review =
  | { kind: "share"; request: TurnRequest }
  | { kind: "take"; turn: AgentTurn }
  | { kind: "handoff"; turn?: AgentTurn };

function ReviewedRun({ id }: { id: string }) {
  const { t } = useTranslation();
  return (
    <div className="item stack tight">
      <small>{t(strings.guest.run)}</small>
      <bdi>{id}</bdi>
    </div>
  );
}

function AccessGuide({ surface }: { surface: Surface }) {
  const { t } = useTranslation();
  if (surface.kind === "browser") return <BrowserInstructions />;
  if (surface.kind === "desktop" && surface.capabilities.includes("request-turn"))
    return (
      <>
        <p>{t(strings.live.desktopAccess)}</p>
        <AgentInstructions instructions={t(strings.live.desktopGuide, { command: "device-control agent attach host-desktop" })} />
      </>
    );
  const android =
    surface.device?.strategy_id === "android-adb" ||
    surface.device?.transports?.some((transport) => transport.strategy_id === "android-adb");
  if (android && surface.capabilities.includes("input") && surface.capabilities.includes("frame"))
    return (
      <>
        <p>{t(strings.live.personalAccess)}</p>
        <AgentInstructions instructions={t(strings.live.personalGuide)} />
      </>
    );
  return <p>{t(strings.live.noSharing)}</p>;
}

interface Props {
  surface: Surface;
  control: Control;
  review: Review;
  status: string;
  canTake: boolean;
  close: () => void;
}

export function Handoff({ surface, control, review, status, canTake, close }: Props) {
  const { t } = useTranslation();
  const { busy, mine } = control;
  if (review.kind === "share") {
    const { request } = review;
    return (
      <Sheet title={t(strings.guest.requested)} close={close}>
        <div className="stack">
          <ReviewedRun id={request.run_id} />
          {!matchesRequest(surface, request) || (mine && !surface.capabilities.includes("share")) ? (
            <p role="alert">{t(strings.guest.expired)}</p>
          ) : (
            <>
              <p>{t(surface.kind === "desktop" ? strings.live.desktopAccess : strings.guest.access)}</p>
              {control.recording ? (
                <p>{t(strings.guest.stopRecording)}</p>
              ) : !mine ? (
                <p>{t(strings.guest.requestHint)}</p>
              ) : (
                <button
                  className="primary"
                  data-testid={selectors.pages.approveGuest}
                  disabled={!control.enabled}
                  onClick={() => {
                    control.approveTurn(request);
                    close();
                  }}
                >
                  {t(surface.kind === "desktop" ? strings.live.desktopReview : strings.guest.approve)}
                </button>
              )}
            </>
          )}
          <button onClick={close}>{t(strings.common.cancel)}</button>
        </div>
      </Sheet>
    );
  }

  const { turn } = review;
  const current = turn && matchesTurn(surface, turn);
  if (review.kind === "take") {
    return (
      <Sheet title={t(strings.live.confirmTake)} close={close}>
        <div className="stack">
          <ReviewedRun id={review.turn.runID} />
          {!current && <p role="alert">{t(strings.live.turnChanged)}</p>}
          <button
            className="primary"
            disabled={!current || !canTake}
            onClick={() => {
              control.acquire(review.turn);
              close();
            }}
          >
            {t(strings.live.control)}
          </button>
        </div>
      </Sheet>
    );
  }

  return (
    <Sheet title={t(strings.detail.permissions)} close={close}>
      <div className="stack">
        <strong>{status}</strong>
        <p>{t(strings.settings.release)}</p>
        {!turn &&
          (temporaryAndroid(surface) ? (
            <>
              <p>{t(strings.guest.invite)}</p>
              {/^emulator-avd-[a-f0-9]{32}$/.test(surface.id) && (
                <AgentInstructions
                  instructions={t(strings.guest.guide, {
                    command: "device-control agent attach " + surface.id,
                  })}
                />
              )}
            </>
          ) : (
            <AccessGuide surface={surface} />
          ))}
        {turn && <ReviewedRun id={turn.runID} />}
        {turn && !current && <p role="alert">{t(strings.live.turnChanged)}</p>}
        {mine && turn?.driver === "human" && (
          <button
            className="primary"
            disabled={!current || !!busy}
            onClick={() => {
              control.resume(turn);
              close();
            }}
          >
            {t(strings.live.return)}
          </button>
        )}
        {mine && (
          <button
            disabled={busy === "return"}
            onClick={() => {
              control.finish();
              close();
            }}
          >
            {t(strings.live.release)}
          </button>
        )}
        <details>
          <summary>{t(strings.inventory.details)}</summary>
          <ConnectionDetails surface={surface} />
        </details>
      </div>
    </Sheet>
  );
}
