const originInput = document.querySelector('#origin');
const codeInput = document.querySelector('#pairing-code');
const statusNode = document.querySelector('#status');
const inventoryNode = document.querySelector('#inventory');

document.querySelector('#version').textContent = 'v' + chrome.runtime.getManifest().version;
let prepared;
let lastTab;
chrome.storage.local.get(['bridgeOrigin'], values => {
  originInput.value = values.bridgeOrigin || '';
});

document.querySelector('#inspect').addEventListener('click', async () => {
  if (!await chrome.permissions.request({ permissions: ['management'] })) return;
  chrome.management.getAll(items => {
    if (chrome.runtime.lastError) {
      inventoryNode.textContent = `Extension inventory unavailable: ${chrome.runtime.lastError.message}`;
      return;
    }
    const others = items.filter(item => item.id !== chrome.runtime.id && item.type === 'extension');
    inventoryNode.replaceChildren(...others.map(item => {
      const row = document.createElement('p');
      const permissions = [...(item.permissions || []), ...(item.hostPermissions || [])];
      row.textContent = item.enabled
        ? `${item.name} · enabled · Chrome-reported active permissions: ${permissions.join(', ') || 'none'}`
        : `${item.name} · disabled · active permission state unavailable while disabled`;
      return row;
    }));
  });
});

const manual = document.querySelector('#manual');
const share = document.querySelector('#share');
const follow = document.querySelector('#follow');
const followInfo = document.querySelector('#follow-info');
const $ = id => document.querySelector('#' + id);
const picker = $('destinations');
const siteAccess = { origins: ['http://*/*', 'https://*/*'] };
let destinations = [];
let pairing = false;
let expired = false;
let workspaceURL;
let permissionBusy = false;

$('settings').onclick = () => {
  $('options').hidden = !$('options').hidden;
  $('settings').setAttribute('aria-expanded', String(!$('options').hidden));
};
$('open-console').onclick = () => {
  if (workspaceURL) chrome.tabs.create({ url: workspaceURL });
};
$('background').checked = true;
$('background').onchange = () => chrome.storage.local.set({ background: $('background').checked });
async function preferences() {
  const saved = await chrome.storage.local.get(['background', 'acrossSites', 'showPointer', 'closeAgentTabs']);
  $('show-pointer').checked = saved.showPointer !== false;
  $('close-agent-tabs').checked = saved.closeAgentTabs === true;
  $('background').checked = saved.background !== false;
  const granted = await bounded(chrome.permissions.contains(siteAccess), 2000, false).catch(() => false);
  if (!permissionBusy) follow.checked = saved.acrossSites === true && Boolean(granted);
  updateApproval();
}
follow.addEventListener('change', async () => {
  if (permissionBusy) return;
  permissionBusy = true;
  follow.disabled = true;
  followInfo.textContent = 'Checking site access…';
  $('site-settings').hidden = true;
  try {
    // Ask directly in the popup click. A blocked or dismissed dialog must
    // never hold the pairing lock or consume a one-time code.
    const requested = follow.checked;
    const allowed = requested && await bounded(chrome.permissions.request(siteAccess), 8000, false);
    $('site-settings').hidden = !requested || Boolean(allowed);
    follow.checked = Boolean(allowed);
    await chrome.storage.local.set({ acrossSites: follow.checked });
    followInfo.textContent = allowed ? 'Enabled for future shares.' : 'Only the starting site will be shared.';
  } catch {
    follow.checked = false;
    $('site-settings').hidden = false;
    followInfo.textContent = 'Allow site access in Chrome settings.';
  } finally {
    permissionBusy = false;
    follow.disabled = false;
    updateApproval();
  }
});

$('site-settings').onclick = () => chrome.tabs.create({ url: 'chrome://extensions/?id=' + chrome.runtime.id });

