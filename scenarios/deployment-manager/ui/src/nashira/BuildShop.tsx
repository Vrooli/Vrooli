import { flushSync } from "react-dom";
import { useState, type ReactNode } from "react";
import {
  ArrowLeft,
  Check,
  ChevronDown,
  Clock,
  Hand,
  PaintRoller,
} from "lucide-react";
import { AppIcon } from "./BusinessScope";
import { construction } from "./illustration";
import { shortDate, type Part, type Shop } from "./shops";

const areas = [
  ["sign", "Sign", 88, 13],
  ["window", "Window", 27, 50],
  ["door", "Door", 67, 43],
  ["till", "Till", 87, 72],
  ["licence", "Forms", 87, 41],
  ["post", "Letterbox", 57, 76],
] as const;
type Area = (typeof areas)[number][0];
const fields: Record<string, [Area, string]> = {
  name: ["sign", "Name"],
  short: ["sign", "One line"],
  brand: ["sign", "Brand"],
  pictures: ["window", "Pictures"],
  description: ["window", "Description"],
  keywords: ["window", "Search words"],
  category: ["licence", "Category"],
  help: ["post", "Help"],
  privacy: ["post", "Privacy"],
};
function areaFor(
  part: Pick<Part, "field" | "question_id" | "office_id">,
): Area {
  if (part.field) return fields[part.field]?.[0] ?? "licence";
  if (part.question_id) return "licence";
  if (part.office_id === "play") return "door";
  if (part.office_id)
    return ["paper:bank", "paper:applepay", "paper:googlepay"].includes(
      part.office_id,
    )
      ? "till"
      : "licence";
  return "door";
}

// Empty areas carry no verdict. Assignment to an agent does not prove work has started.
type BuildingShop = Pick<
  Shop,
  | "id"
  | "name"
  | "building"
  | "parts"
  | "completed_fields"
  | "questions"
  | "opening"
>;
function buildAreas(shop: BuildingShop) {
  return areas.map(([id, name, x, y]) => {
    const passed = (shop.completed_fields ?? [])
      .filter((key) => areaFor({ field: key }) === id)
      .map(
        (key) =>
          fields[key]?.[1] ??
          shop.questions?.[key.replace(/^question:/, "")] ??
          key,
      );
    const tasks = shop.parts.filter((part) => areaFor(part) === id);
    const mine = tasks.filter((part) => part.who.toLowerCase() === "you");
    const minutes = mine.reduce((n, t) => n + t.minutes, 0);
    const state = mine.length
      ? { label: "Needs you", tone: "bad", Icon: Hand }
      : tasks.length
        ? { label: "To do", tone: "calm", Icon: PaintRoller }
        : passed.length
          ? { label: "Checked", tone: "ok", Icon: Check }
          : { label: "No checks listed", tone: "off", Icon: Clock };
    return { id, name, x, y, passed, tasks, minutes, ...state };
  });
}

