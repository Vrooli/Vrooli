import { useState } from "react";

export const choices = [
  ["browser", "Share one Chrome tab through Device Control"],
  ["mail", "Check a verification email in Vrooli Mail"],
  ["account", "Create a developer account"],
  ["key", "Store a signing key in Secrets Manager"],
  ["fee", "Review an enrollment fee"],
] as const;
type Step = (typeof choices)[number][0];

export type SetupReceipt = {
  setup_requests: Step[];
  fee_limit_cents: number;
  reviewed_fee_cents?: number;
  granted: string[];
  authorized_fee_cents: number;
  status: "requested" | "accepted" | "declined" | "closed" | "manual";
};

// Parse decimal digits directly. Floating-point multiplication can turn
// otherwise valid quotes into a different number of cents.
function cents(input: string) {
  if (!/^\d+(\.\d{1,2})?$/.test(input)) return null;
  const [whole, fraction = ""] = input.split(".");
  const n = Number(String(whole) + fraction.padEnd(2, "0"));
  return Number.isSafeInteger(n) ? n : null;
}
export function usd(value: number) {
  return (
    "$" +
    String(Math.floor(value / 100)) +
    "." +
    String(value % 100).padStart(2, "0")
  );
}

export function useSetupRequest() {
  const [steps, setSteps] = useState<Step[]>([]);
  const [fee, setFee] = useState("");
  const [ceiling, setCeiling] = useState("0.00");
  const paid = steps.includes("fee");
  const reviewed = paid ? cents(fee) : 0;
  const limit = paid ? cents(ceiling) : 0;
  const problem = !paid
    ? ""
    : !reviewed || limit === null
      ? "Enter a positive fee and a ceiling in dollars, such as 25.00."
      : reviewed > limit
        ? "The reviewed fee exceeds your ceiling. Adjust the ceiling or remove the fee request."
        : "";
  const description =
    paid && reviewed && limit && !problem
      ? "Reviewed fee " + usd(reviewed) + " · ceiling " + usd(limit)
      : "";
  return {
    steps,
    setSteps,
    paid,
    fee,
    setFee,
    ceiling,
    setCeiling,
    problem,
    description,
    body: {
      ...(steps.length ? { setup_requests: steps } : {}),
      ...(paid ? { reviewed_fee_cents: reviewed } : {}),
      fee_limit_cents: limit,
    },
  };
}