function destination() {
  if (prepared?.code || prepared?.pending || manual.open) return;
  return destinations.length === 1 ? destinations[0] : destinations.find(item => item.key === picker.value);
}
function updateApproval() {
  const studio = prepared?.code?.startsWith('studio-');
  const enteringCode = !prepared && manual.open;
  const target = destination();
  const agentSource = rememberedSource || (prepared?.registrationCode ? prepared.source : target?.source) ||
    (prepared?.source && !prepared.fromHost ? prepared.source : undefined);
  $('agent-options').hidden = !agentSource;
  $('agent-source').textContent = agentSource || '';
  const choose = !prepared?.code && !prepared?.pending && !enteringCode && destinations.length > 1;
  const available = Boolean(prepared?.code || prepared?.pending || target || enteringCode || choose);
  $('guide').hidden = available || Boolean(prepared?.registrationOnly);
  $('approval').hidden = !available;
  $('register').hidden = available || !prepared?.registrationOnly;
  $('open-console').hidden = available || !workspaceURL || Boolean(prepared);
  picker.hidden = !choose;
  share.disabled = pairing || (!target && !prepared?.code && !prepared?.pending && !(enteringCode && originInput.value.trim() && codeInput.value.trim()));
  share.textContent = pairing ? 'Connecting…' : 'Share this tab';
  $('request').hidden = !available || enteringCode || (choose && !target);
  $('request').textContent = target?.source || prepared?.source || '';
  $('scope').hidden = !available || $('pair').hidden;
  $('debug-notice').hidden = $('scope').hidden;
  $('scope').textContent = follow.checked ? 'View and control across sites' : 'View and control on this site';
  if (studio) $('scope').textContent += ' · up to 8 hours · people with operator access';
  else $('scope').textContent += ' · up to 8 hours';
  const canReturn = Boolean(lastTab && !prepared && !$('pair').hidden && !enteringCode);
  $('forget-tab').hidden = !canReturn;
  $('return-notice').hidden = !canReturn && ($('scope').hidden || enteringCode || (!target && !prepared?.returnAddress));
  $('return-notice').textContent = canReturn
    ? 'Sharing ended. You can approve the last tab again in the same conversation until ' +
      new Date(lastTab.until).toLocaleString(undefined, { weekday: 'short', hour: 'numeric', minute: '2-digit' }) + '.'
    : 'Sharing ends after eight hours. For up to a day, you can approve this tab again in the same conversation.';
  // For a pending grant, show only the conversation bound to the same
  // origin and request. A different active chat must not supply its title.
  const conversation = prepared?.code && !prepared.fromHost
    ? destinations.find(item => item.source === prepared.source && item.id && item.id === prepared.requestId)
    : target;
  if (!$('pair').hidden) $('title').textContent = studio ? 'Share with Device Control' : conversation?.label || (available ? 'Share with Web Console' : prepared ? 'Receive tab requests' : 'Share this tab');
}
picker.onchange = updateApproval;

manual.addEventListener('toggle', updateApproval);
originInput.addEventListener('input', updateApproval);
codeInput.addEventListener('input', updateApproval);

share.addEventListener('click', async () => {
  if (share.disabled) return;
  if (prepared && prepared.expiresAt <= Date.now()) return refreshShare();
  pairing = true;
  updateApproval();
  try {
    await pairTab();
  } catch {
    setStatus('Could not reach the extension. Reopen it and try again.');
  } finally {
    pairing = false;
    updateApproval();
  }
});

async function bounded(operation, ms, fallback) {
  let timer;
  try {
    return await Promise.race([operation, new Promise(resolve => {
      timer = setTimeout(() => resolve(fallback), ms);
    })]);
  } finally { clearTimeout(timer); }
}

