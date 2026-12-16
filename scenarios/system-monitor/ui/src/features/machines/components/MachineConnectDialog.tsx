import { useCallback, useEffect, useState } from 'react';
import { CheckCircle2, ChevronDown, Copy, ExternalLink, KeyRound, Laptop, Pencil, RefreshCw, ShieldCheck, Trash2, WifiOff } from 'lucide-react';
import { Checkbox as RclCheckbox } from '@vrooli/react-component-library/Checkbox/1';
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogRoot, DialogTitle } from '@vrooli/react-component-library/Dialog/1';
import { Input as RclInput } from '@vrooli/react-component-library/Input/1';
import { Select as RclSelect } from '@vrooli/react-component-library/Select/2';
import { ActionButton } from '../../../shared/components/ActionButton';
import { isApiError, toApiError } from '../../../shared/api/apiFetch';
import { formatCompactAge } from '../../../shared/utils/formatters';
import type { Machine } from '../../../types';
import {
  applyMachinePermissions,
  decideMachinePairingRequest,
  fetchMachineConnect,
  forgetMachine,
  grantMachineMonitorAccess,
  issueMachinePairingCode,
  renameMachine,
  type MachineConnectState,
  type PairingCode,
} from '../api';
import './MachineConnectDialog.css';

interface Props {
  open: boolean;
  onClose: () => void;
  onRefresh?: () => void;
  localMachine?: Machine;
  machines?: Machine[];
  bridgeURL?: string;
}

function sameScopes(left: string[] | undefined, right: string[] | undefined): boolean {
  if (!left || !right || left.length !== right.length) return false;
  const set = new Set(left.map(scope => scope.trim()));
  return right.every(scope => set.has(scope.trim()));
}

function formatCountdown(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
}

function errorText(error: unknown): string {
  if (isApiError(error)) return toApiError(error).error;
  if (error instanceof Error && error.message) return error.message;
  return 'The request could not be completed. Try again.';
}

async function copyText(value: string): Promise<boolean> {
  const clipboard = navigator.clipboard as Clipboard | undefined;
  if (!clipboard?.writeText) return false;
  try {
    await clipboard.writeText(value);
    return true;
  } catch {
    return false;
  }
}

function grantLabel(level: string | undefined): string {
  switch (level) {
    case 'full': return 'Full control';
    case 'operate': return 'Read and operate';
    case 'read': return 'Read only';
    case 'none': return 'No remote actions';
    default: return 'Access unknown';
  }
}

