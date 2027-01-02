// Vanilla DOM adaptation of RCL SettingsList 1.3.6 with native switch inputs.
const endpoint = '/api/v1/settings/notifications';
const options = [
  ['created', 'New work', 'When someone creates a work item.'],
  ['updated', 'Changes to work', 'Edits to work, briefs and versions.'],
  ['decisions', 'Decision requests', 'Requests that include answer options.'],
];

function row(id, label, hint, control, width = 'compact') {
  return `<div data-rcl-settings-row data-control="${width}">
    <div data-rcl-settings-row-text>
      <label ${width === "compact" ? `for="${id}"` : ""} id="${id}-label" data-rcl-settings-row-label>${label}</label>
      <div id="${id}-hint" data-rcl-settings-row-hint>${hint}</div>
    </div>
    <div data-rcl-settings-row-control>${control}</div>
  </div>`;
}

export function renderSettings(root, { api, icon, theme }) {
  // Overview refreshes can render the route again while edits are pending.
  if (root.querySelector(".settings-page")) return;
  const buttons = ['Light', 'Dark', 'System'].map(label => {
    const value = label.toLowerCase();
    return `<button type="button" class="theme-btn${value === theme ? ' active' : ''}"
      data-action="set-theme" data-theme-value="${value}" aria-label="${label} theme"
      aria-pressed="${value === theme}">${icon(value === 'light' ? 'sun' : value === 'dark' ? 'moon' : 'system')}${label}</button>`;
  }).join('');
  root.innerHTML = `<div class="page settings-page" data-rcl-settings-list>
    <h1 class="page-title">Settings</h1>
    <section data-rcl-settings-group aria-labelledby="appearance-title">
      <h2 id="appearance-title">Appearance</h2>
      <div data-rcl-settings-group-surface>
        ${row('theme-picker', 'Color theme', 'Applies immediately in this browser.',
          `<div id="theme-picker" role="group" aria-labelledby="theme-picker-label" class="theme-group">${buttons}</div>`, 'wide')}
      </div>
    </section>
    <section data-rcl-settings-group aria-labelledby="notifications-title">
      <h2 id="notifications-title">Notifications</h2>
      <p>Choose what Web Studio sends through Notification Hub across the studio, including agent activity.</p>
      <form id="event-notifications">
        <fieldset disabled data-rcl-settings-group-surface aria-labelledby="notifications-title">
          ${options.map(([key, label, hint]) => row(key, label, hint,
            `<input type="checkbox" role="switch" name="${key}" id="${key}" aria-describedby="${key}-hint">`)).join('')}
        </fieldset>
        <div class="settings-actions">
          <span role="status"></span>
          <button class="btn" type="button" hidden>Retry</button>
          <button class="btn btn-primary" type="submit" disabled>Save notifications</button>
        </div>
      </form>
    </section>
    ${reviewForm()}
  </div>`;

  const form = root.querySelector('#event-notifications');
  const fields = form.querySelector('fieldset');
  const status = form.querySelector('[role=status]');
  const retry = form.querySelector('[type=button]');
  const save = form.querySelector('[type=submit]');
  const input = key => form.elements.namedItem(key);
  let saved;
  async function load() {
    retry.hidden = true;
    status.textContent = 'Loading notifications…';
    try {
      saved = await api.get(endpoint);
      for (const [key] of options) input(key).checked = !!saved[key];
      fields.disabled = false;
      status.textContent = '';
    } catch (error) {
      status.textContent = error.message;
      retry.hidden = false;
    }
  }
  retry.onclick = load;
  form.onchange = () => {
    save.disabled = options.every(([key]) => input(key).checked === !!saved[key]);
    status.textContent = save.disabled ? '' : 'Unsaved changes';
  };
  form.onsubmit = async event => {
    event.preventDefault();
    if (save.disabled) return;
    const changes = Object.fromEntries(options.map(([key]) => [key, input(key).checked]));
    fields.disabled = save.disabled = true;
    status.textContent = 'Saving…';
    try {
      await api.put(endpoint, changes);
      saved = changes;
      status.textContent = 'Notifications saved';
    } catch (error) {
      status.textContent = error.message;
      save.disabled = false;
    } finally {
      fields.disabled = false;
    }
  };
  load();
  bindSchedule(root, api);
}

function reviewForm() {
  const toggle = (key, label, hint) => row(key, label, hint,
    `<input type="checkbox" role="switch" name="${key}" id="${key}" aria-describedby="${key}-hint">`);
  const number = (key, label, hint, min, max) => row(key, label, hint,
    `<input type="number" name="${key}" id="${key}" required min="${min}" max="${max}" aria-describedby="${key}-hint">`);
  return `<section data-rcl-settings-group aria-labelledby="schedule-title">
    <h2 id="schedule-title">Review schedule</h2>
    <p id="schedule-summary"></p>
    <form id="review-schedule">
      <fieldset disabled data-rcl-settings-group-surface aria-labelledby="schedule-title">
        ${toggle('enabled', 'Reserve time in Personal Planner', 'Open Web Studio’s Reviews page from each session.')}
        ${toggle('notifications', 'Review reminders', 'Notification Hub sends one daily reminder between 8 am and 6 pm server time if Personal Planner isn’t reminding you.')}
        ${number('sessions', 'Sessions per day', 'Choose 1 to 3.', 1, 3)}
        ${number('minutesPerItem', 'Minutes per review', 'Allow 1 to 60 minutes per version.', 1, 60)}
        ${number('maxMinutes', 'Session limit', 'Allow 10 to 120 minutes.', 10, 120)}
      </fieldset>
      <div class="settings-actions">
        <span aria-live="polite"></span>
        <button class="btn" type="button" hidden>Retry schedule</button>
        <button class="btn btn-primary" type="submit" disabled>Save schedule</button>
      </div>
    </form>
  </section>`;
}

function bindSchedule(root, api) {
  const path = '/api/v1/settings/reviews';
  const form = root.querySelector('#review-schedule');
  const fields = form.querySelector('fieldset');
  const message = form.querySelector('span');
  const save = form.querySelector('[type=submit]');
  const retry = form.querySelector('[type=button]');
  const inputs = [...form.querySelectorAll('input')];
  form.oninput = () => {
    save.disabled = false;
    message.textContent = 'Unsaved changes';
  };
  async function request(changes) {
    retry.hidden = fields.disabled = save.disabled = true;
    message.textContent = changes ? 'Saving…' : 'Loading schedule…';
    try {
      const data = await (changes ? api.put(path, changes) : api.get(path));
      for (const input of inputs) {
        input[input.type === 'checkbox' ? 'checked' : 'value'] = data.settings[input.name];
      }
      root.querySelector('#schedule-summary').textContent = [
        `${data.pending} pending in Reviews`, data.status.state && 'Planner ' + data.status.state.replaceAll('_', ' '), data.status.schedule, data.status.reminder && 'Reminder ' + data.status.reminder
      ].filter(Boolean).join(' · ');
      message.textContent = changes ? 'Schedule saved' : '';
      fields.disabled = false;
    } catch (error) {
      message.textContent = error.message;
      retry.hidden = !!changes;
      fields.disabled = save.disabled = !changes;
    }
  }
  retry.onclick = () => request();
  form.onsubmit = event => {
    event.preventDefault();
    if (!save.disabled) request(Object.fromEntries(inputs.map(input =>
      [input.name, input.type === 'checkbox' ? input.checked : input.valueAsNumber])));
  };
  request();
}
