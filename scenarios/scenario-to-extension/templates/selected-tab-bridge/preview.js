// The worker verifies the tab and origin for each request. Never buffer
// frames or retain the track after the viewer leaves or the grant expires.
let current;
let idleTimer;

function release() {
  clearTimeout(idleTimer);
  const previous = current;
  current = undefined;
  previous?.stream.getTracks().forEach(track => track.stop());
}

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== chrome.runtime.id || message?.type !== 'TAB_SNAPSHOT') return;
  if (!message.sessionId || !Number.isFinite(message.expiresAt) || message.expiresAt <= Date.now()) {
    respond(null);
    return;
  }
  clearTimeout(idleTimer);
  const controller = new AbortController();
  const timer = setTimeout(() => {
    controller.abort();
    release();
    respond(null);
  }, Math.min(2500, message.expiresAt - Date.now()));
  snapshot(message, controller.signal).catch(() => null).then(frame => {
    clearTimeout(timer);
    if (controller.signal.aborted) return;
    if (!frame || message.expiresAt <= Date.now()) {
      release();
      respond(null);
      return;
    }
    idleTimer = setTimeout(release, Math.min(5000, message.expiresAt - Date.now()));
    respond(frame);
  });
  return true;
});

async function snapshot({ streamId, sessionId }, signal) {
  if (streamId) {
    release();
    const stream = await navigator.mediaDevices.getUserMedia({
      audio: false,
      video: { mandatory: { chromeMediaSource: 'tab', chromeMediaSourceId: streamId } },
    });
    if (signal.aborted) {
      stream.getTracks().forEach(track => track.stop());
      return null;
    }
    current = { sessionId, stream };
  }
  if (current?.sessionId !== sessionId) return null;
  const track = current.stream.getVideoTracks()[0];
  if (!track || track.readyState === 'ended') return null;
  let frame;
  try {
    // Offscreen documents may never paint a video element. Read the tab track directly.
    frame = await new ImageCapture(track).grabFrame();
    if (signal.aborted) return null;
    const canvas = document.createElement('canvas');
    const scale = Math.min(1, 1280 / Math.max(frame.width, frame.height));
    canvas.width = Math.round(frame.width * scale);
    canvas.height = Math.round(frame.height * scale);
    canvas.getContext('2d').drawImage(frame, 0, 0, canvas.width, canvas.height);
    const data = canvas.toDataURL('image/jpeg', 0.72).split(',')[1];
    if (!data || data.length > 1398100) return null;
    return { data, width: canvas.width, height: canvas.height, media_type: 'image/jpeg', captured_at: new Date().toISOString() };
  } finally {
    frame?.close();
  }
}
