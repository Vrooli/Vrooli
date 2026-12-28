import { useQuery, useQueryClient, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Suspense, lazy, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { OperationState } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Operation } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { explain, useRecoverPresses } from './apply.js';
import type { ComputeClients } from './clients.js';
import type { Compute, PanelRequest, Place, ToastUndo } from './context.js';
import { ComputeContext, useCompute } from './context.js';
import type { Session } from './door.js';
import { createFormat } from './format.js';
import { usableLocale } from './locale.js';
import { PanelLoading, PanelShell } from './panel.js';
import { askTwice, keys, refresh, useComputers, useOperations } from './queries.js';
import { operationWhy } from './why.js';
import { wordsFor } from './words/index.js';

const PlanPanel = lazy(() => import('./panels/PlanPanel.js').then(m => ({ default: m.PlanPanel })));
const TaskPanel = lazy(() => import('./panels/TaskPanel.js').then(m => ({ default: m.TaskPanel })));
const EndPanel = lazy(() => import('./panels/EndPanel.js').then(m => ({ default: m.EndPanel })));
const ReceiptPanel = lazy(() => import('./panels/ReceiptPanel.js').then(m => ({ default: m.ReceiptPanel })));
const RescuePanel = lazy(() => import('./panels/RescuePanel.js').then(m => ({ default: m.RescuePanel })));
const StuckPanel = lazy(() => import('./panels/StuckPanel.js').then(m => ({ default: m.StuckPanel })));
const PeekPanel = lazy(() => import('./panels/PeekPanel.js').then(m => ({ default: m.PeekPanel })));
const ActivityPanel = lazy(() => import('./panels/ActivityPanel.js').then(m => ({ default: m.ActivityPanel })));
const SignInPanel = lazy(() => import('./panels/SignInPanel.js').then(m => ({ default: m.SignInPanel })));
const ConnectPanel = lazy(() => import('./panels/ConnectPanel.js').then(m => ({ default: m.ConnectPanel })));

type AppPanel = Extract<PanelRequest, { kind: 'app' }>;

function PanelBody({ panel, appPanel }: { panel: PanelRequest; appPanel?: ((panel: AppPanel) => ReactNode) | undefined }) {
  switch (panel.kind) {
    case 'plan': return <PlanPanel request={panel} />;
    case 'task': return <TaskPanel id={panel.id} startAt={panel.startAt} goOn={panel.goOn} />;
    case 'end': return <EndPanel computerId={panel.computerId} park={panel.park} />;
    case 'receipt': return <ReceiptPanel rentalId={panel.rentalId} />;
    case 'rescue': return <RescuePanel computerId={panel.computerId} />;
    case 'stuck': return <StuckPanel computerId={panel.computerId} />;
    case 'peek': return <PeekPanel computerId={panel.computerId} />;
    case 'connect': return <ConnectPanel />;
    case 'activity': return <ActivityPanel />;
    case 'sign-in': return <SignInPanel reason={panel.reason} />;
    case 'app': return appPanel?.(panel) ?? null;
  }
}

/** The panel an app with its own panels opens for a place, over what the person was doing. */
function panelFor(place: Place): AppPanel | undefined {
  switch (place.to) {
    case 'account': return { kind: 'app', name: 'account', id: place.providerId, option: place.permission };
    case 'watcher': return { kind: 'app', name: 'watcher' };
    case 'ask': return { kind: 'app', name: 'ask', id: place.operationId };
    default: return undefined;
  }
}

interface Toast {
  id: number;
  text: string;
  undo?: ToastUndo | undefined;
}

const TOAST_MS = 6000;
/** Long enough to read, find and press the button. */
const UNDO_MS = 12_000;

function ToastLine({ toast, onDone }: { toast: Toast | undefined; onDone: () => void }) {
  const { w, say } = useCompute();
  const client = useQueryClient();
  useEffect(() => {
    if (!toast) return;
    const timer = setTimeout(onDone, toast.undo ? UNDO_MS : TOAST_MS);
    return () => { clearTimeout(timer); };
  }, [toast, onDone]);
  const undo = toast?.undo;
  return (
    <div className="vc vc-toasts">
      <div role="status" aria-live="polite">{toast && <p className="vc-toast" key={toast.id}>{toast.text}</p>}</div>
      {undo && (
        <button
          type="button"
          className="vc-undo"
          onClick={() => {
            onDone();
            undo.undo().then(() => refresh(client)).catch((error: unknown) => { say(explain(error, w)); });
          }}
        >
          {w.common.undo}
        </button>
      )}
    </div>
  );
}

