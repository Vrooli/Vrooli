/** Drawn in the line of the words around them. Always decoration: the words say it too. */
export const Tick = () => (
  <svg className="icon tick" viewBox="0 0 24 24" aria-hidden="true">
    <path d="M5 12.5l4.5 4.5L19 7.5" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
  </svg>
);

/** A tick when it is there, an empty ring when it is not. The words beside it say the same. */
export const Badge = ({ on }: { on: boolean }) => <i className="badge" data-on={on || undefined} aria-hidden="true">{on ? <Tick /> : null}</i>;

export const Padlock = () => (
  <svg className="icon lock" viewBox="0 0 24 24" aria-hidden="true">
    <path d="M7 11V8a5 5 0 0 1 10 0v3" fill="none" stroke="currentColor" strokeWidth="2.5" />
    <rect x="5" y="11" width="14" height="10" rx="2.5" fill="currentColor" />
  </svg>
);

/** Read this before you go on. */
export const Mind = () => (
  <svg className="icon mind" viewBox="0 0 24 24" aria-hidden="true">
    <circle cx="12" cy="12" r="9.5" fill="none" stroke="currentColor" strokeWidth="2.5" />
    <path d="M12 7v6M12 16.6v.4" fill="none" stroke="currentColor" strokeWidth="2.8" strokeLinecap="round" />
  </svg>
);

export const Star = () => (
  <svg className="icon star" viewBox="0 0 24 24" aria-hidden="true">
    <path d="M12 2.5l2.9 6.3 6.9.8-5.1 4.7 1.4 6.8L12 17.7l-6.1 3.4 1.4-6.8L2.2 9.6l6.9-.8Z" fill="currentColor" />
  </svg>
);

/** Cepheus: the five bright stars that make the house, where they really stand, turned upright. */
const STARS = [
  { x: 18.1, y: -3.6, r: 13.5 },
  { x: 23.1, y: -45.8, r: 10.8 },
  { x: 0, y: -96, r: 11.7 },
  { x: -19.5, y: -41.7, r: 9.9 },
  { x: -18.1, y: 3.6, r: 10.8 },
];

export const Constellation = () => (
  <svg viewBox="-60 -108 120 120" aria-hidden="true">
    <path d="M18.1 -3.6L23.1 -45.8L0 -96L-19.5 -41.7L-18.1 3.6ZM23.1 -45.8L-19.5 -41.7" fill="none" stroke="currentColor" strokeWidth="6" strokeLinejoin="round" />
    {STARS.map(({ x, y, r }) => <circle key={y} cx={x} cy={y} r={r} fill="currentColor" />)}
  </svg>
);

export const BalloonPicture = () => (
  <svg className="balloonpic" viewBox="0 0 32 44" aria-hidden="true">
    <path d="M16 2C8 2 3 8 3 15c0 6 5 11 8.5 15h9C24 26 29 21 29 15 29 8 24 2 16 2Z" fill="var(--color-danger)" />
    <path d="M16 2c-4 0-6 6-6 13 0 6 2 11 3.5 15h5C20 26 22 21 22 15 22 8 20 2 16 2Z" fill="#fff" />
    <path d="M12.5 30.5 13.5 36M19.5 30.5 18.5 36" stroke="currentColor" strokeWidth="1.2" />
    <rect x="12" y="35.5" width="8" height="6" rx="1.5" fill="var(--color-primary)" />
  </svg>
);
