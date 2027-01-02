import { EvidenceFact, type EvidenceFactProps } from "./EvidenceFact";

/** The fact is a dt and dd pair, so its smallest valid host is a description list. */
export function InList({ args }: { args: EvidenceFactProps }) {
  return (
    <dl style={{ margin: 0 }}>
      <EvidenceFact {...args} />
    </dl>
  );
}