/** Says how each change ended, wherever the person is by then. */
function Announcer() {
  const { clients, say, w } = useCompute();
  const client = useQueryClient();
  const operations = useOperations().data?.operations;
  const computers = useComputers().data?.computers;
  const names = useRef(new Map<string, { name: string; provider: string }>());
  const open = useRef(new Map<string, Operation>());

  useEffect(() => {
    for (const c of computers ?? []) names.current.set(c.id, { name: c.name, provider: c.rental?.providerName || w.gate.provider });
  }, [computers, w]);

  useEffect(() => {
    if (!operations) return;
    const now = new Map(operations.map(operation => [operation.id, operation]));
    for (const [id, was] of open.current) {
      if (now.has(id)) continue;
      // Whoever answered an agent was told so there and then.
      if (was.state === OperationState.WAITING_FOR_ANSWER) {
        void refresh(client);
        continue;
      }
      clients.rental.getOperation({ ref: { case: 'id', value: id } }).then(({ operation }) => {
        void refresh(client);
        if (!operation) return;
        const { action } = operation.change ?? {};
        const { name, provider } = names.current.get(operation.computerId) ?? { name: action?.case === 'rent' ? action.value.name : '', provider: w.gate.provider };
        if (operation.state === OperationState.REFUSED) {
          say([w.end.refusedNow(name), operationWhy(operation, w, provider)].filter(Boolean).join(w.common.period));
          return;
        }
        if (operation.state !== OperationState.DONE) return;
        switch (operation.change?.action.case) {
          case 'rent': say(w.end.readyNow(name)); break;
          case 'endNow': say(w.end.gone(name, provider)); break;
          case 'park': say(w.end.parkedNow(name)); break;
          case 'bringBack': say(w.end.backNow(name)); break;
          case 'moveToSmaller': say(w.end.smallerNow(name)); break;
          case 'deleteLeftover': say(w.end.leftoverGone); break;
          case 'endAfterTasks': say(operation.change.action.value.park ? w.end.parkedNow(name) : w.end.gone(name, provider)); break;
          default: break;
        }
      }).catch(() => { void refresh(client); });
    }
    open.current = now;
  }, [operations, clients, client, say, w]);

  useRecoverPresses();
  return null;
}

const ownsEntry = (): boolean => {
  const state: unknown = window.history.state;
  return typeof state === 'object' && state !== null && 'computePanel' in state;
};

/** A phone's Back closes the panel instead of leaving the page. */
function useBackCloses(open: boolean, closeAll: () => void): void {
  const leaving = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => {
    if (!open) return;
    // Closing one panel and opening another at once keeps the same entry.
    clearTimeout(leaving.current);
    if (!ownsEntry()) {
      const before: unknown = window.history.state;
      window.history.pushState({ ...(typeof before === 'object' ? before : {}), computePanel: true }, '');
    }
    const onBack = () => { closeAll(); };
    window.addEventListener('popstate', onBack);
    return () => {
      window.removeEventListener('popstate', onBack);
      // Going somewhere else from a panel replaces this entry, and then there is nothing to take back.
      leaving.current = setTimeout(() => { if (ownsEntry()) window.history.back(); }, 0);
    };
  }, [open, closeAll]);
}

/** The page behind a panel stays where it is, and doesn't move sideways as its scrollbar goes. */
function useStillPage(open: boolean): void {
  useLayoutEffect(() => {
    if (!open) return;
    const { style, clientWidth } = document.documentElement;
    const before = { overflow: style.overflow, padding: style.paddingInlineEnd };
    const scrollbar = window.innerWidth - clientWidth;
    style.overflow = 'hidden';
    if (scrollbar > 0) style.paddingInlineEnd = `${String(scrollbar)}px`;
    return () => {
      style.overflow = before.overflow;
      style.paddingInlineEnd = before.padding;
    };
  }, [open]);
}

