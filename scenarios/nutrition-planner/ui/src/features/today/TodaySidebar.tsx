import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { listInventoryEvents } from "../../api/inventory";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatCurrency, formatDate, formatList } from "../../i18n/format";
import { NoochIcon } from "../../nooch/icons";
import { checkoutEstimate, isOutstanding, pickupGroup } from "../groceries/shoppingLine";
import { weeklyShoppingQuery } from "../groceries/shoppingQuery";
import { latestStockLots } from "../offline/revalidateActualDrafts";
import "./todaySidebar.css";

type Marker = { name: string; minute?: number; eaten: boolean };
const position = (minute: number) => `${minute / 1440 * 100}%`;

export function EatingStrip({ opens, closes, now, meals, format }: {
  opens: number; closes: number; now: number; meals: Marker[]; format: (minute: number) => string;
}) {
  const windows = opens < closes ? [[opens, closes] as const] : [[0, closes] as const, [opens, 1440] as const];
  return <div className="today-strip" dir="ltr">
    <div className="fstrip">
      {windows.map(([start, end]) => <i key={start} className="f-eat" style={{ left: position(start), width: position(end - start) }} />)}
      {meals.map(({ name, minute, eaten }, index) => minute !== undefined &&
        <i key={index} className={eaten ? "f-meal on" : "f-meal"} style={{ left: position(minute) }} title={name + " · " + format(minute)} />)}
      <i className="f-now" style={{ left: position(now) }} />
    </div>
    <div className="row between xs mut2 tnum">
      <span>{format(0)}</span><span>{format(Math.min(opens, closes))}</span><span>{format(Math.max(opens, closes))}</span><span>{format(0)}</span>
    </div>
  </div>;
}

export function TodayShoppingCard({ workspaceId, day }: { workspaceId: string; day: string }) {
  const { t } = useTranslation();
  const copy = strings.today.board;
  const { data: lines } = useQuery({ ...weeklyShoppingQuery(workspaceId, day), enabled: Boolean(workspaceId) });
  const { data: soon } = useQuery({
    queryKey: ["today", "use-soon", workspaceId, day],
    enabled: Boolean(workspaceId), retry: false, staleTime: 60_000,
    queryFn: async () => {
      const lots = latestStockLots(await listInventoryEvents(workspaceId));
      const upcoming = [...lots.values()].filter(item => {
        if (item.amountMode === "out" || item.kind === "purchase_reversal") return false;
        const days = (Date.parse(item.bestBeforeDate) - Date.parse(day)) / 86400000;
        return item.useSoon || (days >= 0 && days <= 3);
      });
      return upcoming.sort((a, b) => (a.bestBeforeDate || "9999").localeCompare(b.bestBeforeDate || "9999"))[0] ?? null;
    },
  });
  const outstanding = lines?.filter(isOutstanding) ?? [];
  const buy = outstanding.filter(line => pickupGroup(line) === "toBuy" || line.manual);
  const check = outstanding.length - buy.length;
  const labels = buy.slice(0, 5).map(line => line.label);
  const estimate = checkoutEstimate(buy);
  const [amount, currency] = estimate?.split(" ") ?? [];
  const cost = amount && currency && Number.isFinite(Number(amount)) ? formatCurrency(Number(amount), currency) : undefined;
  const title = !lines ? t(strings.today.openGroceries) : !buy.length ? t(copy.buyNone)
    : buy.length === 1 ? t(copy.buyOne) : t(copy.buyWeek, { count: buy.length });
  const bestBefore = soon?.bestBeforeDate && new Date(soon.bestBeforeDate + "T12:00:00");
  const item = soon && lines?.find(line => line.key === "ingredient:" + soon.itemId)?.label;
  return <section className="card pad rise today-shop" aria-label={t(strings.today.ready)}>
    <Link className="row between" to="/groceries">
      <span className="h">{title}</span>
      <span className="row sm mut tnum">{cost && t(copy.approximate, { cost })}<NoochIcon name="chevr" size={14} /></span>
    </Link>
    {!!labels.length && <p className="sm mut">{formatList(labels, { type: "unit" })}{buy.length > 5 && <> {t(copy.moreItems, { count: buy.length - 5 })}</>}</p>}
    {check > 0 && <Link className="chip warn" to="/groceries#checkPantry"><NoochIcon name="eye" size={14} />{t(copy.checkKitchen, { count: check })}</Link>}
    {soon && <Link className="row sm today-use-soon" to="/kitchen">
      <NoochIcon name="leaf" size={17} /><span><b>{item ?? soon.itemId}</b> · {bestBefore && Number.isFinite(bestBefore.getTime())
        ? t(strings.kitchen.bestBeforeValue, { date: formatDate(bestBefore, { month: "short", day: "numeric" }) })
        : t(strings.kitchen.useSoon)}</span>
    </Link>}
    {!lines && <Link className="chip" to={`/groceries?fromDate=${day}&toDate=${day}`}>{t(strings.today.checkIngredients)}</Link>}
  </section>;
}
