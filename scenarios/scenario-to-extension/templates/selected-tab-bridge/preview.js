chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== chrome.runtime.id || message?.type !== 'TAB_SNAPSHOT') return;
  const timer = setTimeout(() => respond(null), 2500);
  snapshot(message.streamId).then(respond, () => respond(null)).finally(() => clearTimeout(timer));
  return true;
});

async function snapshot(streamId) {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: false,
    video: { mandatory: { chromeMediaSource: 'tab', chromeMediaSourceId: streamId } },
  });
  try {
    const video = document.createElement('video');
    video.srcObject = stream;
    await video.play();
    await new Promise(resolve => video.requestVideoFrameCallback(resolve));
    const canvas = document.createElement('canvas');
    const scale = Math.min(1, 1280 / Math.max(video.videoWidth, video.videoHeight));
    canvas.width = Math.round(video.videoWidth * scale);
    canvas.height = Math.round(video.videoHeight * scale);
    canvas.getContext('2d').drawImage(video, 0, 0, canvas.width, canvas.height);
    const data = canvas.toDataURL('image/jpeg', 0.72).split(',')[1];
    if (!data || data.length > 1398100) return null;
    return { data, width: canvas.width, height: canvas.height, media_type: 'image/jpeg', captured_at: new Date().toISOString() };
  } finally {
    for (const track of stream.getTracks()) track.stop();
  }
}
