import type { Checkout } from "./sales";

export function CheckoutReport({
  checkout,
  name,
  month,
}: {
  checkout: Checkout;
  name?: string;
  month: string;
}) {
  const { started, paid } = checkout;
  const missing = started - paid;
  return (
    <section
      className={"checkout-report" + (missing ? " gap" : "")}
      aria-label="Website checkout results"
    >
      <h2>{name && name + " · "}Website checkout</h2>
      <small>{month} · UTC</small>
      <p>
        <strong>
          {paid} of {started}
        </strong>{" "}
        {started === 1 ? "checkout" : "checkouts"} with payment recorded within
        24 hours.
      </p>
      <div className="checkout-meter" aria-hidden="true">
        <i style={{ width: String((paid / started) * 100) + "%" }} />
      </div>
      {missing > 0 && (
        <p className="checkout-gap">
          Check for delayed reports before treating the gap as lost sales.
        </p>
      )}
      <details>
        <summary>What counts?</summary>
        <p>
          Live website checkouts started in the selected month, with money due
          immediately and a full day to pay. Each session counts once.
        </p>
        <p>
          Downloads and updates count requests, including repeats. They can’t
          tell us how many people reached checkout.
        </p>
      </details>
    </section>
  );
}
