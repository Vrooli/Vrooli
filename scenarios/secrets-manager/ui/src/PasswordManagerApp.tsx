import { Walkthrough } from "./features/setup/Walkthrough";
import { SharedItems, VaultEntry } from "./features/setup/VaultEntry";
import { needsWalkthrough, dismissWalkthrough } from "./features/setup/walkthroughPreference";
import { ManagePasskeys, PasskeyUnlock } from "./features/setup/Passkeys";
import { useShortcut } from "./hooks/useShortcut";
import { FirstUse, EmergencyControls, PairDevice } from "./features/setup/Devices";
import { PlanetScene } from "./features/picture/PlanetScene";
import { useConfirmation } from "./features/asking/confirmationContext";
import { ConfirmationProvider } from "./features/asking/Confirmation";
import { AgentsPage } from "./features/agents/AgentsPage";
import { CheckupPage } from "./features/checkup/CheckupPage";
import { FindPalette } from "./features/find/FindPalette";
import { HomePage } from "./features/home/HomePage";
import { useCallback, useRef, useEffect, useMemo, useState } from "react";
import { Bot, House, KeyRound, Lock, Plus, Search, Settings, ShieldCheck, Wrench } from "lucide-react";
import { useLocation, useNavigate } from "react-router-dom";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider, useToastActions } from "@vrooli/react-component-library/ToastManager/1";
import {
  createGrant,
  createVaultItem,
  createVaultExport,
  exportAudit,
  redeemVaultExport,
  getVaultStatus,
  listVaultItems,
  lockVault,
  revealVaultItem,
  setConfiguredOwnerToken,
  createSource,
  type EnrollmentStatus,
  getEnrollmentStatus,
  startPersonalVault,
  registerPasswordPrompt,
  hasPersonalSession,
  restoreVaultItem,
  type Source,
  trashVaultItem,
  unlockVault,
  type VaultItem,
} from "./lib/passwordManagerApi";
import { getAudit, type AuditEvent } from "./lib/passwordManagerApi";
import { buildStarPicture } from "./features/picture/picture";
import { useCredentialInventory } from "./lib/useCredentialInventory";
import { PassersBy } from "./features/passers/PassersBy";
import { usePassers } from "./features/passers/usePassers";
import {
  getAuthorizationSettings,
  getAccessSummary,
  exitEveryoneOut,
  type AuthorizationMode,
} from "./lib/passwordManagerApi";
import { productName, privateService } from "./lib/product";
import { VaultPage } from "./features/inventory/VaultPage";
import { CreateItemModal, EditItemModal } from "./features/inventory/ItemForms";
import { AccessPage } from "./features/asking/AccessPage";
import { ActivityPage } from "./features/timeline/ActivityPage";
import { SourcesPage } from "./features/settings/SourcesPage";
import { RecoveryPage } from "./features/settings/RecoveryPage";
import { SettingsPage } from "./features/settings/SettingsPage";
import { LoginModal, TokenModal } from "./features/setup/SignIn";
import { ErrorBoundaryNotice } from "./components/ui/ErrorBoundaryNotice";

export type PasswordManagerPageId =
  | "home"
  | "vault"
  | "access"
  | "agents"
  | "checkup"
  | "activity"
  | "recovery"
  | "sources"
  | "settings";
type Page = PasswordManagerPageId;

const publicPages: Record<Page, [string, string]> = {
  home: ["Home", "Review access requests"],
  vault: ["Passwords", "View private passwords"],
  agents: ["Agents", "Manage agent rules"],
  access: ["Access", "Review access requests"],
  checkup: ["Checkup", "Check private passwords"],
  activity: ["Timeline", "View vault activity"],
  settings: ["Settings", "Manage vault settings"],
  recovery: ["Recovery", "Manage backups"],
  sources: ["Sources", "Manage sources"],
};

