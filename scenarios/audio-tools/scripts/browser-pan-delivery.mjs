// A speculative connection can publish a session before Record. The same
// session is expected to start capturing when the microphone is enabled.
export function previousCaptureSession(diagnostic) {
  if (!diagnostic || (diagnostic.startRequestedAtMs == null && !diagnostic.capturedSamples &&
      !['failed', 'completed', 'cancelled'].includes(diagnostic.state))) return null;
  return diagnostic.sessionId;
}

// Runs via CDP in the disposable Chrome profile. Return counts and timings only.
export async function exercisePan({mode, expected, original, captureMs, speakerCauses = [], expectedCause}, previousCapture = previousCaptureSession) {
  const find = id => document.querySelector('[data-testid="' + id + '"]');
  const button = label => [...document.querySelectorAll('button')].find(b => b.textContent.trim() === label);
  const pending = () => find('dictate-pending')?.querySelector('textarea');
  const proposal = () => find('dictate-proposal');
  const emptyNotice = () => [...document.querySelectorAll('[role=status]')].some(e => e.textContent.includes('No transcript was returned.'));
  const warning = policy => document.querySelector('[role=status][data-speaker-policy="' + policy + '"]');
  const rejected = () => warning('rejected') ||
    [...document.querySelectorAll('[role=status]')].some(e => e.textContent.includes('Speaker verification excluded'));
  const diag = () => globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest;
  const wait = async (test, reason, timeout = 15000) => {
    const deadline = performance.now() + timeout;
    while (!test()) {
      if (performance.now() > deadline) throw Error(reason);
      await new Promise(resolve => setTimeout(resolve, 15));
    }
  };
  const notes = find('dictate-notes');
  const record = find('dictate-record');
  if (!notes || notes.value || pending() || proposal() || !record || record.disabled || record.getAttribute('aria-pressed') !== 'false') {
    throw Error('requires idle Pan with empty Notes');
  }
  const previous = previousCapture(diag());
  const descriptor = Object.getOwnPropertyDescriptor(notes, 'value');
  const accessor = descriptor ?? Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value');
  let writes = 0, firstWrite, correct = true;
  Object.defineProperty(notes, 'value', {...accessor, set(value) {
    if (accessor.get.call(this) !== value) {
      writes++;
      firstWrite ??= performance.now();
      if (value !== expected) correct = false;
    }
    accessor.set.call(this, value);
  }});
  try {
    record.click();
    await wait(() => diag()?.sessionId && diag().sessionId !== previous && record.getAttribute('aria-pressed') === 'true', 'capture did not start');
    const id = diag().sessionId;
    await wait(() => diag()?.sessionId === id && diag().capturedSamples * 1000 >= captureMs * diag().streamSampleRateHz,
      'capture target missed', captureMs + 15000);
    const stop = performance.now();
    record.click();
    let reviewAt;
    await wait(() => {
      if (pending()?.value || proposal()) reviewAt ??= performance.now();
      return diag()?.sessionId === id && ['completed','failed','cancelled'].includes(diag().state)
        && (firstWrite || reviewAt || rejected() || (mode === 'empty' && emptyNotice()) || diag().state !== 'completed');
    }, 'no terminal delivery');
    await new Promise(resolve => setTimeout(resolve, 300));
    const terminal = diag();
    const outcome = rejected() ? 'rejected' : pending()?.value ? 'review' : proposal() ? 'edit' : firstWrite ? 'direct' : 'empty';
    // Read before approval dismisses the warning. Only known codes may enter a receipt.
    const notice = warning(outcome === 'rejected' ? 'rejected' : 'degraded');
    const speakerPolicyCause = notice?.getClientRects().length
      ? speakerCauses.find(cause => cause === notice.dataset.speakerCause) : undefined;
    const beforeApproval = writes;
    // Measure draft quality separately from permission to write to Notes.
    const originalMatches = outcome === 'edit' && !!original && proposal().querySelector('del')?.textContent === original;
    const draftMatches = outcome === 'edit' ? proposal().querySelector('ins')?.textContent === expected
      : outcome === 'review' ? pending().value === expected : null;
    let approvedAt;
    if ((mode === 'review' || originalMatches) && outcome === mode && draftMatches && !writes &&
        (!expectedCause || speakerPolicyCause === expectedCause)) {
      approvedAt = performance.now();
      button(mode === 'edit' ? 'Apply edit' : 'Insert at selection')?.click();
      await wait(() => firstWrite || (!pending() && !proposal()), 'review insertion unavailable');
      await new Promise(resolve => setTimeout(resolve, 200));
    }
    const matched = correct && notes.value === expected && !pending() && !proposal();
    const writeCount = writes;
    let restored = false;
    if (outcome === 'edit' && approvedAt != null && matched && button('Restore spoken words')) {
      button('Restore spoken words').click();
      await wait(() => writes > writeCount, 'original words were not restored');
      restored = notes.value === original && writes === writeCount + 1;
    }
    let undone = false;
    if (notes.value) {
      const beforeUndo = writes;
      button('Undo dictation')?.click();
      await wait(() => !notes.value, 'undo failed');
      undone = notes.isConnected && find('dictate-notes') === notes && writes === beforeUndo + 1;
    }
    const {sessionId, state, terminalReason, providerId, providerTier, modelId, capturedSamples, processedEndSample,
      capturedSequence, sentSequence, processedSequence, doneSent, errorCodes, stopToFinalTailMs, startToCaptureReadyMs} = terminal;
    const row = {sessionId, state, terminalReason, providerId, providerTier, modelId, capturedSamples, processedEndSample,
      capturedSequence, sentSequence, processedSequence, doneSent, errorCodes, stopToFinalTailMs, startToCaptureReadyMs,
      sameTurn: sessionId === id && diag()?.sessionId === id && find('dictate-notes') === notes,
      emptyNotice: emptyNotice(), alert: Boolean(document.querySelector('[role=alert]')),
      noSpeechDetected: terminal.noSpeechDetected === true,
      outcome, speakerPolicyCause, beforeApproval, writeCount, matched, draftMatches, undone, approved: approvedAt != null,
      ...(outcome === 'edit' ? {originalMatches, restored} : {}),
      stopToReviewMs: reviewAt == null ? null : reviewAt - stop,
      approvalToInsertionMs: approvedAt == null || firstWrite == null ? null : firstWrite - approvedAt,
      stopToDirectInsertionMs: outcome === 'direct' ? firstWrite - stop : null};
    // Snapshot even a failed delivery before discarding its fixture. A
    // wrong or unexpected review must never be approved or block later turns.
    if (row.sameTurn && proposal()) {
      button('Cancel edit')?.click();
      await wait(() => !proposal(), 'proposal fixture was not cleared');
      row.undone = false;
    }
    if (row.sameTurn && pending()) {
      if (row.approved && pending().value !== expected) throw Error('undo restored a different draft');
      button('Discard transcript')?.click();
      await wait(() => !pending(), 'review fixture was not cleared');
      row.undone &&= !notes.value && writes === writeCount + 1;
    }
    return row;
  } finally {
    if (descriptor) Object.defineProperty(notes, 'value', descriptor);
    else delete notes.value;
  }
}

