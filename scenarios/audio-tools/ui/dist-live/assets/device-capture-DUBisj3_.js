const e=`# Phone microphone experiments

Run \`scenarios/device-control/ops/device-capture-session.sh\` from the repository root with Audio Tools running on port 23345. The Moto G7 fixture uses an existing unlock profile, opens Chrome, and taps the microphone. Check that the page shows **Stop voice input** and a moving peak meter. The flow result confirms device actions only. Chrome site permission belongs to the exact origin \`http://localhost:23345\`.

Keep the phone visible with the capture page in front. Stop from the microphone button. The recorder also stops on hide or after four minutes. Ending the tunnel alone does not confirm the microphone stopped. Check the phone indicator. Only capture where authorized and inform people in range.

## What survives

- The source archive writes mono 16-bit PCM WAVs at the browser audio context rate roughly every ten seconds, including quiet samples. The final partial file is flushed on stop. The timestamp groups a session. Sort its files by starting sample. Each next offset should equal the prior offset plus the prior WAV frame count.
- The full-turn download is the separate 16 kHz speech copy. A transcript may be empty or fail even when the files are useful.
- Expand **Saved on this browser** to download files. Storage is Chrome Cache Storage for this origin. Clearing site data, eviction or a failed write can lose audio. A crash can lose the open segment. A filename sequence shows gaps between saved frames, but cannot prove the hardware delivered every wall-clock interval.
- For a repeatable check, play a known phrase near the phone followed by quiet. Verify the WAV by listening, check duration against elapsed time, and verify that the text updates. A quiet meter alone cannot distinguish a quiet room from a failed microphone.

## Longer experiments

Before relying on unattended recording, require visible native capture with an explicit stop control, an on-device disk queue, host acknowledgement after durable writes, retry by segment ID, and alerts for gaps or full storage. Test offline recovery, screen lock, process death and a full disk. Set retention and access rules before collecting continuously. At 48 kHz mono PCM16, budget about 8.3 GB per day per microphone before speech copies.

Keep source files unchanged. Store candidate sound labels, model version, confidence and sample ranges separately. Evaluate false alarms per hour and missed events on labeled examples from each room. Include quiet periods and confusing background sounds.
`;export{e as default};
