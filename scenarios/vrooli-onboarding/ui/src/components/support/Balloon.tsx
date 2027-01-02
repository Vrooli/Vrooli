import { useBalloon, useBalloonSeen } from "../../hooks/useSupport";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { BalloonPicture } from "../pieces/icons";
import { Press } from "../pieces/controls";
import { Words } from "../pieces/words";

/** The whole advertisement. */
export function Balloon() {
  const { passing, ride, never } = useBalloon();
  useScene({ balloon: passing || undefined });
  useBalloonSeen(passing);
  if (!passing) return null;
  return (
    <div className="arow balloon">
      <button type="button" className="row" onClick={ride}><BalloonPicture /><Words name={t("balloon.title")} note={t("balloon.hint")} /></button>
      <Press look="quiet" small onClick={never}>{t("balloon.never")}</Press>
    </div>
  );
}
