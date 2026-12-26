import type { ReactNode } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { Icon } from "./Icon";

/** Right-hand drawer (bottom sheet on phone): header row, close, scrolling body. */
export function Drawer({ head, closing, onClose, children, label }: { head?: ReactNode; closing?: boolean; onClose: () => void; children: ReactNode; label: string }) {
  const { t } = useTranslation();
  return (
    <div className={`glass strong drawer${closing ? " closing" : ""}`} role="dialog" aria-label={label}>
      <div className="dh">
        {head}
        <span className="spacer" />
        <button type="button" className="iconbtn sm bare" aria-label={t(strings.observatory.common.close)} onClick={onClose}><Icon name="x" /></button>
      </div>
      <div className="db">{children}</div>
    </div>
  );
}
