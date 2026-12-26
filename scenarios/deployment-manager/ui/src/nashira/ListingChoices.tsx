export function choices(
  group: string,
  items: string[],
  selected: string,
  set: (s: string) => void,
  style = "seg",
) {
  return (
    <div role="group" aria-label={group} className={style}>
      {items.map((t) => (
        <button key={t} aria-pressed={selected === t} onClick={() => set(t)}>
          {t}
        </button>
      ))}
    </div>
  );
}
