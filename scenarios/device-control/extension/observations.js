// Read-only console and network observation over the lease-scoped debugger
// attachment. The extension never exposes a raw CDP endpoint or command verb:
// only the fixed modalities and bounded projections below can leave the worker.
// Every stream is bound to the active selected-tab lease and its granted URL
// scope, and the debugger attachment is shared with the existing preview and
// trusted-input paths.

const observationModalities = new Set(['console', 'network']);
const observationMaxTextBytes = 8 * 1024;
const observationMaxConsoleArgs = 32;
const observationMaxConsoleValueBytes = 4 * 1024;
const observationDomains = {
  console: ['Runtime.enable', 'Log.enable'],
  network: ['Network.enable'],
};
const observationDisable = {
  'Runtime.enable': 'Runtime.disable',
  'Log.enable': 'Log.disable',
  'Network.enable': 'Network.disable',
};

function boundedObservationText(value, limit = observationMaxTextBytes) {
  let text;
  if (typeof value === 'string') {
    text = value;
  } else if (value === undefined || value === null) {
    text = '';
  } else {
    try {
      const encoded = JSON.stringify(value);
      text = typeof encoded === 'string' ? encoded : String(value);
    } catch {
      text = String(value);
    }
  }
  if (text.length > limit * 4) text = text.slice(0, limit * 4);
  const bytes = new TextEncoder().encode(text);
  if (bytes.length <= limit) return text;
  return new TextDecoder().decode(bytes.slice(0, limit));
}

function observationConsoleArg(arg) {
  if (!arg || typeof arg !== 'object') return '';
  if (typeof arg.unserializableValue === 'string') {
    return boundedObservationText(arg.unserializableValue, observationMaxConsoleValueBytes);
  }
  if (typeof arg.value === 'string') {
    return boundedObservationText(arg.value, observationMaxConsoleValueBytes);
  }
  if (arg.value !== undefined && arg.value !== null) {
    return boundedObservationText(arg.value, observationMaxConsoleValueBytes);
  }
  if (typeof arg.description === 'string') {
    return boundedObservationText(arg.description, observationMaxConsoleValueBytes);
  }
  return typeof arg.type === 'string' ? boundedObservationText(arg.type, 64) : '';
}

// Project one raw CDP protocol event into the same bounded contract the Go
// observer and managed Playwright session use. Unsupported methods yield no
// event; no raw protocol payload or debugger handle leaves this function.
function projectObservationEvent(method, params) {
  if (!method || !params || typeof params !== 'object') return undefined;
  switch (method) {
    case 'Runtime.consoleAPICalled': {
      const args = Array.isArray(params.args) ? params.args.slice(0, observationMaxConsoleArgs) : [];
      return {
        modality: 'console',
        kind: 'console',
        data: {
          type: typeof params.type === 'string' ? boundedObservationText(params.type, 64) : '',
          values: args.map(observationConsoleArg),
        },
      };
    }
    case 'Runtime.exceptionThrown': {
      const details = params.exceptionDetails && typeof params.exceptionDetails === 'object' ? params.exceptionDetails : {};
      return {
        modality: 'console',
        kind: 'exception',
        data: {
          text: boundedObservationText(details.text),
          url: boundedObservationText(details.url),
        },
      };
    }
    case 'Log.entryAdded': {
      const entry = params.entry && typeof params.entry === 'object' ? params.entry : {};
      return {
        modality: 'console',
        kind: 'log',
        data: {
          level: boundedObservationText(entry.level, 64),
          text: boundedObservationText(entry.text),
          url: boundedObservationText(entry.url),
        },
      };
    }
    case 'Network.requestWillBeSent': {
      const request = params.request && typeof params.request === 'object' ? params.request : {};
      return {
        modality: 'network',
        kind: 'request',
        data: {
          request_id: boundedObservationText(params.requestId, 256),
          method: boundedObservationText(request.method, 32),
          url: boundedObservationText(request.url),
          resource_type: boundedObservationText(params.type, 64),
        },
      };
    }
    case 'Network.responseReceived': {
      const response = params.response && typeof params.response === 'object' ? params.response : {};
      return {
        modality: 'network',
        kind: 'response',
        data: {
          request_id: boundedObservationText(params.requestId, 256),
          status: typeof response.status === 'number' ? response.status : 0,
          url: boundedObservationText(response.url),
          mime_type: boundedObservationText(response.mimeType, 256),
        },
      };
    }
    case 'Network.loadingFailed':
      return {
        modality: 'network',
        kind: 'failure',
        data: {
          request_id: boundedObservationText(params.requestId, 256),
          error_text: boundedObservationText(params.errorText),
          resource_type: boundedObservationText(params.type, 64),
        },
      };
    default:
      return undefined;
  }
}

function parseObservationModalities(values) {
  if (!Array.isArray(values)) return null;
  const selected = [];
  for (const raw of values) {
    if (typeof raw !== 'string') return null;
    const name = raw.trim().toLowerCase();
    if (!observationModalities.has(name)) return null;
    if (!selected.includes(name)) selected.push(name);
  }
  return selected.length > 0 ? selected : null;
}

function observationStreams(lease) {
  if (!lease.observations) lease.observations = new Map();
  return lease.observations;
}

function observationEnabledDomains(lease) {
  if (!lease.observationDomains) lease.observationDomains = new Set();
  return lease.observationDomains;
}

function desiredObservationDomains(lease) {
  const desired = new Set();
  for (const stream of lease.observations?.values() || []) {
    for (const modality of stream.modalities) {
      for (const method of observationDomains[modality] || []) desired.add(method);
    }
  }
  return desired;
}

