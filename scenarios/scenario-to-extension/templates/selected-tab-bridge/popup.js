const originInput = document.querySelector('#origin');
const codeInput = document.querySelector('#pairing-code');
const statusNode = document.querySelector('#status');
const inventoryNode = document.querySelector('#inventory');

document.querySelector('#version').textContent = 'v' + chrome.runtime.getManifest().version;
let prepared;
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
  const saved = await chrome.storage.local.get(['background', 'acrossSites']);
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
  if (prepared?.code || manual.open) return;
  return destinations.length === 1 ? destinations[0] : destinations.find(item => item.key === picker.value);
}
function updateApproval() {
  const enteringCode = !prepared && manual.open;
  const target = destination();
  const agentSource = rememberedSource || (prepared?.registrationCode ? prepared.source : target?.source);
  $('agent-options').hidden = !agentSource;
  $('agent-source').textContent = agentSource || '';
  const choose = !prepared?.code && !enteringCode && destinations.length > 1;
  const available = Boolean(prepared?.code || target || enteringCode || choose);
  $('guide').hidden = available || Boolean(prepared?.registrationOnly);
  $('approval').hidden = !available;
  $('register').hidden = available || !prepared?.registrationOnly;
  $('open-console').hidden = available || !workspaceURL || Boolean(prepared);
  picker.hidden = !choose;
  share.disabled = pairing || (!target && !prepared?.code && !(enteringCode && originInput.value.trim() && codeInput.value.trim()));
  share.textContent = pairing ? 'Connecting…' : 'Share this tab';
  $('request').hidden = !available || enteringCode || (choose && !target);
  $('request').textContent = target?.source || prepared?.source || '';
  $('scope').hidden = !available || $('pair').hidden;
  $('scope').textContent = follow.checked ? 'View and control across sites' : 'View and control on this site';
  if (!$('pair').hidden) $('title').textContent = target?.label || (available ? 'Share with Web Console' : prepared ? 'Receive tab requests' : 'Web Console');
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
    acrossSites: follow.checked && !permissionBusy, tabId: tab.id, tabURL: tab.url, tabTitle: tab.title || '' }), 35000, null);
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
  const source = rememberedSource || offer?.source || target?.source;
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

let refreshTimer;
let revision = 0;
async function refreshShare() {
  const current = ++revision;
  const state = await bounded(chrome.runtime.sendMessage({ type: 'SELECTED_TAB_STATUS' }), 5000, null);
  if (!state) return setStatus('Chrome stopped responding. Reopen the extension.');
  const { pending } = await chrome.storage.session.get("pending");
  const { host, lastConsole } = await chrome.storage.local.get(['host', 'lastConsole']);
  const local = host?.source || lastConsole;
  workspaceURL = /^http:\/\/(localhost|127\.0\.0\.1)(:\d+)?$/.test(local) ? local : undefined;
  if (current !== revision) return;
  clearTimeout(refreshTimer);
  const previous = prepared;
  prepared = pending?.expiresAt > Date.now() ? pending : null;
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
  $('waiting').textContent = expired ? 'Request expired' : 'Open a local Web Console conversation.';
  if (!prepared && !state.sharing && !state.pairing && !destinations.length && !manual.open) {
    refreshTimer = setTimeout(refreshShare, 2000);
  }
  rememberedSource = host?.source;
  registering = Boolean(host?.registering);
  agentTabs.disabled = registering || Boolean(state.enablingAgentTabs);
  agentTabs.checked = host?.agentTabs === true || Boolean(state.enablingAgentTabs);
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
  $('pair').hidden = Boolean(state.sharing || state.pairing);
  $('registration').hidden ||= Boolean(state.pairing);
  $('settings').hidden = Boolean(state.pairing || (state.sharing && !state.agentTab));
  if ($('settings').hidden) {
    $('options').hidden = true;
    $('settings').setAttribute('aria-expanded', 'false');
  }
  $('revoke').hidden = !state.sharing;
  $('main').dataset.state = state.sharing && state.connected ? 'live' : state.pairing ? 'busy' : 'idle';
  updateApproval();
  const saving = Boolean(state.enablingAgentTabs || registering);
  if (saving) {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(refreshShare, 500);
    setStatus('');
  } else if (state.sharing) {
    $('title').textContent = state.connected ? (state.agentTab ? 'Agent tab connected' : 'Sharing this tab') : 'Connecting…';
    setStatus('Until ' + new Date(state.expiresAt).toLocaleTimeString() + ' · Stop before entering secrets.');
    refreshTimer = setTimeout(refreshShare, 1000);
  } else if (state.pairing) {
    $('title').textContent = 'Connecting…';
    setStatus('');
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(refreshShare, 500);
  } else if (state.error) {
    setStatus(state.error);
  } else if (state.agentTabError) {
    setStatus($('options').hidden ? 'Check agent access in Sharing settings.' : '');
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
  if ((area === 'local' && changes.host) || (area === 'session' && changes.pending)) refreshShare();
});
