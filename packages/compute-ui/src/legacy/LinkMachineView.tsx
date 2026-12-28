import { useCallback, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { CheckCircle2, ChevronDown, Copy, ExternalLink, KeyRound, Laptop, Pencil, RefreshCw, ShieldCheck, Trash2, WifiOff } from 'lucide-react';
import type { MachineConnectClient, MachineEntry, PairingCode, ScenarioLink } from './types.js';
import { errorText, formatCountdown, formatDuration, sameScopes } from './format.js';

interface LinkMachineViewProps {
  connect?: MachineConnectClient;
  machines: MachineEntry[];
  linkContent?: ReactNode;
  bridgeLink?: ScenarioLink;
  onRefresh?: () => void;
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

function presetLabel(name: string): string {
  if (name === 'read-only') return 'Read only';
  if (name === 'operate') return 'Read and operate';
  if (name === 'full-control') return 'Full control';
  return name;
}

function presetSummary(description: string | undefined, scopes: string[], withholds: string[] | undefined): string {
  const base = description?.trim() || (scopes.length ? `${scopes.length} permissions` : 'No scopes offered');
  return withholds?.length ? `${base} · withholds ${withholds.join(', ')}` : base;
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

export function LinkMachineView({ connect, machines, linkContent, bridgeLink, onRefresh }: LinkMachineViewProps) {
  const [state, setState] = useState<Awaited<ReturnType<MachineConnectClient['load']>> | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [preset, setPreset] = useState('read-only');
  const [busy, setBusy] = useState<string | null>(null);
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
    if (!connect) return;
    if (!silent) {
      setLoading(true);
      setLoadError(null);
    }
    try {
      const next = await connect.load(signal);
      if (signal?.aborted) return;
      setState(next);
      setPreset(current => {
        if (next.presets.some(item => item.name === current)) return current;
        return next.presets.find(item => item.name === 'read-only')?.name ?? next.presets[0]?.name ?? 'read-only';
      });
      setRequestPreset(current => {
        const fallback = next.presets.find(item => item.name === 'read-only')?.name ?? next.presets[0]?.name ?? 'read-only';
        const updated = { ...current };
        for (const request of next.pending_requests) {
          if (!updated[request.id]) updated[request.id] = fallback;
        }
        return updated;
      });
    } catch (error) {
      if (!signal?.aborted && !silent) setLoadError(errorText(error, 'Vrooli Bridge could not be reached.'));
    } finally {
      if (!signal?.aborted && !silent) setLoading(false);
    }
  }, [connect]);

  useEffect(() => {
    if (!connect) return;
    const controller = new AbortController();
    void load(controller.signal);
    return () => { controller.abort(); };
  }, [connect, load]);

  useEffect(() => {
    if (!connect) return;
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
  }, [connect, load]);

  useEffect(() => {
    if (!code?.expires_at) return;
    setNow(Date.now());
    const timer = window.setInterval(() => { setNow(Date.now()); }, 1_000);
    return () => { window.clearInterval(timer); };
  }, [code?.expires_at]);

  if (linkContent) return <>{linkContent}</>;
  if (!connect) return <p className="cu-muted">Machine linking is unavailable in this app.</p>;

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
      const issued = await connect.issuePairingCode({ name: trimmed, preset });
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
      await connect.grantAccess(nodeID);
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const grantLinked = async (machine: MachineEntry) => {
    if (!machine.id) return;
    setBusy(`grant:${machine.id}`);
    setActionError(null);
    try {
      await connect.grantAccess(machine.id);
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
      await connect.decideRequest(requestId, {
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

  const renameLinked = async (machine: MachineEntry) => {
    if (!machine.id) return;
    const draft = (renameDraft[machine.id] ?? machine.name).trim();
    if (!draft || draft === machine.name) return;
    setBusy(`rename:${machine.id}`);
    setActionError(null);
    try {
      await connect.rename(machine.id, draft);
      setRenameDraft(current => ({ ...current, [machine.id]: draft }));
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const applyLinkedPermissions = async (machine: MachineEntry, chosen: string) => {
    if (!machine.id || !chosen) return;
    setBusy(`perm:${machine.id}`);
    setActionError(null);
    try {
      await connect.applyPermissions(machine.id, { preset: chosen, confirm: permissionConfirm[machine.id] === true });
      setPermissionChoice(current => ({ ...current, [machine.id]: chosen }));
      setPermissionConfirm(current => ({ ...current, [machine.id]: false }));
      await refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setBusy(null);
    }
  };

  const forgetLinked = async (machine: MachineEntry) => {
    if (!machine.id) return;
    setBusy(`forget:${machine.id}`);
    setActionError(null);
    try {
      await connect.forget(machine.id, forgetDraft[machine.id] ?? '');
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
      setActionError('Clipboard is unavailable. Select the value and copy it manually.');
    }
  };

  const presets = state?.presets ?? [];
  const presetOptions = presets.length ? presets : [{ name: preset, description: undefined, scopes: [] }];
  const selectedPreset = presets.find(item => item.name === preset);
  const enrollmentAvailable = Boolean(state?.enrollment_available);
  const local = state?.local;
  const linked = machines.filter(machine => machine.kind === 'linked' && machine.id);
  const codeExpiresAt = code?.expires_at ? Date.parse(code.expires_at) : NaN;
  const codeRemaining = Number.isFinite(codeExpiresAt) ? Math.max(0, Math.ceil((codeExpiresAt - now) / 1000)) : undefined;
  const codeExpired = codeRemaining === 0;

  return (
    <div className="cu-link">
      <section className="cu-intro">
        <strong>Any VPS or home server</strong>
        <p>Pair a machine you already control. Your provider bills you directly.</p>
        <ol className="cu-steps">
          <li><b>1</b><span>Create a pairing code below.</span></li>
          <li><b>2</b><span>Run the Bridge node agent on that machine.</span></li>
          <li><b>3</b><span>Confirm the three matching words before approving.</span></li>
        </ol>
      </section>

      {loading && !state && <p className="cu-muted" role="status">Checking Vrooli Bridge…</p>}
      {loadError && (
        <div className="cu-alert cu-alert--block" role="alert">
          <span>{loadError}</span>
          <button type="button" className="cu-secondary" onClick={() => { void refresh(); }}>Retry connection</button>
        </div>
      )}
      {actionError && <p className="cu-alert" role="alert">{actionError}</p>}
      {state && !state.bridge_available && (
        <div className="cu-notice" role="status">
          <WifiOff size={17} aria-hidden="true" />
          <div>
            <strong>Vrooli Bridge unavailable</strong>
            <p>{state.error ?? 'Local monitoring keeps working.'}</p>
            <button type="button" className="cu-secondary" onClick={() => { void refresh(); }}>Check Bridge again</button>
          </div>
        </div>
      )}

      {state && (
        <>
          <section className="cu-card" aria-labelledby="cu-local-heading">
            <div className="cu-card__head">
              <div className="cu-card__title">
                <Laptop size={17} aria-hidden="true" />
                <div>
                  <h3 id="cu-local-heading">This machine</h3>
                  <p>{local ? (local.name ? `Local host · Bridge node ${local.name}` : 'Local host') : 'Local only'}</p>
                </div>
              </div>
              {local ? (
                <span className="cu-chip" data-tone={local.online && local.heartbeat_fresh ? 'ok' : 'muted'}>
                  {local.online && local.heartbeat_fresh ? 'Bridge connected' : 'Bridge offline'}
                </span>
              ) : <span className="cu-chip" data-tone="muted">Local only</span>}
            </div>
            {local && (
              <>
                <dl className="cu-facts">
                  <div><dt>Monitor access</dt><dd>{local.read_access ? 'Granted' : 'Not granted'}</dd></div>
                  <div><dt>Actions</dt><dd>{grantLabel(local.grant_level)}</dd></div>
                </dl>
                {!local.read_access && (
                  <button type="button" className="cu-secondary" disabled={busy === 'local-access'} onClick={() => { void grantLocal(local.id); }}>
                    <ShieldCheck size={14} aria-hidden="true" />{busy === 'local-access' ? 'Granting…' : 'Grant monitor read access'}
                  </button>
                )}
              </>
            )}
          </section>

          {state.pending_requests.length > 0 && (
            <section className="cu-card" aria-labelledby="cu-pending-heading">
              <div className="cu-card__head">
                <div className="cu-card__title">
                  <ShieldCheck size={17} aria-hidden="true" />
                  <div>
                    <h3 id="cu-pending-heading">Waiting for approval</h3>
                    <p>Compare the three words on both machines.</p>
                  </div>
                </div>
                <span className="cu-chip" data-tone="warn">{state.pending_requests.length} waiting</span>
              </div>
              <ul className="cu-requests">
                {state.pending_requests.map(request => {
                  const chosen = requestPreset[request.id] ?? 'read-only';
                  const checked = confirmed[request.id] === true;
                  const pending = busy === request.id;
                  const presetChoice = presets.find(item => item.name === chosen);
                  return (
                    <li key={request.id} className="cu-request">
                      <div className="cu-request__top">
                        <div>
                          <b>{request.name}</b>
                          <span>{[request.os, request.arch].filter(Boolean).join('/') || 'platform unknown'}{request.endpoint ? ' · ' + request.endpoint : ''}</span>
                        </div>
                        <code className="cu-words" data-testid="pairing-request-words">{request.confirmation_words.join(' ') || '—'}</code>
                      </div>
                      {request.key_fingerprint && <p className="cu-muted cu-small">Fingerprint · <code>{request.key_fingerprint}</code></p>}
                      <label className="cu-field">
                        <span>Permission</span>
                        <select aria-label={`Permission for ${request.name}`} value={chosen}
                          onChange={event => { setRequestPreset(current => ({ ...current, [request.id]: event.target.value })); }}>
                          {presetOptions.map(item => <option key={item.name} value={item.name}>{presetLabel(item.name)}</option>)}
                        </select>
                      </label>
                      {presetChoice && <p className="cu-muted cu-small">{presetSummary(presetChoice.description, presetChoice.scopes, presetChoice.withholds)}</p>}
                      <label className="cu-check">
                        <input type="checkbox" checked={checked} disabled={pending}
                          onChange={event => { setConfirmed(current => ({ ...current, [request.id]: event.target.checked })); }} />
                        <span>I verified these words match the machine joining the fleet.</span>
                      </label>
                      <div className="cu-actions">
                        <button type="button" className="cu-primary" disabled={!checked || pending || !enrollmentAvailable}
                          onClick={() => { void decide(request.id, true); }}>
                          {pending ? 'Approving…' : `Approve ${request.name}`}
                        </button>
                        <button type="button" className="cu-secondary" disabled={pending} onClick={() => { void decide(request.id, false); }}>Reject</button>
                      </div>
                    </li>
                  );
                })}
              </ul>
            </section>
          )}

          <section className="cu-card" aria-labelledby="cu-code-heading">
            <div className="cu-card__head">
              <div className="cu-card__title">
                <KeyRound size={17} aria-hidden="true" />
                <div>
                  <h3 id="cu-code-heading">Link a new machine</h3>
                  <p>One-time pairing code.</p>
                </div>
              </div>
            </div>
            {enrollmentAvailable ? (
              <form className="cu-form" onSubmit={event => { event.preventDefault(); void createCode(); }}>
                <label className="cu-field">
                  <span>Machine name</span>
                  <input value={name} onChange={event => { setName(event.target.value); }} placeholder="e.g. cedar-01" disabled={busy === 'code'} maxLength={128} />
                </label>
                <label className="cu-field">
                  <span>Permission</span>
                  <select aria-label="Permission for the new machine" value={preset} onChange={event => { setPreset(event.target.value); }}>
                    {presetOptions.map(item => <option key={item.name} value={item.name}>{presetLabel(item.name)}</option>)}
                  </select>
                </label>
                <button type="submit" className="cu-primary" disabled={!name.trim() || busy === 'code'}>
                  {busy === 'code' ? 'Creating…' : 'Create pairing code'}
                </button>
              </form>
            ) : <p className="cu-muted">{state.bridge_available ? (state.error ?? 'Pairing is unavailable until Bridge enrollment is reachable.') : 'Pairing is unavailable while Vrooli Bridge is offline.'}</p>}
            {selectedPreset && <p className="cu-muted cu-small">{presetSummary(selectedPreset.description, selectedPreset.scopes, selectedPreset.withholds)}</p>}
            {code && (
              <div className="cu-code" role="status">
                <div className="cu-card__head">
                  <strong>One-time pairing code</strong>
                  <button type="button" className="cu-secondary" disabled={codeExpired} onClick={() => { void copy('code', code.code); }}>
                    <Copy size={13} aria-hidden="true" />{copied === 'code' ? 'Copied' : 'Copy'}
                  </button>
                </div>
                <code className="cu-code__value">{code.code}</code>
                <details className="cu-details">
                  <summary>Control-plane public key</summary>
                  <code className="cu-code__key">{code.control_plane_public_key}</code>
                  <button type="button" className="cu-secondary" onClick={() => { void copy('key', code.control_plane_public_key); }}>
                    <Copy size={13} aria-hidden="true" />{copied === 'key' ? 'Copied' : 'Copy key'}
                  </button>
                </details>
                {code.expires_at && (
                  <p className="cu-muted cu-small" data-expired={codeExpired ? 'true' : undefined}>
                    {codeExpired ? 'Expired — create a new code.' : codeRemaining !== undefined ? `Expires in ${formatCountdown(codeRemaining)}` : `Expires ${new Date(code.expires_at).toLocaleTimeString()}`}
                  </p>
                )}
              </div>
            )}
          </section>

          <section className="cu-card" aria-labelledby="cu-linked-heading">
            <div className="cu-card__head">
              <div className="cu-card__title">
                <ShieldCheck size={17} aria-hidden="true" />
                <div>
                  <h3 id="cu-linked-heading">Linked machines</h3>
                  <p>Rename, update access or forget a link.</p>
                </div>
              </div>
              <span className="cu-chip" data-tone="muted">{linked.length}</span>
            </div>
            {linked.length === 0 ? (
              <p className="cu-muted">No other machines are linked yet.</p>
            ) : (
              <ul className="cu-linked-list">
                {linked.map(machine => {
                  const id = machine.id;
                  const revoked = machine.revoked === true || machine.status.includes('REVOKED');
                  const online = machine.online === true && machine.heartbeat_fresh === true;
                  const status = revoked ? { label: 'Revoked', tone: 'muted' as const }
                    : online ? (machine.read_access === false ? { label: 'Access needed', tone: 'warn' as const } : { label: 'Online', tone: 'ok' as const })
                    : machine.online ? { label: 'Stale', tone: 'warn' as const } : { label: 'Offline', tone: 'muted' as const };
                  const nameValue = renameDraft[id] ?? machine.name;
                  const currentPreset = presets.find(item => sameScopes(machine.scopes, item.scopes));
                  const chosenName = permissionChoice[id] ?? currentPreset?.name ?? '';
                  const chosenPreset = presets.find(item => item.name === chosenName);
                  const chosenElevated = chosenPreset?.elevated === true || chosenPreset?.grant_level === 'operate' || chosenPreset?.grant_level === 'full';
                  const unchanged = Boolean(chosenPreset && sameScopes(machine.scopes, chosenPreset.scopes));
                  const busyRename = busy === `rename:${id}`;
                  const busyPerm = busy === `perm:${id}`;
                  const busyForget = busy === `forget:${id}`;
                  const lastSeen = machine.heartbeat_age_seconds === undefined ? undefined : formatDuration(machine.heartbeat_age_seconds);
                  const offline = !revoked && (machine.dispatchable === false || machine.heartbeat_fresh === false);
                  const accessText = revoked ? 'Revoked' : machine.read_access === false ? 'Read access needed' : grantLabel(machine.grant_level);
                  const busyGrant = busy === `grant:${id}`;
                  return (
                    <li key={id} className="cu-linked">
                      <details>
                        <summary>
                          <span className="cu-linked__summary">
                            <span>
                              <b>{machine.name}</b>
                              <small>{[machine.os, machine.arch].filter(Boolean).join('/') || machine.platform || 'unknown platform'} · {accessText}</small>
                            </span>
                            <span className="cu-linked__status">
                              <span className="cu-chip" data-tone={status.tone}>{status.label}</span>
                              <ChevronDown size={15} aria-hidden="true" className="cu-chevron" />
                            </span>
                          </span>
                        </summary>
                        <div className="cu-linked__body">
                          {revoked ? (
                            <p className="cu-muted">Revoked. Forget it, then link it again with a new code.</p>
                          ) : (
                            <>
                              {!revoked && (
                                <p className="cu-muted cu-small">
                                  {online ? 'Bridge heartbeat fresh' : 'Bridge heartbeat missing'}{lastSeen ? ` · last seen ${lastSeen} ago` : ''}.
                                  {offline ? ' Check the Bridge node agent and network on this machine, then Refresh.' : ''}
                                </p>
                              )}
                              {!revoked && machine.read_access === false && (
                                <button type="button" className="cu-secondary" disabled={busyGrant} onClick={() => { void grantLinked(machine); }}>
                                  <ShieldCheck size={13} aria-hidden="true" />{busyGrant ? 'Granting…' : 'Grant monitor read access'}
                                </button>
                              )}
                              {offline && machine.readiness && machine.readiness.length > 0 && (
                                <div className="cu-diagnostic">
                                  <strong>Connection check</strong>
                                  <ul>
                                    {machine.readiness.map(fact => (
                                      <li key={fact.identity} data-passed={fact.passed}>
                                        <span aria-hidden="true">{fact.passed ? '✓' : '✕'}</span>{fact.identity.replace(/_/g, ' ')}
                                      </li>
                                    ))}
                                  </ul>
                                </div>
                              )}
                              <form className="cu-rowform" onSubmit={event => { event.preventDefault(); void renameLinked(machine); }}>
                                <label className="cu-field">
                                  <span>Machine name</span>
                                  <input value={nameValue} aria-label={`Rename ${machine.name}`} maxLength={128} disabled={busyRename}
                                    onChange={event => { setRenameDraft(current => ({ ...current, [id]: event.target.value })); }} />
                                </label>
                                <button type="submit" className="cu-secondary" disabled={!nameValue.trim() || nameValue.trim() === machine.name || busyRename}>
                                  <Pencil size={13} aria-hidden="true" />{busyRename ? 'Saving…' : 'Rename'}
                                </button>
                              </form>
                              <div className="cu-rowform">
                                <label className="cu-field">
                                  <span>Permissions</span>
                                  <select aria-label={`Permissions for ${machine.name}`} value={chosenName} disabled={busyPerm}
                                    onChange={event => {
                                      setPermissionChoice(current => ({ ...current, [id]: event.target.value }));
                                      setPermissionConfirm(current => ({ ...current, [id]: false }));
                                    }}>
                                    {!currentPreset && <option value="">Choose a permission…</option>}
                                    {presets.map(item => <option key={item.name} value={item.name}>{presetLabel(item.name)}</option>)}
                                  </select>
                                </label>
                                <button type="button" className="cu-secondary" disabled={!chosenPreset || unchanged || busyPerm || (chosenElevated && permissionConfirm[id] !== true)}
                                  onClick={() => { if (chosenPreset) void applyLinkedPermissions(machine, chosenPreset.name); }}>
                                  <ShieldCheck size={13} aria-hidden="true" />{busyPerm ? 'Applying…' : 'Apply permissions'}
                                </button>
                              </div>
                              {chosenPreset && <p className="cu-muted cu-small">{presetSummary(chosenPreset.description, chosenPreset.scopes, chosenPreset.withholds)}</p>}
                              {chosenPreset && chosenElevated && (
                                <label className="cu-check">
                                  <input type="checkbox" checked={permissionConfirm[id] === true} disabled={busyPerm}
                                    onChange={event => { setPermissionConfirm(current => ({ ...current, [id]: event.target.checked })); }} />
                                  <span>I confirm this grants write or destructive authority on {machine.name}.</span>
                                </label>
                              )}
                              <p className="cu-muted cu-small">Current: {grantLabel(machine.grant_level)}{machine.scopes?.length ? ` · ${machine.scopes.length} scopes` : ''}</p>
                            </>
                          )}
                          <div className="cu-forget">
                            {!forgetOpen[id] ? (
                              <button type="button" className="cu-ghost" onClick={() => { setForgetOpen(current => ({ ...current, [id]: true })); }}>
                                <Trash2 size={13} aria-hidden="true" />Forget machine…
                              </button>
                            ) : (
                              <div className="cu-forget__confirm">
                                <label className="cu-field">
                                  <span>Type <b>{machine.name}</b> to confirm</span>
                                  <input value={forgetDraft[id] ?? ''} aria-label={`Confirm forgetting ${machine.name}`} disabled={busyForget}
                                    onChange={event => { setForgetDraft(current => ({ ...current, [id]: event.target.value })); }} />
                                </label>
                                <p className="cu-muted cu-small">Revokes its credentials and removes the registry record.</p>
                                <div className="cu-actions">
                                  <button type="button" className="cu-danger" disabled={busyForget || (forgetDraft[id] ?? '').trim().toLowerCase() !== machine.name.trim().toLowerCase()}
                                    onClick={() => { void forgetLinked(machine); }}>
                                    <Trash2 size={13} aria-hidden="true" />{busyForget ? 'Forgetting…' : `Forget ${machine.name}`}
                                  </button>
                                  <button type="button" className="cu-secondary" disabled={busyForget}
                                    onClick={() => { setForgetOpen(current => ({ ...current, [id]: false })); setForgetDraft(current => ({ ...current, [id]: '' })); }}>Cancel</button>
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

          <div className="cu-footer">
            <button type="button" className="cu-secondary" disabled={loading} onClick={() => { void refresh(); }}>
              <RefreshCw size={13} aria-hidden="true" />{loading ? 'Refreshing…' : 'Refresh'}
            </button>
            {bridgeLink?.url && (
              <a className="cu-linkinline" href={bridgeLink.url} target="_blank" rel="noopener noreferrer">
                Open in Bridge <ExternalLink size={13} aria-hidden="true" />
              </a>
            )}
            <small className="cu-muted"><CheckCircle2 size={13} aria-hidden="true" /> One current node per machine.</small>
          </div>
        </>
      )}
    </div>
  );
}
