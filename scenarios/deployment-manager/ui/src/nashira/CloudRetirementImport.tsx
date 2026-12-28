import { RentalLink } from "./CloudOwner";
import { Hold } from "./Hold";

export function CloudRetirementImport({
  server,
  showServerLink = true,
  publicationDecision = false,
  disabled,
  record,
}: {
  server: string;
  showServerLink?: boolean;
  publicationDecision?: boolean;
  disabled: boolean;
  record: () => void;
}) {
  return (
    <section className="cc-stack rd-warning">
      <strong>Has this server been retired?</strong>
      <p>
        Billing for <b>{server}</b> may continue. If its lease ended or someone
        already retired it, import the receipt from Compute Manager.
      </p>
      {publicationDecision ? (
        <p>
          <strong>Importing closes this release without approval.</strong>{" "}
          We’ll verify the original order and deployment, then save the receipt
          with the review and check results. This release can’t resume or be
          promoted. No server will be ordered or shut down.
        </p>
      ) : (
        <p>
          This checks the original server and purchase. It won’t shut down a
          server or order another one. Once confirmed, this attempt stays in
          history and can’t resume or be promoted.
        </p>
      )}
      <div className="cc-actions">
        {showServerLink && <RentalLink instance={server} />}
        <Hold
          label="import retirement receipt"
          disabled={disabled}
          confirm={record}
        />
      </div>
    </section>
  );
}
