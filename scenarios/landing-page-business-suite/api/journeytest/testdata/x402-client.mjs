// Official x402 v2 fetch and EVM client. Single disposable fixture origin,
// no RPC, wallets, browser credentials, durable keys or external service.
import { wrapFetchWithPaymentFromConfig, decodePaymentResponseHeader } from "@x402/fetch";
import { x402Client } from "@x402/core/client";
import { ExactEvmScheme } from "@x402/evm/exact/client";
import { generatePrivateKey, privateKeyToAccount } from "viem/accounts";
import { createHash, randomBytes } from "node:crypto";
import { createInterface } from "node:readline";

let stage = "setup";
function check(ok) {
  if (!ok) throw Error();
}

async function main() {
  const origin = process.argv[2];
  check(/^http:\/\/127\.0\.0\.1:\d+$/.test(origin));
  const base = origin + "/api/v1/service-orders";
  const account = privateKeyToAccount(generatePrivateKey());
  const token = randomBytes(32).toString("hex");
  const key = randomBytes(16).toString("hex");
  const job = { url: "fixture://healthy", profile: "quick", expect_text: "Ready" };
  const body = { offer_id: "website-verification", offer_version: 1, door: "x402", idempotency_key: key, job_input: job };
  const request = (path, data, changes = {}) => new Request(base + path, {
    method: data === undefined ? "GET" : "POST", redirect: "error",
    headers: { Authorization: "Bearer " + token, "Content-Type": "application/json", ...changes },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
  async function local(req, expected) {
    check(new URL(req.url).origin === origin && req.redirect === "error");
    const response = await fetch(req);
    if (response.status !== expected) {
      console.error("Unexpected HTTP status", response.status, "expected", expected);
      throw Error();
    }
    check(response.headers.get("cache-control") === "no-store");
    return response;
  }
  stage = "preflight denials";
  await local(request("", body, { Origin: "https://example.invalid" }), 403);
  await local(request("", body, { "X-Forwarded-For": "127.0.0.1" }), 403);
  await local(request("", { ...body, payment_signature: "invalid" }), 400);
  await local(request("", { ...body, mode: "production" }), 400);
  await local(request("", { ...body, agent_manager_run_id: "40365fd0-3b71-445a-97c4-ddcdea6b7920" }), 422);
  await local(request("", body, { Authorization: "" }), 403);
  stage = "official client challenge";
  let attempts = 0, signature;
  const schemes = [{ network: "eip155:8453", client: new ExactEvmScheme(account) }];
  const cap = maxAmountPerPayment => ({ allowedAssets: [{
    network: "eip155:8453", asset: "0x" + "2".repeat(40), maxAmountPerPayment,
  }] });
  const checkout = wrapFetchWithPaymentFromConfig(async req => {
    attempts++;
    stage = "SDK dispatched request " + attempts;
    check(req.url === base && attempts <= 2);
    if (attempts === 1) {
      check(!req.headers.has("payment-signature"));
      const res = await local(req, 402);
      stage = "challenge decode";
      const header = res.headers.get("payment-required");
      const terms = JSON.parse(Buffer.from(header, "base64").toString("utf8"));
      check(terms.x402Version === 2 && terms.resource.url === base && terms.accepts.length === 1);
      stage = "challenge amount and scheme";
      const price = terms.accepts[0];
      check(price.scheme === "exact" && price.network === "eip155:8453" &&
        price.amount === "1000000" && price.maxTimeoutSeconds === 300 &&
        price.payTo === "0x" + "3".repeat(40) && price.asset === "0x" + "2".repeat(40) &&
        price.extra.assetTransferMethod === "eip3009" &&
        price.extra.name === "USD Coin" && price.extra.version === "2");
      await local(request("/recover", { idempotency_key: key }), 404);
      stage = "SDK synthetic token and spending gates";
      for (const spendControls of [undefined, cap("999999")]) {
        let refused = false;
        try {
          await x402Client.fromConfig({ schemes, spendControls }).createPaymentPayload(terms);
        } catch (err) {
          refused = err.message.includes("spendControls");
        }
        check(refused);
      }
      stage = "SDK payload construction";
      return res;
    }
    stage = "official signed retry";
    signature = req.headers.get("payment-signature");
    check(signature && req.headers.get("authorization") === "Bearer " + token);
    const res = await local(req, 503);
    check(!res.headers.has("payment-response") && !res.headers.has("payment-required"));
    return res;
  }, { schemes, spendControls: cap("1000000") });
  const interrupted = await checkout(request("", body));
  check(interrupted.status === 503 && attempts === 2);
  stage = "private recovery";
  const recover = () => local(request("/recover", { idempotency_key: key }), 200);
  const pending = await (await recover()).json();
  check(pending.state === "capture_pending" && !pending.capture_id && pending.mode === "sandbox");
  const path = "/" + pending.order_id;
  const signed = { "Payment-Signature": signature };
  await local(request("", { ...body, job_input: { ...job, profile: "standard" } }, signed), 409);
  await local(request("", body, { ...signed, Authorization: "Bearer " + "f".repeat(64) }), 409);
  await local(request("", body), 409);
  await local(request(path + "/result"), 409);
  stage = "same signature recovery";
  const paid = await local(request("", body, signed), 200);
  const header = paid.headers.get("payment-response");
  const receipt = decodePaymentResponseHeader(header);
  const order = await paid.json();
  check(order.state === "ledger_pending" && order.order_id === pending.order_id);
  check(receipt.success === true && receipt.network === "eip155:8453" &&
    receipt.payer.toLowerCase() === account.address.toLowerCase() && receipt.amount === "1000000" &&
    /^0x[0-9a-f]{64}$/.test(receipt.transaction) && receipt.transaction === order.capture_id);
  await local(request(path + "/result"), 409);
  await local(request(path + "/reconcile", null), 400);
  await local(new Request(base + path + "/reconcile", { method: "POST", headers: request("").headers, redirect: "error" }), 503);
  stage = "seller posting";
  console.log("DRAIN");
  const lines = createInterface({ input: process.stdin });
  for await (const line of lines) {
    check(line === "ACK");
    break;
  }
  const action = name => new Request(base + path + "/" + name, { method: "POST", headers: request("").headers, redirect: "error" });
  const final = await local(action("reconcile"), 200);
  check(final.headers.get("payment-response") === header);
  const confirmed = await final.json();
  check(confirmed.state === "reconciled" && confirmed.ledger_posting_id && confirmed.ledger_receipt_id);
  stage = "receipt replay";
  for (const response of [await recover(), await local(request("", body, signed), 200), await local(request(path), 200)]) {
    check(response.headers.get("payment-response") === header);
    const replay = await response.json();
    check(replay.order_id === order.order_id && replay.ledger_receipt_id === confirmed.ledger_receipt_id);
  }
  await local(action("refund"), 409);
  stage = "buyer ZIP";
  const archive = await local(request(path + "/result"), 200);
  const bytes = Buffer.from(await archive.arrayBuffer());
  const digest = createHash("sha256").update(bytes).digest("hex");
  check(bytes[0] === 80 && bytes[1] === 75 && archive.headers.get("x-content-sha256") === digest);
  await local(request(path + "/accept", { result_sha256: digest }), 200);
  stage = "malformed signature cannot start an execution";
  const bad = JSON.parse(Buffer.from(signature, "base64").toString("utf8"));
  bad.payload.signature = "0x" + "0".repeat(130);
  const invalid = request("", { ...body, idempotency_key: key + "-invalid" }, {
    Authorization: "Bearer " + randomBytes(32).toString("hex"),
    "Payment-Signature": Buffer.from(JSON.stringify(bad)).toString("base64"),
  });
  const denied = await local(invalid, 402);
  check(!denied.headers.has("payment-required"));
  const rejection = decodePaymentResponseHeader(denied.headers.get("payment-response"));
  check(!rejection.success && rejection.errorReason === "invalid_payload" && rejection.transaction === "");
  check((await denied.json()).state === "declined");
  console.log("PASS");
}

main().catch((error) => {
  console.error(error.name, error.cause?.name ?? "", (error.stack ?? "").split("\n").filter(line => line.trim().startsWith("at ")).slice(0, 2).join(" "));
  // Never print a submitted signature, buyer proof or signing material.
  console.error("Failed qualification during", stage);
  process.exitCode = 1;
});