async function pairTab() {
  setStatus('Checking this tab…');
  const approved = prepared;
  if (approved?.pending) {
    const activeTabs = await bounded(chrome.tabs.query({ active: true, currentWindow: true }), 5000, null);
    if (!activeTabs) return setStatus('Chrome did not return this tab. Try again.');
    const [tab] = activeTabs;
    if (!tab?.id || !/^https?:\/\//i.test(tab.url || '')) return setStatus('Open a website in this tab first.');
    const reply = await bounded(chrome.runtime.sendMessage({ type: 'PENDING_SHARE_TAB', tabId: tab.id, tabURL: tab.url }), 35000, null);
    if (!reply) return setStatus('No response. Reopen the extension to check sharing.');
    if (!reply.ok) return setStatus(reply.error || 'Could not share this tab. Try again.');
    await refreshShare();
    setStatus('Tab ready. Return to Web Console and send the agent prompt.');
    return;
  }
  const target = destination();
  const origin = approved?.origin || normalizeOrigin(originInput.value);
  const pairingCode = approved?.code || codeInput.value.trim();
  if (!target && (!origin || !pairingCode)) return setStatus('Check the bridge address and code.');
  const tabs = await bounded(chrome.tabs.query({ active: true, currentWindow: true }), 5000, null);
  if (!tabs) return setStatus('Chrome did not return this tab. Try again.');
  const [tab] = tabs;
  if (!tab?.id || !/^https?:\/\//i.test(tab.url || '')) return setStatus('Open a website in this tab first.');
  if (prepared?.code !== approved?.code || target?.key !== destination()?.key) return setStatus('Conversation changed. Try again.');
  if (!target && !approved) chrome.storage.local.set({ bridgeOrigin: origin });
  const request = target ? { type: 'SHARE_FROM_CHROME', workspace: target.key } :
    { type: 'PAIR_SELECTED_TAB', origin, pairingCode, prepared: Boolean(approved), source: approved?.source, expiresAt: approved?.expiresAt };
  setStatus('');
  const reply = await bounded(chrome.runtime.sendMessage({ ...request, background: $('background').checked,
    acrossSites: follow.checked && !permissionBusy, tabId: tab.id, tabURL: tab.url }), 35000, null);
  if (!reply) {
    setStatus('No response. Reopen the extension to check sharing.');
    return refreshShare();
  }
  await refreshShare();
  if (!reply?.ok) setStatus(reply?.error || 'Bridge pairing failed.');
  codeInput.value = '';
}

document.querySelector('#revoke').addEventListener('click', async () => {
  const reply = await chrome.runtime.sendMessage({ type: 'REVOKE_SELECTED_TAB' });
  await refreshShare();
  setStatus(reply?.error || 'Sharing stopped.');
});

function normalizeOrigin(raw) {
  try {
    const parsed = new URL(raw.trim());
    if (!['http:', 'https:'].includes(parsed.protocol) || parsed.username || parsed.password || parsed.pathname !== '/' || parsed.search || parsed.hash) return '';
    if (parsed.protocol === 'http:' && !['localhost', '127.0.0.1', '[::1]'].includes(parsed.hostname)) return '';
    return parsed.origin;
  } catch { return ''; }
}

function setStatus(message) { statusNode.textContent = message; }


const remember = document.querySelector('#remember');
const forget = document.querySelector('#forget');
let rememberedSource;
let registering = false;
const agentTabs = $('agent-tabs');
agentTabs.addEventListener('change', async () => {
  const offer = !rememberedSource && prepared?.registrationCode ? prepared : undefined;
  const target = rememberedSource || offer ? undefined : destination();
  const source = rememberedSource || offer?.source || target?.source ||
    (prepared?.source && !prepared.fromHost ? prepared.source : undefined);
  if (!source || agentTabs.disabled) return;
  const enabled = agentTabs.checked;
  agentTabs.disabled = true;
  $('agent-status').textContent = enabled ? 'Connecting to Web Console…' : '';
  try {
    let request = { type: 'SET_AGENT_TABS', enabled, source };
    if (target) request = { type: 'ENABLE_AGENT_TABS', workspace: target.key, source };
    if (offer) request = { type: 'REMEMBER_HOST', source, api: offer.api, origin: offer.origin,
      code: offer.code, expiresAt: offer.expiresAt, agentTabs: true };
    const reply = await chrome.runtime.sendMessage(request);
    if (!reply?.ok) return setStatus(reply?.error || 'Could not save agent access.');
    setStatus(enabled ? 'Agent tabs enabled.' : 'Agent tabs disabled.');
  } catch {
    setStatus('Could not confirm agent tab access. Check your settings.');
  } finally {
    agentTabs.disabled = false;
    await refreshShare();
  }
});

async function changeHost(message) {
  const reply = await chrome.runtime.sendMessage(message);
  await refreshShare();
  if (!reply?.ok) return setStatus('Could not change browser registration. Check permissions and try again.');
  if (reply.offline) return setStatus('Forgot this browser locally. The service could not confirm removal.');
  if (message.type === 'REMEMBER_HOST' && prepared?.code) return;
  setStatus(message.type === 'REMEMBER_HOST' ? 'Registration requested. Waiting for a tab request…' : 'Stopped receiving requests.');
}

remember.onclick = () => {
  if (!prepared) return;
  const { source, api, origin, code, expiresAt } = prepared;
  changeHost({ type: 'REMEMBER_HOST', source, api, origin, code, expiresAt });
};
$('register').onclick = () => remember.onclick();
forget.onclick = () => changeHost({ type: 'FORGET_HOST', source: rememberedSource });
$('forget-tab').onclick = async () => {
  if (!lastTab) return;
  const reply = await chrome.runtime.sendMessage({ type: 'FORGET_SELECTED_TAB', tabId: lastTab.tabId });
  if (!reply?.ok) setStatus('Could not forget the last tab. Try again.');
};

let refreshTimer;
let revision = 0;
async function refreshShare() {
  const current = ++revision;
  const state = await bounded(chrome.runtime.sendMessage({ type: 'SELECTED_TAB_STATUS' }), 5000, null);
  if (!state) return setStatus('Chrome stopped responding. Reopen the extension.');
  const { pending, localRecording, retained, pendingShare } = await chrome.storage.session.get(['pending', 'localRecording', 'retained', 'pendingShare']);
  const { host, lastConsole, agentTabsAllowed } = await chrome.storage.local.get(['host', 'lastConsole', 'agentTabsAllowed']);
  let library;
  if (state.libraries?.length && localRecording?.recording?.state === 'stopped') {
    const [tab] = await bounded(chrome.tabs.query({active:true, currentWindow:true}), 3000, []);
    library = state.libraries.find(item => item.tabId === tab?.id && tab.url?.startsWith(item.source + '/'));
  }
  const local = host?.source || lastConsole;
  workspaceURL = /^http:\/\/(localhost|127\.0\.0\.1)(:\d+)?$/.test(local) ? local : undefined;
  if (current !== revision) return;
  clearTimeout(refreshTimer);
  const previous = prepared;
  const pendingShareValue = pendingShare?.expiresAt > Date.now() ? pendingShare : null;
  prepared = pendingShareValue ? { ...pendingShareValue, pending: true } : pending?.expiresAt > Date.now() ? pending : null;
  lastTab = retained?.until > Date.now() ? { tabId: retained.tabId, until: retained.until } : undefined;
  if (prepared || state.sharing) expired = false;
  else if ((pending || previous)?.expiresAt <= Date.now()) expired = true;
  if (prepared?.code !== previous?.code || prepared?.registrationOnly !== previous?.registrationOnly) {
    manual.open = false;
    codeInput.value = '';
    setStatus('');
  }
  destinations = state.workspaces || [];
  if (destinations.length > 1) {
    const previousKey = picker.value;
    picker.replaceChildren(new Option('Choose a conversation', ''), ...destinations.map(item =>
      new Option([item.label, item.source].filter(Boolean).join(' · '), item.key)));
    picker.value = previousKey;
  }
  $('waiting').textContent = expired ? 'Request expired' : 'Choose My Chrome in Device Control or open a local Web Console conversation, then return to this tab.';
  if (!prepared && !state.sharing && !state.pairing && !destinations.length && !manual.open) {
    refreshTimer = setTimeout(refreshShare, 2000);
  }
  rememberedSource = host?.source;
  registering = Boolean(host?.registering);
  agentTabs.disabled = registering || Boolean(state.enablingAgentTabs);
  agentTabs.checked = host?.agentTabs === true || agentTabsAllowed === true || Boolean(state.enablingAgentTabs);
  $('agent-status').textContent = state.agentTabError || (registering ? 'Registering Chrome…' :
    state.enablingAgentTabs ? 'Connecting to Web Console…' : '');

  remember.hidden = Boolean(host) || !prepared?.registrationCode;
  forget.hidden = !host;
  document.querySelector('#registration').hidden = remember.hidden && forget.hidden;
  document.querySelector('#host').textContent = host
    ? `${host.registering ? 'Registering with' : 'Remembered'} ${host.source} via ${host.api}.`
    : `Allow ${prepared?.source} to open a start tab or Google Cloud after restart. You approve each share.`;
  document.querySelector("#manual").hidden = Boolean(prepared);
  if (prepared && !state.sharing) refreshTimer = setTimeout(refreshShare, prepared.expiresAt - Date.now() + 1);
  const recording = localRecording?.recording;
  const capturing = recording?.state === 'recording';
  const importing = Boolean(library && recording?.events.length && !capturing && !prepared && !state.sharing && !state.pairing && !registering && !state.enablingAgentTabs);
  $('pair').hidden = Boolean(state.sharing || state.pairing || capturing || importing);
  $('take-over').hidden = !state.agentTab;
  $('close-option').hidden = !agentTabs.checked;
  $('recorder').hidden = Boolean(state.sharing || state.pairing || state.enablingAgentTabs || registering || (!recording && prepared));
  $('recorder').dataset.state = recording?.state || 'idle';
  $('start-steps').hidden = Boolean(recording);
  $('stop-steps').hidden = !capturing;
  $('save-steps').hidden = !recording || capturing || !recording.events.length;
  const sendSteps = $('send-steps');
  sendSteps.hidden = !library || $('save-steps').hidden;
  if (!sendSteps.hidden) {
    sendSteps.textContent = 'Send steps to ' + library.source;
    sendSteps.onclick = async () => {
      sendSteps.disabled = true;
      const result = await chrome.runtime.sendMessage({ type: 'RECORDING_SEND', key: library.key, id: recording.id }).catch(() => null);
      sendSteps.disabled = false;
      if (result?.ok) window.close();
      else setStatus('Open Library → New on this tab and try again. Your draft is still here.');
    };
  }
  $('discard-steps').hidden = !recording;
  $('record-title').textContent = capturing ? 'Recording this page' : recording ? 'Recording stopped' : 'Record steps';
  const count = recording?.events.length || 0;
  const steps = count === 1 ? '1 step' : count + ' steps';
  $('record-info').textContent = capturing
    ? steps + ' · Stops on a sensitive field, page change or tab switch, or after 5 minutes.'
    : recording ? steps + ' · Draft expires at ' + new Date(localRecording.expiresAt).toLocaleTimeString() +
        (count ? (library ? '. Review the destination before sending.' : '. Open Device Control → Library → New, then open this popup there. Or save a file.') : '. Discard this draft to record again.')
    : 'Keep clicks, scrolls and text placeholders on this device. No field values, URLs or screenshots.';
  $('registration').hidden ||= Boolean(state.pairing);
  $('settings').hidden = Boolean(capturing || state.pairing || (state.sharing && !state.agentTab));
  if ($('settings').hidden) {
    $('options').hidden = true;
    $('settings').setAttribute('aria-expanded', 'false');
  }
  $('revoke').hidden = !state.sharing;
  $('main').dataset.state = state.sharing && state.connected ? 'live' : state.pairing ? 'busy' : 'idle';
  updateApproval();
  const saving = Boolean(state.enablingAgentTabs || registering);
  if (!capturing && !importing && statusNode.dataset.recording === 'true') setStatus('');
  statusNode.dataset.recording = String(capturing || importing);
  if (capturing) {
    $('title').textContent = 'Local only';
    setStatus('This extension is not sharing the tab.');
  } else if (saving) {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(refreshShare, 500);
    setStatus('');
  } else if (state.sharing) {
    $('title').textContent = state.observing ? 'View only' : state.connected ? (state.agentTab ? 'Agent tab connected' : 'Sharing this tab') : 'Connecting…';
    setStatus('Until ' + new Date(state.expiresAt).toLocaleTimeString() + ' · Stop before entering secrets.');
    refreshTimer = setTimeout(refreshShare, 1000);
  } else if (state.pairing) {
    $('title').textContent = 'Connecting…';
    setStatus('');
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(refreshShare, 500);
  } else if (state.error) {
    setStatus(state.error);
  } else if (importing) {
    $('title').textContent = 'Create a program';
    setStatus('Send a draft to Device Control for review. It won’t run until you start it.');
  } else if (state.agentTabError) {
    setStatus($('options').hidden ? 'Check agent access in Sharing settings.' : '');
  } else if (prepared?.pending) {
    setStatus('Share this tab for Web Console. Return there to send the agent prompt.');
  } else if (statusNode.dataset.saving === 'true') {
    setStatus(host?.agentTabs ? 'Agent tabs enabled.' : host ? 'Browser registered.' : 'Registration failed. Try again.');
  } else if (statusNode.dataset.active === 'true') {
    setStatus('Sharing ended.');
  }
  statusNode.dataset.saving = String(saving);
  statusNode.dataset.active = String(state.sharing);
}
preferences().catch(() => {});
refreshShare();

// A worker can finish registering or receive a request while the popup is open.
chrome.storage.onChanged.addListener((changes, area) => {
  if ((area === 'local' && (changes.host || changes.agentTabsAllowed)) || (area === 'session' && (changes.pending || changes.localRecording || changes.retained || changes.pendingShare || changes.pendingTabs))) refreshShare();
});

$('show-pointer').onchange = () => chrome.storage.local.set({ showPointer: $('show-pointer').checked });
$('close-agent-tabs').onchange = () => chrome.storage.local.set({ closeAgentTabs: $('close-agent-tabs').checked });
$('take-over').onclick = async () => {
  const reply = await chrome.runtime.sendMessage({ type: 'TAKE_OVER_TAB' }).catch(() => null);
  await refreshShare();
  if (!reply?.ok) setStatus('Could not open the agent tab. Check whether it is still available.');
};
for (const name of ['start','stop','save','discard']) {
  const button = $(name + '-steps');
  button.onclick = async () => {
    button.disabled = true;
    try {
      const reply = await chrome.runtime.sendMessage({ type: 'RECORDING_' + name.toUpperCase() });
      if (reply?.privateAddress) return setStatus('Finish sign-in in Chrome, then record on a page without credentials in its address.');
      if (!reply?.ok) return setStatus(name === 'start' ? 'Open a website in a regular tab and try again.' : 'This recording is no longer available.');
      if (reply.recording) {
        const file = new Blob([JSON.stringify(reply.recording, null, 2)], {type: 'application/json'});
        const link = document.createElement('a');
        link.download = 'device-control-steps-' + reply.recording.id + '.json';
        link.href = URL.createObjectURL(file);
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 1000);
      }
      setStatus('');
      await refreshShare();
    } catch {
      setStatus('Could not update this recording. Reopen the extension.');
    } finally {
      button.disabled = false;
    }
  };
}
