import { Moon, Sun } from "lucide-react";
import { useTranslation } from "../i18n";
import { LocaleSelect } from "../components/LocaleSelect";
import { strings } from "../consts/strings";
import { useTheme } from "../theme/useTheme";

export function VisitorControls() {
  const { t } = useTranslation();
  const { resolved, setTheme } = useTheme();
  const next = resolved === "dark" ? "light" : "dark";
  const Icon = next === "light" ? Sun : Moon;
  const label = t(strings.access.theme, { theme: t(strings.theme.choice[next]) });
  return (
    <div className="utilities row">
      <LocaleSelect compact />
      <button className="icon ghost" aria-label={label} title={label} onClick={() => setTheme(next)}>
        <Icon size={20} aria-hidden />
      </button>
    </div>
  );
}
