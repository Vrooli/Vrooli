import type { AppDetail } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useApp } from "../../hooks/useLibrary";
import { isHere } from "../../lib/apps";
import { t } from "../../i18n";
import { Back, Loaded, Title } from "../pieces/words";
import { BeforeYouAdd } from "./BeforeYouAdd";
import { InsideApp } from "./InsideApp";

/** One address per app. What stands there depends on whether the app lives here yet. */
export function AppScreen({ id }: { id: string }) {
  const query = useApp(id);
  return <Loaded query={query}>{({ detail }) => <One detail={detail} />}</Loaded>;
}

function One({ detail }: { detail?: AppDetail }) {
  if (!detail?.app) return <><Back to="/apps">{t("nav.apps")}</Back><Title>{t("app.unknown")}</Title></>;
  return isHere(detail.app) ? <InsideApp detail={detail} app={detail.app} /> : <BeforeYouAdd detail={detail} app={detail.app} />;
}