export interface ComputeProviderProps {
  clients: ComputeClients;
  /** A language tag such as "en-GB". It decides words, numbers, money and times. One that `Intl` can't read counts as its language. */
  locale: string;
  /** The person's own when left out. */
  timeZone?: string;
  clock?: () => Date;
  /** Goes to a page. With a panel open, replace the current history entry. */
  go: (place: Place, options: { replace: boolean }) => void;
  /** Draws the panels only this app has. */
  appPanel?: (panel: AppPanel) => ReactNode;
  /** Panels already open, for example from a link in a notice. */
  startWith?: readonly PanelRequest[];
  queryClient?: QueryClient;
  children: ReactNode;
}

const systemClock = () => new Date();
const TICK_MS = 20_000;

function Host({ clients, locale: wanted, timeZone, clock = systemClock, go, appPanel, startWith, children }: Omit<ComputeProviderProps, 'queryClient'>) {
  const [now, setNow] = useState(clock);
  const [panels, setPanels] = useState<{ id: number; panel: PanelRequest }[]>(() => (startWith ?? []).map((panel, id) => ({ id: -1 - id, panel })));
  const [toast, setToast] = useState<Toast>();
  const count = useRef(0);
  const goNow = useRef(go);
  const ownPanels = useRef(false);
  const anyOpen = useRef(false);
  const base = useId();
  useEffect(() => {
    goNow.current = go;
    ownPanels.current = appPanel !== undefined;
    anyOpen.current = panels.length > 0;
  });

  useEffect(() => {
    const timer = setInterval(() => { setNow(clock()); }, TICK_MS);
    return () => { clearInterval(timer); };
  }, [clock]);

  const closeAll = useCallback(() => { setPanels([]); }, []);
  const close = useCallback(() => { setPanels(old => old.slice(0, -1)); }, []);
  const clearToast = useCallback(() => { setToast(undefined); }, []);
  useBackCloses(panels.length > 0, closeAll);
  useStillPage(panels.length > 0);

  // Something was turned away for want of proof. The door opens over it, once.
  const client = useQueryClient();
  const { data: session } = useQuery<Session | null>({ queryKey: keys.session, queryFn: async () => await clients.door.session() ?? null, enabled: false });
  useEffect(() => clients.door.onNeeded((found, reason) => {
    client.setQueryData(keys.session, found ?? null);
    setPanels(old => (old.at(-1)?.panel.kind === 'sign-in' ? old : [...old, { id: ++count.current, panel: { kind: 'sign-in', reason } }]));
  }), [clients, client]);

  const zone = timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone;
  const locale = usableLocale(wanted);
  const words = useMemo(() => wordsFor(locale), [locale]);
  const format = useMemo(() => createFormat({ locale, timeZone: zone, now: clock, words }), [locale, zone, clock, words]);

  const value = useMemo<Compute>(() => ({
    clients,
    f: format,
    w: words,
    session: session ?? undefined,
    now,
    clock,
    go: place => {
      const own = ownPanels.current ? panelFor(place) : undefined;
      if (own) {
        setPanels(old => [...old, { id: ++count.current, panel: own }]);
        return;
      }
      // Another site opens beside this one, and the person comes back to where they were.
      if (place.to === 'url') {
        goNow.current(place, { replace: false });
        return;
      }
      goNow.current(place, { replace: anyOpen.current });
      setPanels([]);
    },
    open: panel => { setPanels([{ id: ++count.current, panel }]); },
    openOver: panel => { setPanels(old => [...old, { id: ++count.current, panel }]); },
    close,
    closeAll,
    say: (text, undo) => { setToast({ id: ++count.current, text, undo }); },
  }), [clients, format, words, session, now, clock, close, closeAll]);

  return (
    <ComputeContext.Provider value={value}>
      <Announcer />
      {children}
      {panels.map(({ id, panel }, index) => (
        <PanelShell key={id} titleId={`${base}${String(id)}`} top={index === panels.length - 1} onClose={close}>
          <Suspense fallback={<PanelLoading title={words.common.loading} />}>
            <PanelBody panel={panel} appPanel={appPanel} />
          </Suspense>
        </PanelShell>
      ))}
      <ToastLine toast={toast} onDone={clearToast} />
    </ComputeContext.Provider>
  );
}

export function ComputeProvider({ queryClient, ...rest }: ComputeProviderProps) {
  const [client] = useState(() => queryClient ?? new QueryClient({
    defaultOptions: { queries: { retry: askTwice, staleTime: 5000, refetchOnWindowFocus: true } },
  }));
  return <QueryClientProvider client={client}><Host {...rest} /></QueryClientProvider>;
}
