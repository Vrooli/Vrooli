import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { shortDate, request, type Shop, type PlayTest } from "./shops";
import { useOffice, type OfficeData } from "./officeState";

export function OpeningDays({
  shops,
  visit,
}: {
  shops: Shop[];
  visit: (id: string) => void;
}) {
  const plans = shops.flatMap((shop) =>
    shop.opening &&
    shop.state !== "open" &&
    (!shop.store_review?.latest ||
      shop.store_review.latest.stage === "preparing")
      ? [{ shop, plan: shop.opening }]
      : [],
  );
  if (!plans.length) return null;
  const span = Math.max(1, ...plans.map(({ plan }) => plan.days));
  const last = plans.filter(({ plan }) => plan.days === span);
  const slowest = last.length === 1 ? last[0] : undefined;
  const wait = slowest?.plan.steps
    .filter((s) => s.kind === "w")
    .sort((a, b) => b.days - a.days)[0];
  return (
    <section className="needs opn">
      <h2>Opening days</h2>
      <p className="mut">
        {slowest && wait ? (
          <>
            {slowest.shop.name} takes the longest. {wait.name} accounts for{" "}
            {wait.days} {wait.days === 1 ? "day" : "days"}.{" "}
          </>
        ) : null}
        Estimates assume you start today.
      </p>
      <div className="days2">
        {plans.map(({ shop, plan }) => {
          let elapsed = 0;
          return (
            <button
              className="dr"
              key={shop.id}
              onClick={() => visit(shop.id)}
              aria-label={
                shop.name +
                " · " +
                plan.date +
                " · " +
                plan.steps.map((s) => s.name).join(", ") +
                (plan.play?.pending && plan.play.day
                  ? ` · Closed test day ${plan.play.day} of ${plan.play.duration}`
                  : "")
              }
            >
              <b>{shop.name}</b>
              <i className="trk">
                {plan.steps.map((step) => {
                  const offset = elapsed;
                  elapsed += step.days;
                  return (
                    <u
                      className={step.kind}
                      key={step.name}
                      title={
                        step.name +
                        " · " +
                        String(step.days) +
                        (step.days === 1 ? " day" : " days")
                      }
                      style={{
                        left: ((100 * offset) / span).toString() + "%",
                        width: ((100 * step.days) / span).toString() + "%",
                      }}
                    >
                      {step.days / span > 0.16 && <span>{step.name}</span>}
                    </u>
                  );
                })}
                <em
                  style={{ left: ((100 * plan.days) / span).toString() + "%" }}
                >
                  {plan.days === 1 ? "Today" : shortDate(plan.date)}
                </em>
              </i>
            </button>
          );
        })}
      </div>
      <p className="key">
        <span>
          <i className="a" />
          Agents
        </span>
        <span>
          <i className="y" />
          You
        </span>
        <span>
          <i className="w" />
          Waiting for someone else
        </span>
      </p>
      <p className="mut">
        Each shop still needs a working connection, a shopper check and your
        approval.
      </p>
    </section>
  );
}
export function PlayProgress({ test, app }: { test: PlayTest; app: string }) {
  const office = useOffice(),
    client = useQueryClient();
  const [people, count] = useState(String(test.people)),
    [since, started] = useState(test.since),
    [access, confirm] = useState(test.access);
  const mutation = useMutation({
    mutationFn: () =>
      request<OfficeData>(
        "office",
        {
          kind: "play",
          id: app,
          revision: office.data?.revision,
          test: {
            people: Number(people),
            since: sufficient ? since : "",
            access: canConfirm && access,
          },
        },
        "PUT",
      ),
    onSuccess: async (result) => {
      if (!sufficient) started("");
      client.setQueryData(["office"], result);
      await client.invalidateQueries({ queryKey: ["shops", app] });
      await client.invalidateQueries({ queryKey: ["office-parts", app] });
    },
  });
  const today = test.today;
  const sufficient = Number(people) >= test.minimum;
  const elapsed = (Date.parse(today) - Date.parse(since)) / 86400000;
  const validStart = since >= (test.earliest ?? "") && since <= today;
  const canConfirm = sufficient && validStart && elapsed >= test.duration;
  return (
    <div className="play-progress" id="closed-test" tabIndex={-1}>
      <h2>
        {test.access
          ? "Production access recorded"
          : test.day
            ? `Day ${test.day} of ${test.duration}`
            : "Closed testing"}
      </h2>
      {test.required && (
        <div
          className="days"
          role="img"
          aria-label={`Test day ${test.day} of ${test.duration}`}
        >
          {Array.from({ length: test.duration }, (_, i) => (
            <i key={i} className={i < test.day ? "on" : ""}>
              {i + 1}
            </i>
          ))}
        </div>
      )}
      <p className="mut">{test.reason}</p>
      {test.pending &&
        test.day === test.duration &&
        test.ends &&
        test.ends > today && (
          <p>
            The final day is still underway. Check Play Console on{" "}
            {shortDate(test.ends)}.
          </p>
        )}
      {test.required && (
        <>
          <div className="facts">
            <div>
              <b>{test.checked ? `${test.people} opted in` : "No count yet"}</b>
              <small>
                {test.checked
                  ? "Reported " + test.checked
                  : "Report what you see in Play Console"}
              </small>
            </div>
            <div>
              <b>{test.ends ?? "Waiting for testers"}</b>
              <small>Earliest test completion</small>
            </div>
          </div>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              mutation.mutate();
            }}
          >
            <fieldset disabled={mutation.isPending}>
              <label className="field">
                <span>Continuously opted in</span>
                <input
                  type="number"
                  min={0}
                  max={1000000}
                  required
                  value={people}
                  onChange={(e) => {
                    mutation.reset();
                    count(e.target.value);
                    confirm(false);
                  }}
                />
              </label>
              {sufficient ? (
                <label className="field">
                  <span>Same testers since</span>
                  <input
                    type="date"
                    required
                    min={test.earliest}
                    max={today}
                    value={since}
                    onChange={(e) => {
                      mutation.reset();
                      started(e.target.value);
                      confirm(false);
                    }}
                  />
                </label>
              ) : (
                <p className="mut">
                  Saving fewer than {test.minimum} people resets the clock.
                </p>
              )}
              {canConfirm && (
                <label className="field">
                  <input
                    type="checkbox"
                    checked={access}
                    onChange={(e) => {
                      mutation.reset();
                      confirm(e.target.checked);
                    }}
                  />{" "}
                  Google granted production access for this app
                </label>
              )}
              <button
                className="b pri"
                disabled={!office.data || mutation.isPending}
              >
                Save test report
              </button>
            </fieldset>
            {mutation.isSuccess && <p role="status">Report saved</p>}
            {(office.error || mutation.error) && (
              <p role="alert">
                {office.error?.message ?? mutation.error?.message}
              </p>
            )}
          </form>
        </>
      )}
    </div>
  );
}
