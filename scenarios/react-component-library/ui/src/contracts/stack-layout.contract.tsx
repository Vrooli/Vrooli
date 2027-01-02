import { Stack } from "../../../library/primitives/Stack/versions/1.2.4-draft.1/Stack";
import { Cluster } from "../../../library/primitives/Cluster/versions/1.0.3-draft.1/Cluster";
import { Inline } from "../../../library/primitives/Inline/versions/1.1.3-draft.1/Inline";

export function StackLayoutTokenContract() {
  return (
    <>
      <Stack gap="2xs" axis="row" wrap />
      <Cluster gap="lg" />
      <Inline gap="4xl" />
      {/* @ts-expect-error Spacing must be a declared design token. */}
      <Stack gap="nope" />
      {/* @ts-expect-error The legacy Cluster alias keeps the token contract. */}
      <Cluster gap="nope" />
      {/* @ts-expect-error The legacy Inline alias keeps the token contract. */}
      <Inline gap="nope" />
    </>
  );
}
