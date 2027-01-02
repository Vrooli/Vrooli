const key = 'M7 11a5 5 0 1 0 5 5l9-9V3h-4l-2 2v3h-3z M6 17h.1';
const paths = {
  login: key,
  everything: key,
  refresh: 'M21 11A9 9 0 0 0 5 6L3 9m0-6v6h6M3 13a9 9 0 0 0 16 5l2-3m0 6v-6h-6',
  next: 'M9 5l7 7-7 7',
  plus: 'M5 12h14M12 5v14',
  close: 'M6 6l12 12M6 18L18 6',
  search: 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6',
  shield: 'M12 2l9 4v5q0 7-9 11Q3 18 3 11V6zM8 12l3 3 5-6',
  card: 'M2 5h20v14H2zM2 10h20M6 15h3',
  api_credential: 'M7 7l-5 5 5 5M17 7l5 5-5 5M14 3l-4 18',
  passkey: 'M4 13a8 8 0 1 1 16 0M8 19l.5-7a3.5 3.5 0 0 1 7 0l-.5 8M12 12l-.7 10M4 16v1M19 16v1',
  note: 'M5 2h14v14l-6 6H5zM9 7h6M9 11h6M13 22v-6h6',
  dock: 'M3 4h18v16H3z M14 4v16',
  lock: 'M5 10h14v11H5z M8 10V7a4 4 0 0 1 8 0v3 M12 14v3',
  username: 'M8 7a4 4 0 1 0 8 0a4 4 0 1 0-8 0 M4 21v-2a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v2',
  password: 'M9 9h12v12H9z M5 15H3V3h12v2',
  code: 'M10 3L6 21 M18 3l-4 18 M4 9h17 M3 15h17',
  'this-site': 'M3 10L12 3l9 7v11H3z M9 21v-8h6v8',
  make: 'M4 21L18 7l-3-3L1 18z M12 8l3 3 M19 14v6 M16 17h6 M5 2v6 M2 5h6',
  agents: 'M5 8h14v11H5z M12 4v4 M9 13v1 M15 13v1 M2 12v3 M22 12v3',
};
export function icon(name) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg'),
    path = document.createElementNS(ns, 'path');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  for (const [k, v] of Object.entries({
    d: paths[name] || paths.note,
    fill: 'none',
    stroke: 'currentColor',
    'stroke-width': '1.9',
    'stroke-linejoin': 'round',
    'stroke-linecap': 'round',
  }))
    path.setAttribute(k, v);
  svg.append(path);
  return svg;
}
