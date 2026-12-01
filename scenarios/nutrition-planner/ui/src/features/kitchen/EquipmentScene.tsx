import { getProxyInfo } from "@vrooli/api-base";
import { Check, ChevronRight, Plus } from "lucide-react";
import { useState } from "react";

import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useTheme } from "../../theme/themeContext";

import { kitchenScene } from "./equipmentArtwork";
import "./equipment-scene.css";

type EquipmentSceneProps = { selected: boolean; disabled: boolean } & (
  | { showCooktop: () => void; toggleCooktop?: never }
  | { toggleCooktop: () => void; showCooktop?: never }
);

export function EquipmentScene({ selected, disabled, showCooktop, toggleCooktop }: EquipmentSceneProps) {
  const { t } = useTranslation();
  const { resolved } = useTheme();
  const [failed, setFailed] = useState<string>();
  const base = getProxyInfo()?.primary.path?.replace(/\/$/, "") ?? "";
  const url = `${base}${kitchenScene[resolved].src}`;
  const hasPhoto = failed !== url;
  const MarkerIcon = selected ? Check : showCooktop ? ChevronRight : Plus;

  return <figure className="kitchen-equipment-scene">
    <div className="kitchen-equipment-photo">
      {hasPhoto ? <>
        <img src={url} width={kitchenScene.width} height={kitchenScene.height}
          decoding="async" alt={t(strings.kitchenScene.alt)} onError={() => setFailed(url)} />
        <button type="button" className="kitchen-cooktop-hotspot" data-selected={selected}
          aria-label={t(showCooktop ? strings.kitchenScene.viewTile : strings.kitchenScene.action)}
          aria-pressed={toggleCooktop ? selected : undefined} disabled={disabled} onClick={showCooktop ?? toggleCooktop}>
          <MarkerIcon size={16} aria-hidden="true" />
          {t(strings.kitchenScene.cooktop)}
        </button>
      </> : <p role="status">{t(strings.kitchenScene.unavailable)}</p>}
    </div>
    <figcaption>{t(strings.kitchenScene.caption)}</figcaption>
  </figure>;
}