function PasswordManagerContent({
  initialPage = "vault",
  proof,
  setProof,
  missing,
  setMissing,
}: {
  initialPage?: Page;
  proof: boolean;
  missing: boolean;
  setMissing: (value: boolean) => void;
  setProof: (required: boolean) => void;
}) {
  const confirm = useConfirmation();
  const [passkeysEnabled, setPasskeysEnabled] = useState(false);
  const [mode, setMode] = useState<AuthorizationMode>();
  const passkeysAvailable = privateService && proof && mode !== "open" && passkeysEnabled;
  const [focusAgent, setFocusAgent] = useState("");
  const epoch = useRef(0);
  const [onboarding, setOnboarding] = useState(false);
  const [tour, setTour] = useState(needsWalkthrough);
  const [plain, setPlain] = useState(() => {
    try {
      return localStorage.getItem("pher-picture") === "plain";
    } catch {
      return false;
    }
  });
  const [inside, setInside] = useState(0);
  const [entry, setEntry] = useState<EnrollmentStatus | "offline" | "checking">();
  const signedOut = !!entry;
  const [keyMissing, setKeyMissing] = useState(false);
  const [offline, setOffline] = useState(false);
  useEffect(() => {
    document.title = productName;
  }, []);

  const toast = useToastActions();
  const location = useLocation();
  const navigate = useNavigate();
  const state: unknown = location.state;
  const target = state && typeof state === "object" && "requestId" in state ? state.requestId : undefined;
  const requestId = new URLSearchParams(location.hash.slice(1)).get("request")
    ?? (typeof target === "string" ? target : "");
  const routePage = pageFromPath(location.pathname) || initialPage;
  const [page, setPage] = useState<Page>(routePage);
  const [items, setItems] = useState<VaultItem[]>([]);
  const [events, setEvents] = useState<AuditEvent[]>([]);
  const [auditIntegrity, setAuditIntegrity] = useState<"verified" | "unknown" | "tampered">("unknown");
  const [status, setStatus] = useState<"locked" | "unlocked" | "loading">("loading");
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<VaultItem | null>(null);
  const [editing, setEditing] = useState<VaultItem | null>(null);
  const [challenge, setChallenge] = useState<"page" | "add" | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [showToken, setShowToken] = useState(false);
  const [showLogin, setShowLogin] = useState(false);
  const [ownerToken, setOwnerToken] = useState("");
  const [error, setError] = useState("");
  // "At your door": how many agents are waiting, shown on every page so an ask
  // is impossible to miss. A locked vault still reports the count, never names.
  const [atDoor, setAtDoor] = useState(0);
  // Find: the design's sheet, open from anywhere with "/" or Ctrl/Cmd-K.
  const [findOpen, setFindOpen] = useState(false);
  // Passers-by: ten plain things, one at a time, on Home and behind everything.
  const passers = usePassers();
  // Login names for the replay's lines, so a step reads "GitHub", not an id.
  const itemNames = useMemo(() => new Map(items.map((entry) => [entry.id, entry.name])), [items]);

  useEffect(() => {
    setPage(routePage);
    setChallenge(null);
  }, [routePage]);

  const goToPage = useCallback(
    (next: Page) => {
      if (next !== "agents") setFocusAgent("");
      if (next !== "vault") setSelected(null);
      setChallenge(null);
      setPage(next);
      // The design's landing is Home; the vault keeps its own address.
      navigate(next === "vault" ? "/vault" : next === "home" ? "/" : `/${next}`);
    },
    [navigate],
  );

  const clearPrivate = useCallback(() => {
    epoch.current++;
    document.querySelector("dialog.proof")?.dispatchEvent(new Event("cancel"));
    setFocusAgent("");
    setOwnerToken("");
    setSelected(null);
    setEditing(null);
    setItems([]);
    setEvents([]);
    setFindOpen(false);
    setShowCreate(false);
    setQuery("");
    setStatus("locked");
  }, []);
  // The host credential inventory, read once here so the orrery star on the
  // Passwords page and Home show the same full credential set.
  const { rows: credentials } = useCredentialInventory();
  const star = useMemo(
    () =>
      buildStarPicture(
        items.filter((item) => item.name.toLowerCase().includes(query.toLowerCase())),
        credentials,
      ),
    [items, query, credentials],
  );
  const refresh = useCallback(async function refresh(connecting = false, resume = true): Promise<void> {
    const current = ++epoch.current;
    try {
      setError("");
      const vaultStatus = await getVaultStatus();
      const settings =
        privateService && vaultStatus.status === "locked"
          ? vaultStatus.open
            ? { mode: "open" as const }
            : undefined
          : await getAuthorizationSettings().catch(() => undefined);
      if (current !== epoch.current) return;
      setEntry(undefined);
      setKeyMissing(vaultStatus.key_available === false);
      setMode(settings?.mode);
      const { hostname, protocol } = window.location;
      const eligible = hostname === "localhost" ||
        (protocol === "https:" && !hostname.includes(":") && !/^[0-9.]+$/.test(hostname));
      setPasskeysEnabled(eligible && !!vaultStatus.passkeys_available);
      setMissing(settings?.mode !== "open" && vaultStatus.passphrase_configured === false);
      setProof(settings?.mode !== "open" && !!vaultStatus.passphrase_configured);
      if (vaultStatus.status === "locked") {
        clearPrivate();
        return;
      }
      const [itemResponse, auditResponse] = await Promise.all([listVaultItems(), getAudit()]);
      if (current !== epoch.current) return;
      setStatus(vaultStatus.status);
      setItems(itemResponse.items || []);
      setEvents(auditResponse.events || []);
      setAuditIntegrity(auditResponse.integrity || "unknown");
    } catch (caught) {
      if (current !== epoch.current) return;
      const message = caught instanceof Error ? caught.message : "Couldn’t reach this computer.";
      const needsIdentity = !privateService && caught instanceof Error && "status" in caught && caught.status === 401;
      setMode(undefined);
      setMissing(false);
      setKeyMissing(false);
      setAtDoor(0);
      setInside(0);
      setOffline(false);
      clearPrivate();
      if (!needsIdentity) {
        setEntry("offline");
        setError(message);
        return;
      }
      setConfiguredOwnerToken("");
      setEntry(previous => previous ?? "checking");
      const lockedEpoch = epoch.current;
      try {
        const enrollment = await getEnrollmentStatus();
        if (lockedEpoch !== epoch.current) return;
        if (resume && (enrollment.personal_entry === "resume" || enrollment.personal_entry === "open")) {
          try {
            await startPersonalVault({action: enrollment.personal_entry === "open" ? "open" : "skip"});
            if (lockedEpoch === epoch.current) await refresh(false, false);
            return;
          } catch {
            if (lockedEpoch !== epoch.current) return;
          }
        }
        setEntry(enrollment);
        if (connecting) setError("That sign-in didn’t work. Check your code or account and try again.");
      } catch {
        if (lockedEpoch !== epoch.current) return;
        setEntry("offline");
      }
    }
  }, [clearPrivate, setProof, setMissing]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  // The count is fetched separately from the vault/items/audit load, and its
  // failure is not fatal: a locked vault still shows "at your door" when it can.
  useEffect(() => {
    if (signedOut || status === "loading") return;
    let active = true;
    const load = () => {
      if (document.hidden || (privateService && status !== "unlocked")) return;
      void getAccessSummary()
        .then((view) => {
          if (!active) return;
          setAtDoor(view.pending_asks);
          setInside(view.inside_agents ?? view.open_sessions);
          setOffline(false);
        })
        .catch(() => { if (active) setOffline(true); });
    };
    load();
    const timer = setInterval(load, 6000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [page, status, signedOut]);

  // "/" or Ctrl/Cmd-K opens Find from anywhere; Escape closes it. When the
  // caret is already in a field, "/" types a slash instead of opening Find.
  useShortcut((event) => {
    if (onboarding || challenge) return;
    const target = event.target as HTMLElement | null;
    const typing = Boolean(
      target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable),
    );
    if ((event.key === "k" || event.key === "K") && (event.metaKey || event.ctrlKey)) {
      event.preventDefault();
      setFindOpen(true);
      return;
    }
    if (event.key === "/" && !typing) {
      event.preventDefault();
      setFindOpen(true);
      return;
    }
    if (event.key === "Escape") {
      setFindOpen(false);
    }
  });

  useEffect(() => {
    if (status !== "unlocked") return;
    const check = () => {
      if (document.hidden) return;
      void getVaultStatus()
        .then((v) => {
          if (v.status === "locked") clearPrivate();
        })
        .catch((error: unknown) => {
          clearPrivate();
          if (error instanceof Error && "status" in error && error.status === 401) void refresh();
        });
      void getAuthorizationSettings()
        .then((a) => {
          if (a.mode !== mode) void refresh();
        })
        .catch(() => undefined);
    };
    const id = window.setInterval(check, 12000);
    document.addEventListener("visibilitychange", check);
    return () => {
      clearInterval(id);
      document.removeEventListener("visibilitychange", check);
    };
  }, [clearPrivate, status, refresh, mode]);
  const run = async (action: () => Promise<unknown>, success: string) => {
    try {
      setError("");
      await action();
      toast.push({ title: success, tone: "success" });
      await refresh();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The operation failed.");
    }
  };

  const saveToken = () => {
    setConfiguredOwnerToken(ownerToken);
    setShowToken(false);
    setOwnerToken("");
    void refresh(true);
  };

  const unlocked = status === "unlocked";
  const checking = status === "loading" || entry === "checking";
  useEffect(() => {
    if (!unlocked || !challenge) return;
    if (challenge === "add") setShowCreate(true);
    setChallenge(null);
  }, [unlocked, challenge]);
  const enrollment = typeof entry === "object" ? entry : undefined;
  const entryStep = entry === "offline" ? "offline"
    : keyMissing || enrollment?.key_available === false ? "key"
    : enrollment?.personal_entry === "unlock" || enrollment?.personal_entry === "open" ? "unlock"
    : enrollment?.personal_entry || missing ? "create"
    : enrollment ? "external" : "unlock";
  const skipped = unlocked && !privateService && missing;
  const setPassword = async (passphrase: string) => {
    await startPersonalVault({action: "create", passphrase});
    await refresh();
    toast.push({ title: "Vault password saved", tone: "success" });
  };
  const beginTour = () => {
    setChallenge(null);
    setOnboarding(true);
    setError("");
    goToPage("home");
  };
  const skip = async () => {
    beginTour();
    if (entryStep !== "create") return;
    try {
      await startPersonalVault({action: "skip"});
      await refresh();
    } catch {
      // The walkthrough uses fictional data and never grants vault access.
      setError("Your vault is unavailable. Try again to start saving logins.");
    }
  };
  const submitEntry = async (passphrase: string) => {
    if (entryStep === "create") {
      await startPersonalVault({action: "create", passphrase});
      beginTour();
    } else if (enrollment?.personal_entry === "unlock" || enrollment?.personal_entry === "open") {
      await startPersonalVault({action: "unlock", passphrase});
    } else {
      await run(() => unlockVault("personal", passphrase), "Unlocked");
      return;
    }
    await refresh();
  };
  const passkeys = passkeysAvailable ? (
    <ManagePasskeys onSignedOut={() => {
      clearPrivate();
      toast.push({ title: "Passkey removed.", tone: "success" });
    }} />
  ) : null;
  const mainPages = [
    ["home", "Home", House],
    ["vault", "Passwords", KeyRound],
    ["agents", "Agents", Bot],
    ["checkup", "Checkup", Wrench],
    ["activity", "Timeline", ShieldCheck],
  ] as const;
  const open = (next: string, id?: string) => {
    if (next === "vault") setSelected(items.find((item) => item.id === id) ?? null);
    if (next === "agents") setFocusAgent(id || "");
    goToPage(next as Page);
  };
  const answer = (id: string) => {
    navigate("/access", { state: { requestId: id } });
  };
  const picture = (
    <HomePage
      onFinishTour={tour ? () => { dismissWalkthrough(); setTour(false); } : undefined}
      focusAgent={focusAgent}
      setup={privateService && page === "home" ? <FirstUse open={open} passkeys={passkeys} /> : null}
      items={items}
      unlocked={unlocked}
      plain={plain}
      revision={atDoor}
      skyOnly={page !== "home"}
      credentials={credentials}
      onOpenPage={open}
      onAnswer={answer}
      onAdd={() => setShowCreate(true)}
    />
  );
  return (
    <div className="pm-app" data-experience-page={page} data-onboarding={onboarding || undefined}>
      <header className="mast" data-experience-region="navigation-shell">
        <button className="brand" onClick={() => open("home")}>
          <i aria-hidden />
          {productName}
        </button>
        {!onboarding && (
          <>
            <nav aria-label="Primary navigation">
              {mainPages.map(([id, label, Icon]) => (
                <button
                  key={id}
                  aria-label={label}
                  aria-current={page === id ? "page" : undefined}
                  onClick={() => {
                    setSelected(null);
                    open(id);
                  }}
                >
                  <Icon size={21} />
                  {label}
                  {id === "home" && atDoor > 0 && <b>{atDoor}</b>}
                </button>
              ))}
            </nav>
            <div className="tools">
              <button data-testid="nav-find" aria-label="Find" onClick={() => setFindOpen(true)}>
                <Search size={18} />
                <span>Find anything　/</span>
              </button>
              <button aria-label="Add" onClick={() => unlocked ? setShowCreate(true) : setChallenge("add")}>
                <Plus size={19} />
              </button>
              <button aria-label="Settings" onClick={() => open("settings")}>
                <Settings size={18} />
              </button>
              {unlocked && (skipped ? (
                <button aria-label="Set vault password" onClick={() => open("settings")}><KeyRound size={18}/></button>
              ) : <button
                aria-label="Lock now"
                data-testid="vault-lock"
                onClick={() =>
                  void run(async () => {
                    await lockVault();
                    clearPrivate();
                  }, "Locked")
                }
              >
                <Lock size={18} />
              </button>)}
            </div>
          </>
        )}
      </header>
      {mode === "open" && (
        <button className="warning" onClick={() => open("settings")}>
          Open for testing · Anyone can read and change everything
        </button>
      )}
      {unlocked && page !== "home" && page !== "access" && atDoor > 0 && (
        <button className="alarm" data-testid="at-your-door" onClick={() => answer("")}>
          {atDoor} at your door · Answer
        </button>
      )}
      {!onboarding && error && <ErrorBoundaryNotice message={error} actionLabel="Retry" onAction={() => void refresh()} />}
      <main
        key={page}
        className="pm-main"
        data-experience-region="routed-page"
        data-experience-surface="routed-page"
        data-experience-state={status === "loading" ? "loading" : error ? "error" : "ready"}
      >
        {onboarding ? (
          <Walkthrough plain={plain} finish={() => {
            setOnboarding(false);
            dismissWalkthrough();
            setTour(false);
          }} />
        ) : challenge && checking ? (
          <h1>Checking your vault…</h1>
        ) : !unlocked && !challenge ? (
          <>
            <section className={checking ? "sheet" : "sheet locked"} data-page={page}>
              <h1>{publicPages[page][0]}</h1>
              <SharedItems />
              {entryStep === "offline" && <RclButton onClick={() => void refresh()}>Try again</RclButton>}
              {entryStep === "key" && <p>Your vault key is missing</p>}
              <RclButton className="button-primary" onClick={() => {
                if (page === "home") goToPage("access");
                else setChallenge("page");
              }}>{publicPages[page][1]}</RclButton>
              {!checking && !signedOut && !missing && !keyMissing && (privateService ? (
                <>
                  <EmergencyControls />
                  <details><summary>Link this browser or recover access</summary><PairDevice /></details>
                </>
              ) : (
                <details>
                  <summary>Agent access · {inside} inside</summary>
                  <p data-testid="locked-counts">{atDoor} waiting · {inside} inside</p>
                  <p>Sending everyone out stops current access. Agents will have to ask again.</p>
                  <RclButton data-testid="locked-everyone-out" className="button-danger"
                    onClick={() => void run(exitEveryoneOut, "Everyone out")}>
                    Send everyone out
                  </RclButton>
                  {offline && <p role="status">Can’t reach your computer. It may be asleep.</p>}
                </details>
              ))}
              <RclButton onClick={beginTour}>Take the tour</RclButton>
            </section>
            <PlanetScene model={star} plain={plain} onOpenPage={open} />
          </>
        ) : !unlocked ? (
          <VaultEntry
            key={entryStep}
            step={entryStep}
            needsPassword={!!enrollment || (proof && mode !== "open")}
            login={entryStep === "external" && enrollment?.member_configured ? () => setShowLogin(true) : undefined}
            token={entryStep === "external" && (enrollment?.owner_token_configured || enrollment?.enrolled) ? () => setShowToken(true) : undefined}
            retry={refresh}
            submit={submitEntry}
            skip={skip}
          >
            {passkeysAvailable && <PasskeyUnlock onUnlocked={refresh} />}
            <RclButton onClick={() => setChallenge(null)}>Cancel</RclButton>
          </VaultEntry>
        ) : page === "home" ? (
          picture
        ) : (
          <>
            <div className="sheet" data-page={page}>
              {page === "vault" && (
                <VaultPage
                  revision={atDoor}
                  onAnswer={answer}
                  experienceState="ready"
                  items={items}
                  query={query}
                  onQueryChange={setQuery}
                  selected={selected}
                  onSelect={setSelected}
                  onBack={() => {
                    setSelected(null);
                    void refresh();
                  }}
                  locked={status !== "unlocked"}
                  onCreate={() => setShowCreate(true)}
                  onReveal={(item) =>
                    void confirm("Show " + item.name)
                      .then((pass) => revealVaultItem(item.id, [], "personal", pass))
                      .then((result) => {
                        setSelected((active) =>
                          active?.id === item.id
                            ? { ...item, ...({ __revealed: result.fields } as Partial<VaultItem>) }
                            : active,
                        );
                        toast.push({ title: "Shown for this session", tone: "success" });
                      })
                      .catch((caught) =>
                        setError(caught instanceof Error ? caught.message : "Reveal failed."),
                      )
                  }
                  onEdit={async (item) => {
                    try {
                      const current = epoch.current;
                      const result = await revealVaultItem(
                        item.id,
                        [],
                        "personal",
                        await confirm("Edit " + item.name),
                      );
                      if (current !== epoch.current) return;
                      setEditing({ ...item, ...({ __revealed: result.fields } as Partial<VaultItem>) });
                    } catch (caught) {
                      setError(caught instanceof Error ? caught.message : "Edit preparation failed.");
                    }
                  }}
                  onTrash={(item) =>
                    void run(async () => {
                      await trashVaultItem(item.id);
                      setSelected(null);
                    }, "Moved to bin")
                  }
                />
              )}

              {page === "agents" && <RclButton onClick={() => answer("")}>Access</RclButton>}
              {page === "access" && (
                <AccessPage
                  passkeysAvailable={passkeysAvailable}
                  onChange={refresh}
                  revision={atDoor}
                  requestId={requestId}
                  items={items}
                  unlocked={status === "unlocked"}
                  addLogin={() => setShowCreate(true)}
                  onCreate={(input) => void run(() => createGrant(input), "Access saved")}
                />
              )}
              {page === "agents" && (
                <AgentsPage
                  focusAgent={focusAgent}
                  items={items}
                  itemNames={itemNames}
                  onAnswer={answer}
                  revision={atDoor}
                />
              )}
              {page === "checkup" && (
                <CheckupPage
                  items={items}
                  onChanged={refresh}
                  itemNames={itemNames}
                  onOpenItem={(id) => {
                    const item = items.find((entry) => entry.id === id);
                    if (item) {
                      setSelected(item);
                      goToPage("vault");
                    }
                  }}
                />
              )}
              {page === "activity" && (
                <ActivityPage
                  onAnswer={answer}
                  events={events}
                  itemNames={itemNames}
                  integrity={auditIntegrity}
                  onExport={() =>
                    void run(async () => {
                      const bundle = await exportAudit();
                      const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json" });
                      const link = document.createElement("a");
                      link.href = URL.createObjectURL(blob);
                      link.download = "vault-activity-export.json";
                      link.click();
                      URL.revokeObjectURL(link.href);
                    }, "Metadata-only activity export downloaded")
                  }
                />
              )}
              {page === "recovery" && (
                <RecoveryPage
                  onExport={(format) =>
                    void run(
                      async () => {
                        const handle = await createVaultExport(
                          format,
                          "personal",
                          [],
                          format === "plaintext" ? await confirm("Download readable passwords") : undefined,
                        );
                        const bundle = await redeemVaultExport(handle);
                        const blob = new Blob([JSON.stringify(bundle, null, 2)], {
                          type: "application/json",
                        });
                        const link = document.createElement("a");
                        link.href = URL.createObjectURL(blob);
                        link.download = `vault-export-${format}.json`;
                        link.click();
                        URL.revokeObjectURL(link.href);
                      },
                      `${format === "native" ? "Encrypted" : "Plaintext"} export downloaded`,
                    )
                  }
                  onRestore={(id) => run(() => restoreVaultItem(id), "Restored")}
                  onChanged={refresh}
                />
              )}
              {page === "sources" && (
                <SourcesPage onCreate={(input) => void run(() => createSource(input), "Source registered")} />
              )}
              {page === "settings" && (
                <SettingsPage
                  replayTour={() => { setTour(true); open("home"); }}
                  passkeys={passkeys}
                  onMode={(value) => {
                    setMode(value);
                    void refresh();
                  }}
                  plain={plain}
                  onToggle={() => {
                    try {
                      localStorage.setItem("pher-picture", plain ? "planets" : "plain");
                    } catch {
                      /* Local preference cannot persist here. */
                    }
                    setPlain(!plain);
                  }}
                  open={open}
                  passers={passers}
                  onSetPassword={skipped ? setPassword : undefined}
                  onLogin={() => setShowLogin(true)}
                  onToken={() => setShowToken(true)}
                />
              )}
            </div>
            {page === "vault" ? <PlanetScene closeUp model={star} plain={plain} onOpenPage={open} /> : picture}
          </>
        )}
      </main>
      {unlocked && showCreate && (
        <CreateItemModal
          onImport={() => {
            setShowCreate(false);
            open("recovery");
          }}
          onClose={() => setShowCreate(false)}
          onCreated={async (input) => {
            await createVaultItem(input);
            setShowCreate(false);
            toast.push({ title: "Saved", tone: "success" });
            await refresh();
          }}
        />
      )}
      {unlocked && editing && (
        <EditItemModal
          item={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            setSelected(null);
            void refresh();
            toast.push({ title: "Saved your changes", tone: "success" });
          }}
        />
      )}
      {showToken && (
        <TokenModal
          value={ownerToken}
          onChange={setOwnerToken}
          onSubmit={saveToken}
          onClose={() => setShowToken(false)}
        />
      )}
      {showLogin && (
        <LoginModal
          onClose={() => setShowLogin(false)}
          onConnected={() => {
            setShowLogin(false);
            void refresh(true);
          }}
        />
      )}
      <FindPalette
        open={findOpen}
        items={items}
        onClose={() => setFindOpen(false)}
        onPickLogin={(id) => {
          const item = items.find((entry) => entry.id === id);
          if (item) {
            setSelected(item);
          }
          goToPage("vault");
        }}
        onPickPage={(target) => goToPage(target as Page)}
      />
      {!onboarding && unlocked && page === "home" && <PassersBy passers={passers} />}
    </div>
  );
}

export function PasswordManagerApp(props: { initialPage?: PasswordManagerPageId } = {}) {
  const [proof, setProof] = useState(false);
  const [missing, setMissing] = useState(false);
  return (
    <ToastManagerProvider>
      <ConfirmationProvider
        required={proof}
        setupRequired={missing && hasPersonalSession()}
        registerPrompt={registerPasswordPrompt}
        onPasswordSet={() => { setProof(true); setMissing(false); }}
      >
        <PasswordManagerContent {...props} proof={proof} setProof={setProof} missing={missing} setMissing={setMissing} />
      </ConfirmationProvider>
      <Toast />
    </ToastManagerProvider>
  );
}

function pageFromPath(pathname: string): PasswordManagerPageId | null {
  const path = pathname.replace(/\/+$/, "") || "/";
  if (path === "/") return "home";
  if (path === "/vault") return "vault";
  const page = path.slice(1) as PasswordManagerPageId;
  return ["home", "access", "agents", "checkup", "activity", "recovery", "sources", "settings"].includes(page)
    ? page
    : null;
}
