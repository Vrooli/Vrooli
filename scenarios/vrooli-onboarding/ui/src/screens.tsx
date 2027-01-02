import type { ReactNode } from "react";
import type { Place } from "./components/layout/AppShell";
import { AppScreen } from "./components/apps/AppScreen";
import { SourceInstall } from "./components/apps/SourceInstall";
import { GitSource } from "./components/apps/GitSource";
import { ChangedHere } from "./components/apps/ChangedHere";
import { YourApps } from "./components/apps/YourApps";
import { ChangeScreen } from "./components/change/ChangeScreen";
import { PlanScreen } from "./components/change/PlanScreen";
import { Updates } from "./components/change/Updates";
import { AboutComputer } from "./components/computers/AboutComputer";
import { Bring, BringFrom } from "./components/computers/Bring";
import { Computers } from "./components/computers/Computers";
import { Gone } from "./components/computers/Gone";
import { Invite } from "./components/computers/Invite";
import { Join, JoinWords } from "./components/computers/Join";
import { KnockScreen } from "./components/computers/Knock";
import { MoveApp, MoveScreen } from "./components/computers/MoveApp";
import { Door } from "./components/first/Door";
import { FirstPlan } from "./components/first/FirstPlan";
import { LookAround } from "./components/first/LookAround";
import { Wants } from "./components/first/Wants";
import { Home } from "./components/home/Home";
import { NeedsYou } from "./components/home/NeedsYou";
import { JobForm } from "./components/jobs/JobForm";
import { JobRun } from "./components/jobs/JobRun";
import { SameAgain } from "./components/jobs/SameAgain";
import { MoreApps } from "./components/more/MoreApps";
import { Parts } from "./components/parts/Parts";
import { Keys } from "./components/keys/Keys";
import { KeyStore } from "./components/keys/KeyStore";
import { OneKey } from "./components/keys/OneKey";
import { PasteKey } from "./components/keys/Paste";
import { WhoMay } from "./components/keys/WhoMay";
import { AdvancedSetup } from "./components/rules/AdvancedSetup";
import { CopySetup } from "./components/rules/CopySetup";
import { Guards, OneGuard } from "./components/rules/Guards";
import { Leaving } from "./components/rules/Leaving";
import { Past } from "./components/rules/Past";
import { FullSetup } from "./components/rules/FullSetup";
import { Platform } from "./components/rules/Platform";
import { Ways } from "./components/rules/Ways";
import { Recovery } from "./components/rules/Recovery";
import { Rules } from "./components/rules/Rules";
import { Sheet } from "./components/rules/Sheet";
import { Terminal } from "./components/rules/Terminal";
import { Lost } from "./components/places/Lost";
import { Account } from "./components/support/Account";
import { Support, Thanks } from "./components/support/Support";
import { WorldScreen } from "./components/world/WorldScreen";
import { isFromHome, match } from "./lib/router";

type Params = Record<string, string>;

export interface Screen {
  /** Its address. ":id" makes another screen for each id, ":part" only opens another part of the same one. */
  path: string;
  /** Its name in the window title, as a key of the copy. */
  title: string;
  /** Which of the five places is lit, if any. An app belongs to where you came from. */
  place?: Place | ((from?: string) => Place);
  wide?: boolean;
  /** Part of the first day: no way round it yet, so no places to go to. */
  first?: boolean;
  /** Its words stand in the sky, without a card. */
  sky?: boolean;
  show(params: Params): ReactNode;
}

const homeOrApps = (from?: string): Place => (isFromHome(from) ? "home" : "apps");

