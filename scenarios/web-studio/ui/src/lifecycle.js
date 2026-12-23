import { primaryVersion } from './work-model.js';

const stages = [
  ['draft', 'Draft', 'muted'],
  ['in_review', 'In review', 'info'],
  ['revising', 'Revising', 'warning'],
  ['implementing', 'Implementing', 'info'],
  ['partially_delivered', 'Partially delivered', 'warning'],
  ['complete', 'Complete', 'success']
].map(([key, label, tone]) => ({ key, label, chip: 'chip-' + tone }));

// The choices offered by the Work status dialog: the delivery stages plus Archived, which
// toggles the work's archived flag rather than a lifecycle value.
export function statusChoices() {
  return [...stages, { key: 'archived', label: 'Archived', chip: 'chip-muted' }];
}

export function workStatus(w) {
  if (w?.archived) return { key: 'archived', label: 'Archived', chip: 'chip-muted' };
  const saved = stages.find(s => s.key === w?.lifecycle);
  if (saved) return saved;
  const v = w?.versions?.length && primaryVersion(w);
  return stages[v && v.status !== 'draft' ? 1 : 0];
}

export function statusChip(w, interactive = false) {
  const { label, chip } = workStatus(w);
  const content = `<span class="dot"></span>${label}`;
  if (!interactive || w.archived) return `<span class="chip ${chip}">${content}</span>`;
  return `<button type="button" class="chip ${chip}" aria-haspopup="dialog" aria-label="Change work status, currently ${label}" data-stage="${encodeURIComponent(w.id)}">${content} ▾</button>`;
}

function action(w, v) {
  const key = workStatus(w).key;
  if (['complete', 'archived'].includes(key)) return null;
  if (!v) return ['Create first version', 'Read the brief and register an initial version for review.'];
  if (key === 'partially_delivered') return ['Finish delivery', 'Identify what has shipped and finish only the remaining approved scope.'];
  if (key === 'implementing') return ['Continue implementation', 'Check progress against the approved scope, implement outstanding changes and verify delivery.'];
  if (key === 'revising' || v.feedback?.verdict === 'Needs work') return ['Request revision', 'Address the feedback and open findings in a new revision. Preserve the original.'];
  if (v.feedback?.recorded && v.feedback.verdict === 'Approve') return ['Start implementation', 'Implement the approved design in the target project and verify it against this version.'];
  return ['Prepare review', 'Check the brief, preview and open findings. Prepare review evidence and identify decisions for the operator.'];
}

export function nextAction(w, v) {
  const step = action(w, v);
  return step ? `<button type="button" class="btn btn-primary btn-sm" aria-haspopup="dialog" data-handoff="${encodeURIComponent(w.id)}" data-label="${encodeURIComponent(v?.label || '')}">${step[0]}</button>` : '';
}

export function handoffPrompt(w, v) {
  const step = action(w, v);
  if (!step) return '';
  const quote = value => "'" + String(value).replaceAll("'", "'\\''") + "'";
  return [
    `Open Web Studio work “${w.title}” (ID ${w.id})${v ? `, version ${v.label} (${v.id})` : ''}.`,
    v && `Run web-studio brief ${quote(w.id)} ${quote(v.label)} --json and inspect the exact preview. Read scenarios/web-studio/skills/web-studio/SKILL.md.`,
    v?.sourceHash && `Verify the snapshot matches ${v.sourceHash} before acting.`,
    'Implement only the proposed product. Exclude the presentation page, review switchers, top bar and commentary outside the stage. Preserve real product navigation.',
    w.target && `Target: ${w.target}`,
    `Work status: ${workStatus(w).label}.`,
    step[1],
    'Read the latest feedback first. Preserve operator verdicts and approval boundaries. Report verified changes, evidence and any remaining scope. Distinguish partial delivery from completion.'
  ].filter(Boolean).join('\n');
}

export function bindLifecycle({ api, refreshData, getWork }) {
  document.addEventListener('click', async event => {
    const source = event.target instanceof Element && event.target.closest('[data-stage],[data-handoff]');
    if (!(source instanceof HTMLElement)) return;
    const w = getWork(decodeURIComponent(source.dataset.stage || source.dataset.handoff));
    if (!w || w.archived) return;
    const dialog = document.createElement('dialog');
    dialog.className = 'stage-dialog';
    dialog.setAttribute('aria-labelledby', 'stage-title');
    dialog.innerHTML = `<h2 id="stage-title"></h2><p></p><section></section><div role="status"></div>
      <footer><button class="btn btn-sm">Close</button><button class="btn btn-primary btn-sm"></button></footer>`;
    const [close, submit] = dialog.querySelectorAll('button');
    const message = dialog.querySelector('[role=status]');
    close.onclick = () => dialog.close();
    dialog.onclose = () => dialog.remove();
    const body = dialog.querySelector('section');
    if (source.dataset.stage) {
      dialog.querySelector('h2').textContent = 'Work status';
      dialog.querySelector('p').textContent = 'Changing status keeps all version verdicts intact. Archiving hides the work from the active grid but keeps its record.';
      body.innerHTML = statusChoices().map(s => `<label><input type="radio" name="stage" value="${s.key}" ${s.key === workStatus(w).key ? 'checked' : ''}>${s.label}</label>`).join('');
      submit.textContent = 'Save status';
      submit.onclick = async () => {
        submit.disabled = true;
        try {
          const value = body.querySelector('input:checked').getAttribute('value');
          // Archived is not a delivery stage: it toggles the work's archived flag instead.
          const payload = value === 'archived' ? { archived: true } : { lifecycle: value };
          await api.patch('/api/v1/works/' + encodeURIComponent(w.id), payload);
          dialog.close();
          await refreshData();
        } catch (error) {
          if (dialog.open) message.textContent = error.message;
          else window.alert(error.message);
          submit.disabled = false;
        }
      };
    } else {
      const label = decodeURIComponent(source.dataset.label);
      const v = w.versions?.find(item => item.label === label);
      const step = action(w, v);
      if (!step || (label && !v)) return;
      dialog.querySelector('h2').textContent = step[0];
      dialog.querySelector('p').textContent = 'Send this prompt to an agent. Copying leaves work status unchanged.';
      const prompt = document.createElement('textarea');
      prompt.readOnly = true;
      prompt.setAttribute('aria-label', 'Agent prompt');
      prompt.value = handoffPrompt(w, v);
      body.append(prompt);
      submit.textContent = 'Copy prompt';
      submit.onclick = async () => {
        try {
          await navigator.clipboard.writeText(prompt.value);
          message.textContent = 'Prompt copied';
        } catch {
          prompt.select();
          message.textContent = 'Use your device’s Copy command to copy the selected prompt.';
        }
      };
    }
    document.body.append(dialog);
    dialog.showModal();
  });
}