export function MachineConnectDialog({ open, onClose, onRefresh, localMachine, machines = [], bridgeURL }: Props) {
  const [state, setState] = useState<MachineConnectState | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [preset, setPreset] = useState('read-only');
  const [busy, setBusy] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [code, setCode] = useState<PairingCode | null>(null);
  const [copied, setCopied] = useState<'code' | 'key' | null>(null);
  const [requestPreset, setRequestPreset] = useState<Record<string, string>>({});
  const [confirmed, setConfirmed] = useState<Record<string, boolean>>({});
  const [renameDraft, setRenameDraft] = useState<Record<string, string>>({});
  const [permissionChoice, setPermissionChoice] = useState<Record<string, string>>({});
  const [permissionConfirm, setPermissionConfirm] = useState<Record<string, boolean>>({});
  const [forgetOpen, setForgetOpen] = useState<Record<string, boolean>>({});
  const [forgetDraft, setForgetDraft] = useState<Record<string, string>>({});
  const [now, setNow] = useState(() => Date.now());

  const load = useCallback(async (signal?: AbortSignal, silent = false) => {
    if (!silent) {
      setLoading(true);
      setLoadError(null);
    }
    try {
      const next = await fetchMachineConnect(signal);
      if (signal?.aborted) return;
      setState(next);
      setPreset(current => {
        if (next.presets.some(item => item.name === current)) return current;
        return next.presets.find(item => item.name === 'read-only')?.name ?? next.presets[0]?.name ?? 'read-only';
      });
      setRequestPreset(current => {
        const nextPresets = { ...current };
        const fallback = next.presets.find(item => item.name === 'read-only')?.name ?? next.presets[0]?.name ?? 'read-only';
        for (const request of next.pending_requests) {
          if (!nextPresets[request.id]) nextPresets[request.id] = fallback;
        }
        return nextPresets;
      });
    } catch (error) {
      if (!signal?.aborted && !silent) setLoadError(errorText(error));
    } finally {
      if (!signal?.aborted && !silent) setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!open) return;
    setActionError(null);
    setCopied(null);
    setForgetOpen({});
    setForgetDraft({});
    const controller = new AbortController();
    void load(controller.signal);
    return () => { controller.abort(); };
  }, [load, open]);

  useEffect(() => {
    if (!open) return;
    let controller: AbortController | null = null;
    const poll = () => {
      if (document.visibilityState !== 'visible') return;
      controller?.abort();
      controller = new AbortController();
      void load(controller.signal, true);
    };
    const timer = window.setInterval(poll, 10_000);
    const visibility = () => { if (document.visibilityState === 'visible') poll(); };
    document.addEventListener('visibilitychange', visibility);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', visibility);
      controller?.abort();
    };
  }, [load, open]);

  useEffect(() => {
    if (!code?.expires_at) return;
    setNow(Date.now());
    const timer = window.setInterval(() => { setNow(Date.now()); }, 1_000);
    return () => { window.clearInterval(timer); };
  }, [code?.expires_at]);

  if (!open) return null;

  const refresh = async () => {
    await load();
    onRefresh?.();
  };

  const createCode = async () => {
    const trimmed = name.trim();
    if (!trimmed) return;
    setBusy('code');
    setActionError(null);
    setCode(null);
    try {
      const issued = await issueMachinePairingCode({ name: trimmed, preset });
      setCode(issued);
      setName('');
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const grantLocal = async (nodeID: string) => {
    setBusy('local-access');
    setActionError(null);
    try {
      await grantMachineMonitorAccess(nodeID);
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const decide = async (requestId: string, approve: boolean) => {
    setBusy(requestId);
    setActionError(null);
    try {
      await decideMachinePairingRequest(requestId, {
        approve,
        preset: requestPreset[requestId],
        confirmation_words: approve ? state?.pending_requests.find(item => item.id === requestId)?.confirmation_words : undefined,
      });
      setConfirmed(current => ({ ...current, [requestId]: false }));
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const renameLinked = async (machine: Machine) => {
    if (!machine.id) return;
    const draft = (renameDraft[machine.id] ?? machine.name).trim();
    if (!draft || draft === machine.name) return;
    setBusy(`rename:${machine.id}`);
    setActionError(null);
    try {
      const updated = await renameMachine(machine.id, draft);
      setRenameDraft(current => ({ ...current, [machine.id]: updated.name }));
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const applyLinkedPermissions = async (machine: Machine, chosen: string) => {
    if (!machine.id || !chosen) return;
    setBusy(`perm:${machine.id}`);
    setActionError(null);
    try {
      await applyMachinePermissions(machine.id, {
        preset: chosen,
        confirm: permissionConfirm[machine.id] === true,
      });
      setPermissionChoice(current => ({ ...current, [machine.id]: chosen }));
      setPermissionConfirm(current => ({ ...current, [machine.id]: false }));
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const forgetLinked = async (machine: Machine) => {
    if (!machine.id) return;
    setBusy(`forget:${machine.id}`);
    setActionError(null);
    try {
      await forgetMachine(machine.id, forgetDraft[machine.id] ?? '');
      setForgetOpen(current => ({ ...current, [machine.id]: false }));
      setForgetDraft(current => ({ ...current, [machine.id]: '' }));
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const copy = async (kind: 'code' | 'key', value: string) => {
    if (await copyText(value)) {
      setCopied(kind);
      window.setTimeout(() => { setCopied(null); }, 2200);
    } else {
      setActionError('Clipboard access is unavailable. Select the value and copy it manually.');
    }
  };

  const presets = state?.presets ?? [];
  const presetOptions = (presets.length ? presets : [{ name: preset, scopes: [] }]).map(item => ({
    value: item.name,
    label: item.name === 'read-only' ? 'Read only · telemetry' : item.name === 'operate' ? 'Read and operate' : item.name === 'full-control' ? 'Full control' : item.name,
  }));
  const selectedPreset = presets.find(item => item.name === preset);
  const bridgeAvailable = Boolean(state?.bridge_available);
  const enrollmentAvailable = Boolean(state?.enrollment_available);
  const local = state?.local;
  const platform = [localMachine?.os, localMachine?.arch].filter(Boolean).join('/');
  const linked = machines.filter(machine => machine.id);
  const codeExpiresAt = code?.expires_at ? Date.parse(code.expires_at) : NaN;
  const codeRemaining = Number.isFinite(codeExpiresAt) ? Math.max(0, Math.ceil((codeExpiresAt - now) / 1000)) : undefined;
  const codeExpired = codeRemaining === 0;

  return (
    <DialogRoot open={open} onOpenChange={next => { if (!next) onClose(); }} fullScreenMobile contentClassName="system-monitor-modal system-monitor-modal--md">
      <DialogContent>
        <DialogTitle className="rcl-visually-hidden">Link a machine</DialogTitle>
        <DialogHeader onClose={onClose}>
          <div className="machine-connect__heading">
            <span className="machine-connect__eyebrow">Vega / Machines</span>
            <h2>Link a machine</h2>
            <p>Connect another computer to Vega through Vrooli Bridge. Pairing keys, approval and trust stay in Bridge.</p>
          </div>
        </DialogHeader>
        <DialogBody className="machine-connect__body">
          {loading && !state && <p role="status" className="machine-connect__status">Checking Vrooli Bridge…</p>}
          {loadError && <p role="alert" className="machine-connect__alert">{loadError}</p>}
          {actionError && <p role="alert" className="machine-connect__alert">{actionError}</p>}
          {state && !bridgeAvailable && (
            <div className="machine-connect__notice" role="status">
              <WifiOff size={18} aria-hidden="true" />
              <div>
                <b>Vrooli Bridge is unavailable</b>
                <p>{state.error ?? 'Start Vrooli Bridge and refresh. Local monitoring keeps working.'}</p>
              </div>
            </div>
          )}

          {state && (
            <>
              <section className="machine-connect__card" aria-labelledby="machine-connect-local">
                <div className="machine-connect__card-head">
                  <div className="machine-connect__card-title">
                    <Laptop size={18} aria-hidden="true" />
                    <div>
                      <h3 id="machine-connect-local">This computer</h3>
                      <p>{platform || 'Local machine'}</p>
                    </div>
                  </div>
                  {local ? (
                    <span className={`machine-connect__chip ${local.online && local.heartbeat_fresh ? 'is-live' : 'is-muted'}`}>
                      {local.online && local.heartbeat_fresh ? 'Bridge connected' : 'Bridge not responding'}
                    </span>
                  ) : (
                    <span className="machine-connect__chip is-muted">Local only</span>
                  )}
                </div>
                {local ? (<>
                  <dl className="machine-connect__facts">
                    <div><dt>Bridge node</dt><dd>{local.name}</dd></div>
                    <div><dt>Monitor access</dt><dd>{local.read_access ? 'Granted' : 'Not granted'}</dd></div>
                    <div><dt>Actions</dt><dd>{grantLabel(local.grant_level)}</dd></div>
                  </dl>
                  {!local.read_access && (
                    <div className="machine-connect__actions">
                      <ActionButton type="button" variant="secondary" disabled={busy === 'local-access'} pending={busy === 'local-access'} pendingLabel="Granting…"
                        onClick={() => { void grantLocal(local.id); }}>
                        <ShieldCheck size={14} aria-hidden="true" />Grant monitor read access
                      </ActionButton>
                      <span className="machine-connect__muted">Adds read-only telemetry scope; local monitoring already works directly.</span>
                    </div>
                  )}
                </>) : (
                  <p className="machine-connect__muted">Vega reads this computer directly. Enroll it with Bridge only when you want to share it or manage trust from the fleet.</p>
                )}
              </section>

              <section className="machine-connect__card" aria-labelledby="machine-connect-linked">
                <div className="machine-connect__card-head">
                  <div className="machine-connect__card-title">
                    <ShieldCheck size={18} aria-hidden="true" />
                    <div>
                      <h3 id="machine-connect-linked">Linked machines</h3>
                      <p>Rename a machine, change its Bridge preset or forget a linked record here.</p>
                    </div>
                  </div>
                  <span className="machine-connect__chip is-muted">{linked.length}</span>
                </div>
                {linked.length === 0 ? (
                  <p className="machine-connect__muted">No other machines are linked yet. Create a pairing code below to add one.</p>
                ) : (
                  <ul className="machine-connect__manage-list">
                    {linked.map(machine => {
                      const id = machine.id;
                      const revoked = machine.status.includes('REVOKED');
                      const status = revoked ? { label: 'Revoked', tone: 'muted' }
                        : machine.online && machine.heartbeat_fresh
                          ? machine.read_access === false ? { label: 'Access needed', tone: 'warn' } : { label: 'Online', tone: 'live' }
                          : machine.online ? { label: 'Stale', tone: 'warn' } : { label: 'Offline', tone: 'muted' };
                      const nameValue = renameDraft[id] ?? machine.name;
                      const currentPreset = presets.find(item => sameScopes(machine.scopes, item.scopes));
                      const chosenName = permissionChoice[id] ?? currentPreset?.name ?? '';
                      const chosenPreset = presets.find(item => item.name === chosenName);
                      const chosenElevated = chosenPreset?.elevated === true || chosenPreset?.grant_level === 'operate' || chosenPreset?.grant_level === 'full';
                      const unchanged = Boolean(chosenPreset && sameScopes(machine.scopes, chosenPreset.scopes));
                      const busyRename = busy === `rename:${id}`;
                      const busyPerm = busy === `perm:${id}`;
                      const busyForget = busy === `forget:${id}`;
                      const lastSeen = machine.heartbeat_age_seconds === undefined
                        ? undefined
                        : formatCompactAge(machine.heartbeat_age_seconds) + ' ago';
                      const offline = !revoked && (!machine.dispatchable || !machine.heartbeat_fresh);
                      return (
                        <li key={id} className="machine-connect__manage-item">
                          <details>
                            <summary>
                              <span className="machine-connect__manage-summary">
                                <span>
                                  <b>{machine.name}</b>
                                  <small>
                                    {[machine.os, machine.arch].filter(Boolean).join('/') || 'platform unknown'}
                                    {' · '}{machine.grant || grantLabel(machine.grant_level)}
                                    {offline && lastSeen ? ` · last seen ${lastSeen}` : ''}
                                  </small>
                                </span>
                                <span className="machine-connect__manage-status">
                                  <span className={`machine-connect__chip is-${status.tone}`}>{status.label}</span>
                                  <ChevronDown className="machine-connect__manage-chevron" size={16} aria-hidden="true" />
                                </span>
                              </span>
                            </summary>
                            <div className="machine-connect__manage-body">
                              {revoked ? (
                                <p className="machine-connect__muted">This machine is revoked. Forget it to remove the old record, then link it again with a new pairing code.</p>
                              ) : (
                                <>
                                  {offline && (
                                    <div className="machine-connect__diagnostic">
                                      <b>Connection check</b>
                                      <p>{lastSeen ? `Last heartbeat ${lastSeen}. ` : 'No heartbeat has been recorded yet. '}Start or restart the Vrooli Bridge node agent on this computer and check that it can reach the control plane.</p>
                                      {machine.readiness && machine.readiness.length > 0 && (
                                        <ul>
                                          {machine.readiness.map(fact => (
                                            <li key={fact.identity} data-passed={fact.passed}>
                                              <span aria-hidden="true">{fact.passed ? '✓' : '✕'}</span>
                                              <span className="rcl-visually-hidden">{fact.passed ? 'passing' : 'failing'}</span>
                                              {fact.identity.replace(/_/g, ' ')}
                                            </li>
                                          ))}
                                        </ul>
                                      )}
                                    </div>
                                  )}
                                  <form className="machine-connect__manage-row" onSubmit={event => { event.preventDefault(); void renameLinked(machine); }}>
                                    <label>
                                      <span>Machine name</span>
                                      <RclInput
                                        value={nameValue}
                                        onChange={event => { setRenameDraft(current => ({ ...current, [id]: event.target.value })); }}
                                        aria-label={`Rename ${machine.name}`}
                                        maxLength={128}
                                        disabled={busyRename}
                                      />
                                    </label>
                                    <ActionButton
                                      type="submit"
                                      disabled={!nameValue.trim() || nameValue.trim() === machine.name || busyRename}
                                      pending={busyRename}
                                      pendingLabel="Saving…"
                                    >
                                      <Pencil size={14} aria-hidden="true" />Rename
                                    </ActionButton>
                                  </form>
                                  <div className="machine-connect__manage-row machine-connect__manage-permissions">
                                    <label>
                                      <span>Permissions</span>
                                      <RclSelect
                                        options={currentPreset ? presetOptions : [{ value: '', label: 'Choose a permission…' }, ...presetOptions]}
                                        value={chosenName}
                                        onValueChange={value => {
                                          setPermissionChoice(current => ({ ...current, [id]: value }));
                                          setPermissionConfirm(current => ({ ...current, [id]: false }));
                                        }}
                                        aria-label={`Permissions for ${machine.name}`}
                                      />
                                    </label>
                                    <ActionButton
                                      type="button"
                                      variant="secondary"
                                      disabled={!chosenPreset || unchanged || busyPerm || (chosenElevated && permissionConfirm[id] !== true)}
                                      pending={busyPerm}
                                      pendingLabel="Applying…"
                                      onClick={() => { if (chosenPreset) void applyLinkedPermissions(machine, chosenPreset.name); }}
                                    >
                                      <ShieldCheck size={14} aria-hidden="true" />Apply permissions
                                    </ActionButton>
                                  </div>
                                  {chosenPreset && (
                                    <p className="machine-connect__scope-note">
                                      {chosenPreset.scopes.join(', ')}
                                      {chosenPreset.withholds?.length ? ` · withholds ${chosenPreset.withholds.join(', ')}` : ''}
                                    </p>
                                  )}
                                  {chosenPreset && chosenElevated && (
                                    <RclCheckbox
                                      className="machine-connect__confirm"
                                      label={`I confirm this grants write or destructive authority on ${machine.name}.`}
                                      checked={permissionConfirm[id] === true}
                                      onChange={event => { setPermissionConfirm(current => ({ ...current, [id]: event.target.checked })); }}
                                      disabled={busyPerm}
                                    />
                                  )}
                                  <p className="machine-connect__current">
                                    Current: {grantLabel(machine.grant_level)}{machine.scopes?.length ? ` · ${machine.scopes.join(', ')}` : ''}
                                  </p>
                                </>
                              )}
                              <div className="machine-connect__forget">
                                {!forgetOpen[id] ? (
                                  <ActionButton type="button" variant="ghost" onClick={() => { setForgetOpen(current => ({ ...current, [id]: true })); }}>
                                    <Trash2 size={14} aria-hidden="true" />Forget machine…
                                  </ActionButton>
                                ) : (
                                  <div className="machine-connect__forget-confirm">
                                    <label>
                                      <span>Type <b>{machine.name}</b> to confirm</span>
                                      <RclInput
                                        value={forgetDraft[id] ?? ''}
                                        onChange={event => { setForgetDraft(current => ({ ...current, [id]: event.target.value })); }}
                                        aria-label={`Confirm forgetting ${machine.name}`}
                                        disabled={busyForget}
                                      />
                                    </label>
                                    <p className="machine-connect__muted">Revokes this node’s credentials and removes its registry record. Bridge keeps the machine history.</p>
                                    <div className="machine-connect__actions">
                                      <ActionButton
                                        type="button"
                                        variant="danger"
                                        disabled={busyForget || (forgetDraft[id] ?? '').trim().toLowerCase() !== machine.name.trim().toLowerCase()}
                                        pending={busyForget}
                                        pendingLabel="Forgetting…"
                                        onClick={() => { void forgetLinked(machine); }}
                                      >
                                        <Trash2 size={14} aria-hidden="true" />Forget {machine.name}
                                      </ActionButton>
                                      <ActionButton
                                        type="button"
                                        disabled={busyForget}
                                        onClick={() => {
                                          setForgetOpen(current => ({ ...current, [id]: false }));
                                          setForgetDraft(current => ({ ...current, [id]: '' }));
                                        }}
                                      >
                                        Cancel
                                      </ActionButton>
                                    </div>
                                  </div>
                                )}
                              </div>
                            </div>
                          </details>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </section>

              {state.pending_requests.length > 0 && (
                <section className="machine-connect__card" aria-labelledby="machine-connect-pending">
                  <div className="machine-connect__card-head">
                    <div className="machine-connect__card-title">
                      <ShieldCheck size={18} aria-hidden="true" />
                      <div>
                        <h3 id="machine-connect-pending">Machines asking to join</h3>
                        <p>Compare the three words on both machines before approving.</p>
                      </div>
                    </div>
                    <span className="machine-connect__chip is-warn">{state.pending_requests.length} waiting</span>
                  </div>
                  <ul className="machine-connect__requests">
                    {state.pending_requests.map(request => {
                      const chosen = requestPreset[request.id] ?? 'read-only';
                      const checked = confirmed[request.id] === true;
                      const pending = busy === request.id;
                      const presetChoice = presets.find(item => item.name === chosen);
                      return (
                        <li key={request.id} className="machine-connect__request">
                          <div className="machine-connect__request-top">
                            <div>
                              <b>{request.name}</b>
                              <span>{[request.os, request.arch].filter(Boolean).join('/') || 'platform unknown'}{request.endpoint ? ' · ' + request.endpoint : ''}</span>
                            </div>
                            <code className="machine-connect__words" data-testid="pairing-request-words">
                              {request.confirmation_words.join(' ') || '—'}
                            </code>
                          </div>
                          {request.key_fingerprint && <p className="machine-connect__fingerprint">Key fingerprint · <code>{request.key_fingerprint}</code></p>}
                          <div className="machine-connect__request-grid">
                            <label>
                              <span>Permission</span>
                              <RclSelect
                                options={presetOptions}
                                value={chosen}
                                onValueChange={value => { setRequestPreset(current => ({ ...current, [request.id]: value })); }}
                                aria-label={`Permission for ${request.name}`}
                              />
                            </label>
                            <p className="machine-connect__muted">{presetChoice?.scopes.join(', ') || 'No scopes offered'}</p>
                          </div>
                          <RclCheckbox
                            className="machine-connect__confirm"
                            label="I verified these words match the machine joining the fleet."
                            checked={checked}
                            onChange={event => { setConfirmed(current => ({ ...current, [request.id]: event.target.checked })); }}
                            disabled={pending}
                          />
                          <div className="machine-connect__actions">
                            <ActionButton
                              type="button"
                              variant="primary"
                              disabled={!checked || pending || !enrollmentAvailable}
                              pending={pending}
                              pendingLabel="Approving…"
                              onClick={() => { void decide(request.id, true); }}
                            >
                              Approve {request.name}
                            </ActionButton>
                            <ActionButton type="button" disabled={pending} onClick={() => { void decide(request.id, false); }}>
                              Reject
                            </ActionButton>
                          </div>
                        </li>
                      );
                    })}
                  </ul>
                </section>
              )}

              <section className="machine-connect__card" aria-labelledby="machine-connect-code">
                <div className="machine-connect__card-head">
                  <div className="machine-connect__card-title">
                    <KeyRound size={18} aria-hidden="true" />
                    <div>
                      <h3 id="machine-connect-code">Link a new machine</h3>
                      <p>Issue a one-time pairing code, then run the Bridge node agent on the other computer.</p>
                    </div>
                  </div>
                </div>
                <ol className="machine-connect__steps">
                  <li><b>1 · Create a code</b><span>Name the machine and choose what Vega may read or operate.</span></li>
                  <li><b>2 · Run the node agent</b><span>Redeem the code on the other machine. It pins Bridge’s public key.</span></li>
                  <li><b>3 · Verify identity</b><span>Approve the matching words above. The machine then appears in this fleet.</span></li>
                </ol>
                {enrollmentAvailable ? (
                  <form className="machine-connect__form" onSubmit={event => { event.preventDefault(); void createCode(); }}>
                    <label>
                      <span>Machine name</span>
                      <RclInput value={name} onChange={event => { setName(event.target.value); }} placeholder="e.g. cedar-01" disabled={busy === 'code'} maxLength={128} />
                    </label>
                    <label>
                      <span>Permission</span>
                      <RclSelect options={presetOptions} value={preset} onValueChange={setPreset} aria-label="Permission for the new machine" />
                    </label>
                    <ActionButton type="submit" variant="primary" disabled={!name.trim() || busy === 'code'} pending={busy === 'code'} pendingLabel="Creating…">
                      Create pairing code
                    </ActionButton>
                  </form>
                ) : (
                  <p className="machine-connect__muted">{state.error ?? 'Pairing is unavailable until Bridge enrollment is reachable.'}</p>
                )}
                {selectedPreset && (
                  <p className="machine-connect__scope-note">
                    {preset === 'read-only'
                      ? 'Read-only grants telemetry and status without operating changes.'
                      : `Grants: ${selectedPreset.scopes.join(', ')}`}
                    {selectedPreset.withholds?.length ? ` · withholds ${selectedPreset.withholds.join(', ')}` : ''}
                  </p>
                )}
                {code && (
                  <div className="machine-connect__issued" role="status">
                    <div className="machine-connect__issued-head">
                      <b>One-time pairing code</b>
                      <ActionButton type="button" disabled={codeExpired} onClick={() => { void copy('code', code.code); }}>
                        <Copy size={14} aria-hidden="true" />{copied === 'code' ? 'Copied' : 'Copy code'}
                      </ActionButton>
                    </div>
                    <code className="machine-connect__code">{code.code}</code>
                    <p>Use this code once before it expires. Only its hash is stored by Bridge.</p>
                    <div className="machine-connect__issued-key">
                      <span>Control-plane public key</span>
                      <code>{code.control_plane_public_key}</code>
                      <ActionButton type="button" onClick={() => { void copy('key', code.control_plane_public_key); }}>
                        <Copy size={14} aria-hidden="true" />{copied === 'key' ? 'Copied' : 'Copy key'}
                      </ActionButton>
                    </div>
                    {code.expires_at && (
                      <p className="machine-connect__muted" data-expired={codeExpired ? 'true' : undefined}>
                        {codeExpired
                          ? 'Expired — create a new pairing code.'
                          : codeRemaining !== undefined
                            ? `Expires in ${formatCountdown(codeRemaining)}`
                            : `Expires ${new Date(code.expires_at).toLocaleTimeString()}`}
                      </p>
                    )}
                  </div>
                )}
              </section>

              <p className="machine-connect__muted">
                <CheckCircle2 size={14} aria-hidden="true" /> Vega lists one current node per machine. Revoked and superseded records stay in Bridge history.
              </p>
            </>
          )}
        </DialogBody>
        <DialogFooter className="machine-connect__footer">
          <ActionButton type="button" disabled={loading} onClick={() => { void refresh(); }}>
            <RefreshCw size={14} aria-hidden="true" />{loading ? 'Refreshing…' : 'Refresh'}
          </ActionButton>
          {bridgeURL && (
            <a href={bridgeURL} target="_blank" rel="noopener noreferrer" className="machine-connect__bridge-link">
              Open Bridge for full machine management <ExternalLink size={14} aria-hidden="true" />
            </a>
          )}
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  );
}
