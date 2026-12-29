import type { App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useState } from "react";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { t } from "../../i18n";
import { Act } from "../pieces/controls";

/** Reset one app's saved data. Keeping a copy is the default; losing it needs a separate explicit choice. */
export function ResetData({ app, disabled }: { app: App; disabled?: boolean }) {
  const { ask, mayChange } = useChange();
  const [open, setOpen] = useState(false);
  const [deleteData, setDeleteData] = useState(false);
  const { name, id } = app;
  if (!mayChange) return null;
  if (!open) {
    return <Act look="quiet" disabled={disabled} onPress={() => { setOpen(true); setDeleteData(false); }}>{t("reset.start")}</Act>;
  }
  return (
    <div className="rows" role="group" aria-label={t("reset.start")}>
      <p className="fine">{t("reset.hint", { name })}</p>
      <div className="acts">
        <Act look="main" disabled={disabled} onPress={() => { void ask([wish.reset(id)], t("reset.kept", { name })); }}>{t("reset.keep")}</Act>
        <button type="button" className="textbutton" disabled={disabled} onClick={() => { setOpen(false); setDeleteData(false); }}>{t("reset.cancel")}</button>
      </div>
      <label>
        <input type="checkbox" checked={deleteData} disabled={disabled} onChange={(event) => { setDeleteData(event.target.checked); }} />
        {t("reset.deleteConsent", { name })}
      </label>
      <div className="acts">
        <Act look="quiet" disabled={disabled || !deleteData} onPress={() => { void ask([wish.reset(id, true)], t("reset.deleted", { name })); }}>{t("reset.delete")}</Act>
      </div>
    </div>
  );
}
