import { useState } from "react";
import { BrowserRouter } from "react-router-dom";
import { getProxyInfo } from "@vrooli/api-base";
import { PairUpload } from "../photos/BringIn";
import { Home } from "./Home";

export function AppRouter() {
  const [hash] = useState(() => window.location.hash);
  if (hash.startsWith("#pair=")) return <PairUpload hash={hash} />;
  const base = (getProxyInfo()?.primary.path || "/").replace(/\/$/, "");
  return (
    <BrowserRouter basename={base || "/"}>
      <Home />
    </BrowserRouter>
  );
}
