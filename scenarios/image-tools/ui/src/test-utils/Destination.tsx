import { useLocation } from "react-router-dom";

export function Destination() {
  const { pathname, search, hash } = useLocation();
  return <output>{pathname + search + hash}</output>;
}
