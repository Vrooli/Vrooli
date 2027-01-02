import { Net } from "./shared";
export function Face({ m, acc, get }) {
  return (
    <div className="face">
      {m.n.slice(0, 1)}
      <Net p={acc(get(m.from)).p} />
    </div>
  );
}
