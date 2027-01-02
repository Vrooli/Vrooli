import { LOCAL } from "../api/answer";
import { useApi } from "../api/context";
import { t } from "../i18n";
import { useWorld } from "./useWorld";

/** Why nothing can be changed. At this computer there is a way to go on, and it is said. */
export function useLookOnly(): string {
  const { target } = useApi();
  const { data } = useWorld();
  return target === LOCAL ? t("change.lookOnlyHere", { product: data?.productName || t("change.thisPage") }) : t("change.lookOnly");
}