/** Every screen there is. A new one is one line here. */
export const SCREENS: Screen[] = [
  { path: "/", title: "nav.home", place: "home", show: () => <Home /> },
  { path: "/welcome", title: "title.welcome", first: true, sky: true, show: () => <Door /> },
  { path: "/welcome/look", title: "title.look", first: true, sky: true, show: () => <LookAround /> },
  { path: "/welcome/want", title: "title.want", first: true, show: () => <Wants /> },
  { path: "/welcome/plan", title: "title.firstPlan", first: true, show: () => <FirstPlan /> },
  { path: "/welcome/ways", title: "title.ways", first: true, sky: true, show: () => <Ways first /> },
  { path: "/welcome/ways/windows", title: "title.managed", first: true, show: () => <Platform back="/welcome/ways" /> },
  { path: "/welcome/ways/full", title: "title.fullSetup", first: true, show: () => <FullSetup back="/welcome/ways" /> },
  { path: "/welcome/ways/advanced", title: "title.advancedSetup", first: true, wide: true, show: () => <AdvancedSetup back="/welcome/ways" first /> },
  { path: "/needs/:id", title: "title.needs", place: "home", show: ({ id = "" }) => <NeedsYou id={id} /> },
  { path: "/apps", title: "title.apps", place: "apps", wide: true, show: () => <YourApps /> },
  { path: "/apps/more", title: "title.more", place: "apps", show: () => <MoreApps /> },
  { path: "/apps/parts", title: "title.parts", place: "apps", show: () => <Parts /> },
  { path: "/apps/parts/:part", title: "title.parts", place: "apps", show: ({ part }) => <Parts open={part} /> },
  { path: "/apps/source", title: "title.source", place: "apps", show: () => <SourceInstall /> },
  { path: "/apps/git", title: "title.gitSource", place: "apps", show: () => <GitSource /> },
  { path: "/app/:id", title: "title.app", place: homeOrApps, show: ({ id = "" }) => <AppScreen id={id} /> },
  { path: "/app/:id/job", title: "title.job", place: homeOrApps, show: ({ id = "" }) => <JobForm appId={id} /> },
  { path: "/jobs/:id", title: "title.job", place: "home", show: ({ id = "" }) => <JobRun id={id} /> },
  { path: "/jobs/:id/again", title: "title.again", place: "home", show: () => <SameAgain /> },
  { path: "/app/:id/move", title: "title.move", place: "computers", show: ({ id = "" }) => <MoveApp appId={id} /> },
  { path: "/app/:id/update", title: "title.changedHere", place: "rules", show: ({ id = "" }) => <ChangedHere id={id} /> },
  { path: "/updates", title: "title.updates", place: "rules", show: () => <Updates /> },
  { path: "/plan", title: "title.plan", place: "apps", show: () => <PlanScreen /> },
  { path: "/changes/:id", title: "title.change", place: "apps", show: ({ id = "" }) => <ChangeScreen id={id} /> },
  { path: "/world", title: "title.world", wide: true, show: () => <WorldScreen /> },
  { path: "/support", title: "title.support", show: () => <Support /> },
  { path: "/support/thanks", title: "title.support", show: () => <Thanks /> },
  { path: "/account", title: "title.account", place: "rules", show: () => <Account /> },
  { path: "/keys", title: "nav.keys", place: "keys", show: () => <Keys /> },
  { path: "/keys/new", title: "title.pasteKey", place: "keys", show: () => <PasteKey /> },
  { path: "/keys/store", title: "title.keyStore", place: "keys", show: () => <KeyStore /> },
  { path: "/keys/who", title: "title.who", place: "keys", show: () => <WhoMay /> },
  { path: "/keys/:logicalId+/:field", title: "title.key", place: "keys", show: ({ logicalId = "", field = "" }) => <OneKey logicalId={logicalId} field={field} /> },
  { path: "/rules", title: "nav.rules", place: "rules", wide: true, show: () => <Rules /> },
  { path: "/rules/computer", title: "title.guards", place: "rules", show: () => <Guards /> },
  { path: "/rules/computer/:id", title: "title.guards", place: "rules", show: ({ id = "" }) => <OneGuard name={id} /> },
  { path: "/rules/ways", title: "title.ways", place: "rules", show: () => <Ways /> },
  { path: "/rules/platform", title: "title.managed", place: "rules", show: () => <Platform /> },
  { path: "/rules/full", title: "title.fullSetup", place: "rules", show: () => <FullSetup /> },
  { path: "/rules/advanced", title: "title.advancedSetup", place: "rules", wide: true, show: () => <AdvancedSetup /> },
  { path: "/rules/recovery", title: "title.recovery", place: "rules", show: () => <Recovery /> },
  { path: "/rules/recovery/sheet", title: "title.sheet", place: "rules", show: () => <Sheet /> },
  { path: "/rules/terminal", title: "title.terminal", place: "rules", wide: true, show: () => <Terminal /> },
  { path: "/rules/copy", title: "title.copy", place: "rules", show: () => <CopySetup /> },
  { path: "/rules/leaving", title: "title.leaving", place: "rules", show: () => <Leaving /> },
  { path: "/changes", title: "title.past", place: "rules", show: () => <Past /> },
  { path: "/computers", title: "nav.computers", place: "computers", show: () => <Computers /> },
  { path: "/computer", title: "title.computer", place: "computers", show: () => <AboutComputer /> },
  { path: "/computers/new", title: "title.invite", place: "computers", show: () => <Invite /> },
  { path: "/computers/bring", title: "title.bring", place: "computers", show: () => <Bring /> },
  { path: "/computers/bring/:id", title: "title.bring", place: "computers", show: ({ id = "" }) => <BringFrom from={id} /> },
  { path: "/computers/join", title: "title.join", place: "computers", show: () => <Join /> },
  { path: "/computers/join/:id", title: "title.join", place: "computers", show: ({ id = "" }) => <JoinWords id={id} /> },
  { path: "/computers/knock/:id", title: "title.knock", place: "computers", show: ({ id = "" }) => <KnockScreen id={id} /> },
  { path: "/computers/:id", title: "title.computer", place: "computers", show: ({ id = "" }) => <AboutComputer id={id} /> },
  { path: "/computers/:id/gone", title: "title.gone", place: "computers", show: ({ id = "" }) => <Gone id={id} /> },
  { path: "/moves/:id", title: "title.move", place: "computers", show: ({ id = "" }) => <MoveScreen id={id} /> },
];

const LOST: Screen = { path: "", title: "title.lost", place: "home", show: () => <Lost /> };

export function screenFor(path: string): { screen: Screen; params: Params; key: string } {
  for (const screen of SCREENS) {
    const params = match(screen.path, path);
    // Keep the list in place while looking inside a part. Other addresses need fresh focus and form state.
    if (params) return { screen, params, key: screen.path === "/apps/parts/:part" ? "/apps/parts" : path };
  }
  return { screen: LOST, params: {}, key: "lost" };
}