export function scorePan(row, mode, provider, expectedCause) {
  const unvoiced = mode === 'empty' && row.noSpeechDetected && !row.providerId && !row.modelId;
  const routed = row.providerTier === 'local' && row.modelId && row.providerId
    && (provider === 'any' || row.providerId === provider);
  const transportPassed = row.sameTurn && row.state === 'completed' && row.terminalReason === 'final'
    && (unvoiced || routed) && !row.errorCodes?.length
    && row.doneSent && row.capturedSamples > 0 && row.processedEndSample === row.capturedSamples
    && row.capturedSequence >= 0 && row.sentSequence === row.capturedSequence && row.processedSequence === row.sentSequence;
  const delivery = mode === 'empty'
    ? row.emptyNotice === true && row.alert === false && row.stopToReviewMs === null && row.writeCount === 0 && !row.approved
    : mode === 'rejected' ? row.writeCount === 0 && !row.approved && row.stopToReviewMs === null
    : row.writeCount === 1 && row.undone && (mode === 'direct'
      ? row.stopToDirectInsertionMs >= 0 && Number.isFinite(row.stopToDirectInsertionMs) && !row.approved
      : (mode === 'review' || (mode === 'edit' && row.originalMatches === true && row.restored === true))
        && row.draftMatches === true && row.beforeApproval === 0 && row.approved && row.approvalToInsertionMs >= 0
        && Number.isFinite(row.approvalToInsertionMs) && Number.isFinite(row.stopToReviewMs) && row.stopToReviewMs >= 0);
  const reasonMatches = !expectedCause || expectedCause === row.speakerPolicyCause;
  const passed = Boolean(transportPassed && row.outcome === mode && row.matched && delivery && reasonMatches);
  const expectedTextMatches = row.outcome === 'review' || row.outcome === 'edit' ? row.draftMatches === true
    : row.outcome === 'direct' ? row.matched : null;
  return {transportPassed: Boolean(transportPassed), passed, expectedTextMatches,
    failure: passed ? undefined : !transportPassed ? 'incomplete local transport'
      : !reasonMatches ? 'unexpected speaker warning' : 'field delivery contract failed'};
}
