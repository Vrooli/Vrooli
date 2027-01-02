import { useEffect, useRef } from "react";
import { Navigate, useLocation, useNavigate } from "react-router-dom";
import { calendarAddress, readCalendarHandoff } from "../../model/nutritionHandoff";
import { useOverlays } from "../../state/overlays";

/** Old Plan addresses (Nutrition Planner's links) land on Calendar with every handoff field intact. */
export function PlanRedirect({ path }: { path: "plan" | "meal-block" }) {
  const { search, hash } = useLocation();
  return <Navigate to={calendarAddress(path, search, hash)} replace />;
}

/** Calendar opens what its address carries: a Nutrition Planner proposal, or an accepted event to review. */
export function useHandoffDrawer() {
  const { pathname, search, hash } = useLocation();
  const navigate = useNavigate();
  const { drawer, openDrawer } = useOverlays();
  // Only a new address opens a drawer; the drawer opening or closing must not re-run this.
  const openKey = useRef<string | null>(null);
  openKey.current = drawer?.kind === "nutrition" ? drawer.key : null;
  useEffect(() => {
    const { proposal, error } = readCalendarHandoff(search, hash);
    if (proposal || error) {
      const key = proposal?.key ?? `invalid:${error}`;
      if (openKey.current !== key) openDrawer({ kind: "nutrition", key });
      return;
    }
    const params = new URLSearchParams(search);
    const event = params.get("event");
    if (!event) return;
    // A one-off review link: open the event and drop it from the address.
    openDrawer({ kind: "event", id: `event:${event}` });
    params.delete("event");
    void navigate({ pathname, search: params.size ? `?${params.toString()}` : "", hash }, { replace: true });
  }, [search, hash, pathname, openDrawer, navigate]);
}
