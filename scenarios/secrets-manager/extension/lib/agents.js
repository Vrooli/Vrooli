import { summary } from './request.js';

export function renderAgents(state, { main, el, button, input, act, openAsk, leave, banner }) {
  const { asks, items } = state;
  const access = state.access || [];
  main.append(el('h2', asks.length ? asks.length + ' at your door' : 'Agent activity'));
  if (!asks.length && !access.length) {
    main.append(banner('', 'Device Control', 'No active sessions', 'Requests for access will appear here.'));
  }
  for (const request of asks) {
    main.append(
      button(request.requested_by + ' · ' + summary(request), () => openAsk(request.id), 'secondary'),
    );
  }
  if (asks.length && access.length) main.append(el('h2', 'Who has access'));
  for (const grant of access) {
    const item = items.find((i) => i.item_id === grant.item);
    const { actor, driver, id } = grant;
    const location = grant.origin || item?.uri || item?.name || 'this site';
    const card = el('section', null, 'detail');
    if (driver === 'driving' || driver === 'paused') {
      const paused = driver === 'paused';
      main.append(
        banner(
          actor,
          paused ? 'Paused' : 'Device Control',
          paused ? 'Your turn' : actor + ' is driving',
          location,
        ),
      );
      card.append(
        el('b', actor + ' · ' + (item?.name || 'Vault access')),
        el('small', 'Separate protected browser'),
      );
      if (paused) {
        card.append(el('p', actor + ' is paused. Your tab has a separate sign-in.'));
        if (item?.uri)
          card.append(button('Open my own tab', () => chrome.tabs.create({ url: item.uri }), 'secondary'));
        const proof = input('Your passphrase');
        if (!state.open) card.append(proof);
        card.append(
          button(
            'Give control back to ' + actor,
            () => {
              const passphrase = proof.value;
              proof.value = '';
              return act('RESUME', { id, passphrase }, 'Agent resumed');
            },
            'primary',
          ),
        );
      } else {
        card.append(button('Pause ' + actor, () => act('PAUSE', { id }, 'Agent paused'), 'primary'));
      }
    } else {
      card.append(el('b', actor + ' · ' + (item?.name || 'Vault access')));
    }
    card.append(button('Ask ' + actor + ' to leave', () => leave(grant, item), 'secondary'));
    main.append(card);
  }
  if (access.length) main.append(el('small', 'Ending access may leave the website signed in.'));
  main.append(button('Everyone out', () => act('EXIT', {}, 'Access ended'), 'danger'));
}
