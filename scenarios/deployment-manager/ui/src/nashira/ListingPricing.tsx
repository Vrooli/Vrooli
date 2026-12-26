import type { Shop } from "./shops";
import { choices } from "./ListingChoices";
import { estimatedProceeds, monthlyAmount } from "./pricing";
import { MonthlyPrice } from "./MonthlyPrice";
import type { Price } from "./listingTypes";
export function Pricing({
  value,
  original,
  edit,
  shops,
}: {
  value: Price;
  original: Price;
  edit: (p: Price) => void;
  shops: Shop[];
}) {
  const cents = value.monthly_cents,
    changed = cents !== original.monthly_cents;
  const amount = monthlyAmount(cents);
  const trial = ["No", "7 days", "14 days"];
  return (
    <div className="two w">
      <div>
        <MonthlyPrice
          cents={cents}
          change={(monthly_cents) => edit({ ...value, monthly_cents })}
          showInterval
        />
        {changed && (
          <div className="chg">
            <h2>Who pays {amount}?</h2>
            {choices(
              "Who pays the new price",
              ["New people", "Everyone"],
              value.audience === "all" ? "Everyone" : "New people",
              (t) =>
                edit({ ...value, audience: t === "Everyone" ? "all" : "new" }),
            )}
            <p className="mut">
              {value.audience === "all"
                ? "Check notice and consent before changing existing subscriptions."
                : "Existing subscribers keep their price."}
            </p>
            <button
              className="b txt"
              onClick={() =>
                edit({
                  ...value,
                  monthly_cents: original.monthly_cents,
                  audience: original.audience,
                })
              }
            >
              Leave it
            </button>
          </div>
        )}
        <h2>Free to try</h2>
        {choices(
          "Free to try",
          trial,
          trial[value.trial_days / 7] ?? "No",
          (t) => edit({ ...value, trial_days: trial.indexOf(t) * 7 }),
        )}
        <label className="sw">
          <input
            type="checkbox"
            checked={value.tax}
            onChange={(e) => edit({ ...value, tax: e.target.checked })}
          />
          <i />
          <span>Include a 4.2% sales tax service fee in the estimate</span>
        </label>
        <p className="mut">Saving a draft leaves billing unchanged.</p>
      </div>
      <div>
        <h2>What you keep from {amount}</h2>
        <table className="plain keep">
          <tbody>
            {shops.map((s) => {
              const net = estimatedProceeds(s.id, cents, value.tax);
              if (net === null) return null;
              return (
                <tr key={s.id}>
                  <th scope="row">{s.name}</th>
                  <td className="barc">
                    <i
                      style={{
                        width: String(cents ? (net / cents) * 100 : 0) + "%",
                      }}
                    />
                  </td>
                  <td className="r">
                    <b>${(net / 100).toFixed(2)}</b>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
        <p className="mut">
          These estimates assume 15% for the App Store and Google Play. Windows,
          Mac and Linux use the website example of 2.9% plus 30¢, with the
          optional tax service fee. Check your actual checkout and rates before
          publishing.
        </p>
      </div>
    </div>
  );
}