export function BuildShop({
  app,
  shop,
  name,
  back,
  listing,
  office,
  children,
}: {
  children?: ReactNode;
  app: string;
  shop: BuildingShop;
  name: string;
  back: () => void;
  listing: (section?: string) => void;
  office: (paper?: string) => void;
}) {
  const groups = buildAreas(shop);
  const first =
    groups.find((g) => g.tone === "bad") ??
    groups.find((g) => g.tasks.length) ??
    groups[0];
  const [choice, select] = useState<Area | null>(first?.id ?? null);
  const minutes = groups.reduce((n, g) => n + g.minutes, 0);
  const passed = shop.completed_fields?.length ?? 0;
  function show(area: Area) {
    // Collapse the previous group before measuring a later row.
    flushSync(() => select(area));
    const target = document.getElementById("work-" + area);
    target?.focus({ preventScroll: true });
    target?.scrollIntoView({ block: "start" });
  }
  return (
    <>
      <section className="sky front bld">
        <div className="fw1">
          <button className="back" onClick={back}>
            <ArrowLeft size={20} />
            The street
          </button>
          <div className="bh">
            <div>
              <p className="who">
                <AppIcon id={app} size={28} />
                {name}
              </p>
              <h1 data-testid="shop-heading">{shop.name}</h1>
              <p>
                {shop.opening
                  ? "Estimated opening " + shortDate(shop.opening.date) + ". "
                  : "Preparation · "}
                {passed} {passed === 1 ? "check" : "checks"} passed ·{" "}
                {shop.parts.length} to do
              </p>
            </div>
            {first?.tone === "bad" && (
              <button className="b pri" onClick={() => show(first.id)}>
                <Hand size={20} />
                {minutes ? `Your part · ${minutes} min` : "Your part"}
              </button>
            )}
          </div>
          <div className="siteW">
            <div
              dangerouslySetInnerHTML={{
                __html: construction(shop, app, name, (key) =>
                  groups.some((g) => g.id === key && g.tone === "ok"),
                ),
              }}
            />
            {groups.map(({ id, name, x, y, Icon, label, tone }) => (
              <button
                key={id}
                className={"pin " + tone}
                style={{ left: String(x) + "%", top: String(y) + "%" }}
                onClick={() => show(id)}
                aria-pressed={id === choice}
                aria-label={name + ". " + label}
              >
                <Icon className="ic" size={18} />
                <span>{name}</span>
              </button>
            ))}
          </div>
        </div>
      </section>
      {children}
      <section className="under bparts">
        <div>
          {groups.map(
            ({ id, name, passed, tasks, Icon, tone, label, minutes }) => (
              <div className={"part" + (choice === id ? " open" : "")} key={id}>
                <button
                  id={"work-" + id}
                  aria-expanded={choice === id}
                  onClick={() => select(id === choice ? null : id)}
                >
                  <span className={"ps " + tone}>
                    <Icon size={18} />
                  </span>
                  <span>
                    <b>{name}</b>
                    <small>
                      {minutes
                        ? `You · ${minutes} min`
                        : passed.length && !tasks.length
                          ? passed.join(", ")
                          : label}
                    </small>
                  </span>
                  <ChevronDown size={18} />
                </button>
                {choice === id && (
                  <ul>
                    {passed.map((text, i) => (
                      <li className="done" key={i}>
                        <Check className="ic" size={16} />
                        {text}
                      </li>
                    ))}
                    {tasks.map((task, i) => (
                      <li
                        key={i}
                        className={
                          task.who.toLowerCase() === "you" ? "you" : ""
                        }
                      >
                        <span>
                          {task.what}
                          <small>
                            {task.who}
                            {task.waits_for
                              ? " · Waiting for " + task.waits_for
                              : ""}
                          </small>
                          {task.proof && <small>{task.proof}</small>}
                          {task.office_id?.startsWith("paper:") && (
                            <button
                              className="b"
                              onClick={() => office(task.office_id?.slice(6))}
                            >
                              Review {task.what.split(" · ")[0]}
                            </button>
                          )}
                        </span>
                      </li>
                    ))}
                    {!tasks.length && !passed.length && (
                      <li>No evidence for this part yet.</li>
                    )}
                    {tasks.some(
                      (t) => t.office_id && !t.office_id.startsWith("paper:"),
                    ) && (
                      <li>
                        <button className="b" onClick={() => office()}>
                          Open Office
                        </button>
                      </li>
                    )}
                    {tasks.some((t) => t.field || t.question_id) && (
                      <li>
                        <button
                          className="b"
                          onClick={() =>
                            listing(
                              id === "post" || id === "licence"
                                ? "answers"
                                : tasks.some((t) => t.field === "pictures")
                                  ? "pictures"
                                  : "words",
                            )
                          }
                        >
                          Review listing
                        </button>
                      </li>
                    )}
                  </ul>
                )}
              </div>
            ),
          )}
        </div>
        <div>
          <h2>And then</h2>
          <ol className="line">
            {shop.opening?.steps.map((step) => (
              <li key={step.name}>
                <b>{step.name}</b>
                <small>
                  {step.days} {step.days === 1 ? "day" : "days"}
                </small>
              </li>
            ))}
            <li>
              <b>A shopper tries it</b>
              <small>Check the exact build before opening.</small>
            </li>
          </ol>
        </div>
      </section>
    </>
  );
}
