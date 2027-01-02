function amount(proposal) {
  // The signed decimal string can have up to six fractional digits.
  return (proposal.currency === 'USD' ? '$' : '') + proposal.amount + ' ' + proposal.currency;
}
export function summary(request) {
  if (request.kind === 'hands') return request.status === 'owner_turn' ? 'Your turn' : 'Needs your hands';
  if (request.kind === 'money' && request.proposal)
    return request.proposal.purpose + ' · ' + amount(request.proposal);
  return request.kind && request.kind !== 'job'
    ? request.kind.replaceAll('_', ' ')
    : (request.places?.length || 1) + ' place' + (request.places?.length > 1 ? 's' : '');
}
export function renderAsk(
  ask,
  state,
  { main, notice, el, banner, say, input, button, act, openAsk, choose, app },
) {
  const places = (ask.places || []).map((place) => {
    const item = state.items.find((i) => i.item_id === place.item_id);
    return { ...place, name: item?.name, uri: item?.uri, username: item?.username };
  });
  main.className = 'ask';
  notice.hidden = true;
  const hands = ask.kind === 'hands';
  const returning = hands && ask.status === 'owner_turn';
  const money = ask.kind === 'money' && ask.proposal;
  const needsApp = Boolean(
    (ask.kind && ask.kind !== 'job') || ask.sensitive_action || ask.refused_id || ask.replaces_id,
  );
  main.append(button('Back to Agents', () => choose('agents')));
  const title = returning ? 'Return control to ' + ask.requested_by + '?' : ask.requested_by + ' is asking';
  if (money) main.append(el('b', title));
  else
    main.append(banner(ask.requested_by, hands ? 'Device Control' : 'Access request', title, summary(ask)));
  main.append(el('p', ask.reason ? '“' + ask.reason + '”' : 'No reason given.', 'detail'));
  if (money) {
    main.append(
      el('h2', amount(money)),
      el('b', money.purpose),
      el('p', money.counterparty),
      el('small', 'Reference ' + money.reference),
    );
    if (ask.origin) main.append(el('b', ask.origin));
    main.append(el('small', 'No money moves in this window.'));
  } else if (hands) {
    say(returning ? 'Your turn' : 'Needs your hands', ask.origin);
    main.append(
      el(
        'p',
        returning
          ? 'Finish the human step before giving it back.'
          : 'Take this step yourself. The agent waits for you.',
      ),
    );
  } else if (needsApp) {
    main.append(
      el(
        'b',
        [ask.kind, ask.sensitive_action, ask.origin, ask.username]
          .filter(Boolean)
          .join(' · ')
          .replaceAll('_', ' '),
      ),
    );
    if (ask.refused_id) main.append(el('small', 'You declined an earlier request.'));
  }
  for (const place of places.slice(0, 4)) {
    const card = el('section', null, 'note');
    card.append(el('b', (place.name || 'Unknown item') + ' · ' + place.operation));
    const account = [place.uri, place.username].filter(Boolean).join(' · ');
    if (account) card.append(el('p', account));
    main.append(card);
  }
  if (places.some((p) => ['use', 'inject'].includes(p.operation)))
    main.append(el('small', 'A signed-in agent may do anything you can here. '));
  main.append(
    el(
      'small',
      (hands || money ? 'Until ' : 'For this job · answer before ') +
        new Date(ask.expires_at).toLocaleString(),
    ),
  );
  const proof = input('Your passphrase');
  const decide = (yes) => {
    const passphrase = proof.value;
    proof.value = '';
    return act(
      'DECIDE',
      { yes, returning, id: ask.id, digest: ask.request_digest, passphrase },
      returning
        ? 'Returned to ' + ask.requested_by
        : yes
          ? hands
            ? 'Your turn'
            : 'Allowed for this job'
          : 'Declined',
    );
  };
  const actions = el('div', null, 'actions');
  if (!returning) actions.append(button('Decline', () => decide(false), 'secondary'));
  if (hands && !ask.rolling && !ask.sensitive_action && !places.length) {
    if (!state.open) main.append(proof);
    actions.append(
      button(
        returning ? 'Give it back to ' + ask.requested_by : 'I’ll do it',
        async () => {
          const id = ask.id;
          await decide(true);
          if (!returning) openAsk(id);
        },
        'primary',
      ),
    );
  } else if (
    needsApp ||
    ask.rolling ||
    places.length > 4 ||
    !places.length ||
    places.some((p) => !p.name || p.sensitive) ||
    [...main.querySelectorAll('p,h2,b')].some(
      (n) => n.scrollWidth > n.clientWidth || n.scrollHeight > n.clientHeight + 1,
    )
  ) {
    main.append(el('p', 'Open ' + app + ' to review the full request.'));
  } else {
    if (!state.open) main.append(proof);
    actions.append(button('Yes, for this job', () => decide(true), 'primary'));
  }
  main.append(actions);
}