async function syncObservationDomains(lease) {
  if (!leaseIsLive(lease)) return;
  const enabled = observationEnabledDomains(lease);
  const desired = desiredObservationDomains(lease);
  const target = { tabId: lease.tabId };
  for (const method of Array.from(enabled)) {
    if (desired.has(method)) continue;
    enabled.delete(method);
    await tabDeadline(chrome.debugger.sendCommand(target, observationDisable[method]), 1500).catch(() => {});
  }
  for (const method of desired) {
    if (enabled.has(method)) continue;
    await tabDeadline(chrome.debugger.sendCommand(target, method), 4000);
    if (!leaseIsLive(lease)) return;
    enabled.add(method);
  }
}

async function startObservationStream(command, lease) {
  const requestId = command.request_id;
  if (!requestId) return;
  if (!leaseIsLive(lease)) return revokeLease(lease);
  const modalities = parseObservationModalities(command.modalities);
  if (!modalities) return send({ type: 'error', request_id: requestId, error: 'invalid_modalities' });
  if (!lease.profile.view) return send({ type: 'denied', request_id: requestId, reason: 'view_disabled' });
  const tab = await commandTab(lease, requestId);
  if (!tab) return;
  try {
    const [proof] = await tabDeadline(chrome.scripting.executeScript({
      target: { tabId: lease.tabId }, args: [tab.url, fieldPolicyFor(lease)], func: inspectPage,
    }), 2500);
    if (!leaseIsLive(lease)) return revokeLease(lease);
    if (proof?.result?.private) return send({ type: 'denied', request_id: requestId, reason: 'private_content' });
    if (proof?.result?.origin && proof.result.origin !== new URL(tab.url).origin) {
      return send({ type: 'error', request_id: requestId, error: 'page_changed' });
    }
  } catch {
    if (leaseIsLive(lease)) send({ type: 'error', request_id: requestId, error: 'observation_unavailable' });
    return;
  }
  const streams = observationStreams(lease);
  const stream = { modalities: new Set(modalities), started: false };
  streams.set(requestId, stream);
  try {
    const target = await tabDeadline(attachDebugger(lease), 5000);
    if (!target || !leaseIsLive(lease)) {
      streams.delete(requestId);
      if (leaseIsLive(lease)) send({ type: 'error', request_id: requestId, error: 'observation_unavailable' });
      return;
    }
    await syncObservationDomains(lease);
  } catch {
    streams.delete(requestId);
    if (leaseIsLive(lease)) {
      await syncObservationDomains(lease).catch(() => {});
      send({ type: 'error', request_id: requestId, error: 'observation_unavailable' });
    }
    return;
  }
  if (!leaseIsLive(lease) || streams.get(requestId) !== stream) return;
  stream.started = true;
  send({ type: 'observation_started', request_id: requestId, url: tab.url });
}

async function stopObservationStream(command, lease) {
  const requestId = command.request_id;
  if (!requestId) return;
  if (!lease?.observations?.has(requestId)) {
    if (leaseIsLive(lease)) send({ type: 'observation_stopped', request_id: requestId });
    return;
  }
  lease.observations.delete(requestId);
  await syncObservationDomains(lease).catch(() => {});
  if (leaseIsLive(lease)) send({ type: 'observation_stopped', request_id: requestId });
}

function stopObservationStreams(lease, failure = { type: 'error', error: 'observation_interrupted' }) {
  if (!lease?.observations?.size) return;
  const requestIds = Array.from(lease.observations.keys());
  lease.observations.clear();
  if (!leaseIsLive(lease) || lease.revoking) return;
  for (const requestId of requestIds) send({ ...failure, request_id: requestId });
  void syncObservationDomains(lease).catch(() => {});
}

function handleObservationEvent(target, method, params) {
  const lease = active;
  if (!lease || !leaseIsLive(lease) || target?.tabId !== lease.tabId ||
      !lease.observations?.size || !lease.debuggerReady) return;
  if (lease.currentURL && (!withinShare(lease, lease.currentURL) || (!lease.agentTab && credentialAddress(lease.currentURL)))) return;
  const observation = projectObservationEvent(method, params);
  if (!observation) return;
  for (const [requestId, stream] of lease.observations) {
    if (!stream.started || !stream.modalities.has(observation.modality)) continue;
    send({
      type: 'observation_event', request_id: requestId,
      modality: observation.modality, kind: observation.kind, data: observation.data,
    });
  }
}

// A navigation can leave a login prompt or an unrelated document open. Do not
// keep relaying events until the approved scope and private-content guard pass.
async function recheckObservationPrivacy(lease) {
  if (!lease?.observations?.size || !leaseIsLive(lease)) return;
  try {
    const tab = await sharedTab(lease);
    if (!tab || !leaseIsLive(lease)) return;
    if (!lease.agentTab && credentialAddress(tab.url)) {
      stopObservationStreams(lease, { type: 'denied', reason: 'private_content' });
      return;
    }
    const [proof] = await tabDeadline(chrome.scripting.executeScript({
      target: { tabId: lease.tabId }, args: [tab.url, fieldPolicyFor(lease)], func: inspectPage,
    }), 2500);
    if (proof?.result?.private && leaseIsLive(lease)) {
      stopObservationStreams(lease, { type: 'denied', reason: 'private_content' });
    }
  } catch {
    // A navigation or detached debugger stops the stream through its own path.
  }
}
