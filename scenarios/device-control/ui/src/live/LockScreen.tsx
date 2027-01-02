import { useState } from "react";
import { createPortal } from "react-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { LoaderCircle, LockKeyhole, Moon } from "lucide-react";
import { lockable, surfaceKey, surfacesKey, wake, type Surface } from "../api/surfaces";
import { DeviceControlApiError } from "../api/client";
import { Failure } from "../components/Feedback";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { UnlockSetup, type UnlockReason } from "./UnlockSetup";

// Answers the API gives when a locked device needs its owner to save a code.
const repairs: Record<string, UnlockReason> = { unlock_required: "required", unlock_rejected: "rejected" };

// A connected phone or TV with its screen off or locked has nothing to show.
// The device picture says so and carries the one step that brings it back.
// A lock that needs a code opens the setup sheet instead of failing.
export function LockScreen({ surface }: { surface: Surface }) {
  const { t } = useTranslation();
  const { live, inventory } = strings;
  const query = useQueryClient();
  const { id } = surface;
  const [setup, setSetup] = useState<UnlockReason | "change">();
  const ready = useMutation({
    mutationFn: () => wake(id),
    onSuccess: (next) => query.setQueryData(surfaceKey(id), next),
    onError: (error) => {
      const repair = error instanceof DeviceControlApiError && lockable(surface) ? repairs[error.code] : undefined;
      if (repair) setSetup(repair);
    },
    onSettled: () =>
      Promise.all([surfaceKey(id), surfacesKey].map((queryKey) => query.invalidateQueries({ queryKey }))),
  });
  const locked = surface.lock_state === "locked";
  // The sheet belongs to the page, not to the drawn device it was opened from.
  const dialog =
    setup &&
    createPortal(
      <UnlockSetup surface={surface} reason={setup === "change" ? undefined : setup} close={() => setSetup(undefined)} />,
      document.body,
    );
  if (surface.availability !== "ready" || surface.driver !== "idle") return dialog || null;
  if (!locked && surface.screen_state !== "off") return dialog || null;
  const Icon = ready.isPending ? LoaderCircle : locked ? LockKeyhole : Moon;
  return (
    <div className="lock-screen" data-state={locked ? "locked" : "asleep"}>
      <p role="status">
        <span className="lock-glyph">
          <Icon size={22} className={ready.isPending ? "spin" : undefined} aria-hidden />
        </span>
        <strong>{t(ready.isPending ? (locked ? live.unlocking : live.waking) : locked ? inventory.locked : inventory.asleep)}</strong>
      </p>
      {surface.can_prepare ? (
        <button
          className="primary"
          data-testid={selectors.pages.wake}
          disabled={ready.isPending}
          onClick={() => ready.mutate()}
        >
          {t(locked ? live.unlock : live.wake)}
        </button>
      ) : (
        locked && <small>{t(live.unlockHint)}</small>
      )}
      {surface.can_prepare && lockable(surface) && (
        <button
          className="ghost"
          data-testid={selectors.pages.unlockMethod}
          disabled={ready.isPending}
          onClick={() => setSetup("change")}
        >
          {t(live.unlockMethod)}
        </button>
      )}
      {!setup && !(ready.error instanceof DeviceControlApiError && repairs[ready.error.code] && lockable(surface)) && (
        <Failure error={ready.error} />
      )}
      {dialog}
    </div>
  );
}
