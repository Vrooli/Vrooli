import { getProxyInfo } from "@vrooli/api-base";
import { Check, Plus } from "lucide-react";
import { useState } from "react";

import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useTheme } from "../../theme/ThemeProvider";

import { kitchenScene } from "./equipmentArtwork";

type EquipmentSceneProps = { selected: boolean; disabled: boolean; toggleCooktop: () => void };

export function EquipmentScene({ selected, disabled, toggleCooktop }: EquipmentSceneProps) {
  const { t } = useTranslation();
  const { resolved } = useTheme();
  const [failed, setFailed] = useState<string>();
  const base = getProxyInfo()?.primary?.path?.replace(/\/$/, "") ?? "";
  const url = `${base}${kitchenScene[resolved].src}`;
  const hasPhoto = failed !== url;

  return <figure className="kitchen-equipment-scene">
    <div className="kitchen-equipment-photo">
      {hasPhoto ? <>
        <img src={url} width={kitchenScene.width} height={kitchenScene.height}
          decoding="async" alt={t(strings.kitchenScene.alt)} onError={() => setFailed(url)} />
        <button type="button" className="kitchen-cooktop-hotspot" aria-pressed={selected}
          aria-label={t(strings.kitchenScene.action)} disabled={disabled} onClick={toggleCooktop}>
          {selected ? <Check size={16} aria-hidden="true" /> : <Plus size={16} aria-hidden="true" />}
          {t(strings.kitchenScene.cooktop)}
        </button>
      </> : <p role="status">{t(strings.kitchenScene.unavailable)}</p>}
    </div>
    <figcaption>{t(strings.kitchenScene.caption)}</figcaption>
  </figure>;
}
