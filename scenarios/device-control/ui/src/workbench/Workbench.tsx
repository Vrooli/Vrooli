import { selectors } from "@/consts/selectors";
import { lazy, Suspense } from "react";
import { useSearchParams } from "react-router-dom";
import { Loading } from "@/components/Feedback";
import "./workbench.css";

const ReleaseEditor = lazy(() => import("./ReleaseEditor"));
const Library = lazy(() => import("./Library"));
const CaseSuite = lazy(() => import("./CaseSuite"));
const Editor = lazy(() => import("./Editor"));
const Runs = lazy(() => import("./Runs"));
const Schedules = lazy(() => import("./Schedules"));

export default function Workbench({ page }: { page: "library" | "runs" | "schedules" }) {
  const [params] = useSearchParams();
  const editor = ["program", "new", "workflow", "asset"].find(k => params.has(k));
  const section = page === "library" && editor ? "editor" : page;
  return <div className="wb" data-testid={selectors.pages[section]}><Suspense fallback={<Loading />}>
    {page === "runs" ? <Runs /> : page === "schedules" ? <Schedules /> :
      params.has("release") ? <ReleaseEditor key={params.toString()} /> :
      params.has("suite") ? <CaseSuite key={params.get("suite")} /> : editor ? <Editor key={editor + "-" + (params.get(editor) ?? "")} /> : <Library />}
  </Suspense></div>;
}
