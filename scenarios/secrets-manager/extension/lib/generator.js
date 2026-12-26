// Exactly 64 symbols, so every symbol maps to four of the 256 byte values.
const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%&*';
const minimum = 12;
const maximum = 48;

function validLength(length) {
  return Number.isInteger(length) && length >= minimum && length <= maximum;
}

export function isGeneratedPassword(value) {
  return (
    typeof value === 'string' &&
    validLength(value.length) &&
    [...value].every((symbol) => alphabet.includes(symbol))
  );
}

export function generatePassword(length = 24) {
  if (!validLength(length)) throw new RangeError('Choose a length from 12 to 48.');
  return Array.from(crypto.getRandomValues(new Uint8Array(length)), (byte) => alphabet[byte % 64]).join('');
}

export function renderGenerator({ main, el, button, act, choose, note, icon }) {
  const row = el('div', null, 'generated');
  const preview = el('code', generatePassword());
  const label = el('label', 'Length · ', 'length');
  const count = el('output', String(preview.textContent.length));
  const slider = el('input');
  slider.type = 'range';
  slider.id = 'length';
  slider.min = minimum;
  slider.max = maximum;
  slider.value = count.textContent;
  slider.setAttribute('aria-label', 'Password length');
  function regenerate() {
    count.textContent = slider.value;
    preview.textContent = generatePassword(Number(slider.value));
  }
  slider.oninput = regenerate;
  const refresh = button('', regenerate, 'regenerate');
  refresh.title = 'Generate another';
  refresh.setAttribute('aria-label', refresh.title);
  refresh.append(icon('refresh'));
  row.append(preview, refresh);
  label.append(count, slider);
  main.append(
    el('h2', 'Create a password'),
    row,
    label,
    button(
      'Fill password',
      async () => {
        await act('GENERATE', { password: preview.textContent });
        choose('this-site');
        note('Filled. Save your login before leaving the page.');
      },
      'primary',
    ),
    button('Copy password', async () => {
      await navigator.clipboard.writeText(preview.textContent);
      note('Copied password');
    }),
    button('Keep a selected API key', () => act('SAVE_KEY', {}, 'Saved')),
  );
}
