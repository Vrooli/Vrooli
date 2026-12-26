// Only the isolated facilitator fixture invokes this program. It checks typed
// authorization offline, independently from the SDK that constructed it.
import { recoverTypedDataAddress } from "viem";
import { readFileSync } from "node:fs";

try {
  const { paymentPayload, paymentRequirements: wanted } = JSON.parse(readFileSync(0, "utf8"));
  const { authorization: auth, signature } = paymentPayload.payload;
  const now = BigInt(Math.floor(Date.now() / 1000));
  if (wanted.asset !== "0x" + "2".repeat(40) ||
      wanted.payTo !== "0x" + "3".repeat(40) ||
      wanted.network !== "eip155:8453" || wanted.scheme !== "exact" ||
      wanted.extra.name !== "USD Coin" || wanted.extra.version !== "2" ||
      wanted.extra.assetTransferMethod !== "eip3009" ||
      wanted.amount !== "1000000" || auth.value !== wanted.amount ||
      auth.to !== wanted.payTo || BigInt(auth.validAfter) >= now ||
      BigInt(auth.validBefore) <= now ||
      BigInt(auth.validBefore) > now + BigInt(wanted.maxTimeoutSeconds) ||
      !/^0x[0-9a-f]{64}$/i.test(auth.nonce)) throw Error();
  const recovered = await recoverTypedDataAddress({
    domain: { name: "USD Coin", version: "2", chainId: 8453, verifyingContract: wanted.asset },
    primaryType: "TransferWithAuthorization",
    types: {
      TransferWithAuthorization: [
        { name: "from", type: "address" }, { name: "to", type: "address" },
        { name: "value", type: "uint256" }, { name: "validAfter", type: "uint256" },
        { name: "validBefore", type: "uint256" }, { name: "nonce", type: "bytes32" },
      ],
    },
    message: auth, signature,
  });
  if (recovered.toLowerCase() !== auth.from.toLowerCase()) throw Error();
  process.stdout.write(recovered);
} catch {
  process.exitCode = 1;
}
