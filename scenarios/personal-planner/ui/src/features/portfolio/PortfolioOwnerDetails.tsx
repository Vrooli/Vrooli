import type { PortfolioOwnerWorkItem } from "../../api/portfolioRead";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { portfolioOwnerLink } from "./portfolioOwnerDetails";

export function PortfolioOwnerDetails({ item }: { item: PortfolioOwnerWorkItem }) {
  const { t } = useTranslation();
  const copy = strings.portfolioOwnerWork;
  const link = portfolioOwnerLink(item);
  return link
    ? <p><a href={link} target="_blank" rel="noopener noreferrer">{t(copy.openOwnerItem)}</a></p>
    : <p>{t(copy.ownerRouteUnresolved)}</p>;
}
