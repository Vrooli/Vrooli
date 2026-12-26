import { useState } from "react";
import { type Seller, type OfficeData } from "./officeState";

export function SellerCard({
  seller,
  planning,
  tracked,
  save,
  busy,
}: {
  seller: Seller;
  planning?: OfficeData["planning"];
  tracked: number;
  save: (seller: Seller, reset: boolean) => void;
  busy: boolean;
}) {
  const [d, set] = useState(seller);
  const [confirmed, confirm] = useState(false);
  const resets =
    tracked > 0 &&
    (seller.kind !== d.kind ||
      (d.kind === "me" &&
        (seller.play_joined ?? "") !== (d.play_joined ?? "")));
  const [edit, editing] = useState(false);
  if (seller.kind && !edit)
    return (
      <div className="card1">
        {[
          [
            "Name",
            seller.name,
            seller.kind === "company" ? "Company" : "Individual",
          ],
          ["Address", seller.address, "Public contact"],
          ["Email", seller.email, "Public contact"],
          ["Phone", seller.phone, "Public contact"],
        ].map(([label, value, scope]) => (
          <div className="arow" key={label}>
            <span>
              <small>{label}</small>
              <b>{value || "Not provided"}</b>
            </span>
            <small className="sw1">{scope}</small>
          </div>
        ))}
        <button className="b" onClick={() => editing(true)}>
          Edit seller
        </button>
      </div>
    );
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        if (JSON.stringify(d) === JSON.stringify(seller)) {
          editing(false);
          return;
        }
        if (!resets || confirmed) save(d, resets);
      }}
    >
      <h1>Who’s selling?</h1>
      <p className="mut">
        Choose the person or company that will own the store accounts. This
        choice applies to all your apps.
      </p>
      <div className="ways">
        {(["company", "me"] as const).map((k) => (
          <div key={k} className="way">
            <h3>{k === "me" ? "Just you" : "A company"}</h3>
            <p>
              {k === "me"
                ? "People see your own name."
                : "People see your company’s name."}
            </p>
            {k === "company" ? (
              <ul>
                <li>
                  Use the company’s contact details to keep yours separate.
                </li>
                {planning && (
                  <li>
                    Allow {planning.business_days} days for a business number if
                    you need one.
                  </li>
                )}
                <li>
                  You can prepare your website and Linux shop while you wait.
                </li>
                <li>The calendar skips the personal Google Play test.</li>
              </ul>
            ) : (
              <ul>
                <li>Customers may see your personal contact details.</li>
                <li>The calendar skips the company paperwork.</li>
                {planning && (
                  <li>
                    For a Play account created after{" "}
                    {new Date(
                      planning.play_cutoff + "T12:00:00Z",
                    ).toLocaleDateString("en-US", {
                      month: "long",
                      day: "numeric",
                      year: "numeric",
                      timeZone: "UTC",
                    })}
                    , plan for {planning.test_people} testers for{" "}
                    {planning.test_days} days.
                  </li>
                )}
              </ul>
            )}
            <button
              type="button"
              className={d.kind === k ? "b pri" : "b"}
              aria-pressed={d.kind === k}
              onClick={(event) => {
                const form = event.currentTarget.form;
                confirm(false);
                set({ ...d, kind: k });
                requestAnimationFrame(() =>
                  form?.querySelector("input")?.focus(),
                );
              }}
            >
              {k === "me" ? "Just me" : "A company"}
            </button>
          </div>
        ))}
      </div>
      {d.kind && (
        <div className="card1">
          {(["name", "email", "phone", "address"] as const).map((k) => (
            <label className="field" key={k}>
              <span>
                {k === "name"
                  ? "Seller name"
                  : k === "email"
                    ? "Public email"
                    : k === "phone"
                      ? "Public phone"
                      : "Public address"}
              </span>
              <input
                type={k === "email" ? "email" : "text"}
                required={k === "name"}
                value={d[k]}
                onChange={(e) => set({ ...d, [k]: e.target.value })}
              />
            </label>
          ))}
          {d.kind === "me" && (
            <label className="field">
              <span>Personal Play account created on</span>
              <input
                type="date"
                value={d.play_joined ?? ""}
                onChange={(e) => {
                  confirm(false);
                  set({ ...d, play_joined: e.target.value });
                }}
              />
              <small>
                Leave blank to plan for a closed test. Changing the account
                resets tracked tests.
              </small>
            </label>
          )}
          <p className="mut">
            Use details intended for customers. Changing this record won’t
            change a store account.
          </p>
          {resets && (
            <label className="reset-play">
              <input
                type="checkbox"
                checked={confirmed}
                onChange={(e) => confirm(e.target.checked)}
              />
              Reset saved Google Play test progress for {tracked}{" "}
              {tracked === 1 ? "app" : "apps"} when I save this account change.
            </label>
          )}
          <button
            className="b pri"
            disabled={busy || !d.name.trim() || (resets && !confirmed)}
          >
            Save seller
          </button>
        </div>
      )}
    </form>
  );
}
