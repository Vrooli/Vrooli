import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useAction, useData } from "./api";
import { Fact, Notice } from "./common";
import { DraftVoice, type Voice } from "./DraftVoice";
import { DraftPicker } from "./Intake";
export function PrivateVoice({ id }: { id: string }) {
  const { t } = useTranslation();

  const route = "jobs/" + encodeURIComponent(id);
  const proof = useData<{ voice?: Voice; revoked?: boolean }>(
    route + "/receipt",
  );
  const action = useAction();
  const [approve, setApprove] = useState(false);
  const [piece, setPiece] = useState("");
  if (proof.error) return <Notice error={proof.error} retry={proof.refetch} />;
  if (!proof.data)
    return (
      <p role="status">
        {t(strings.studioCollector.checkingTheServingReceipt)}
      </p>
    );
  if (proof.data.revoked)
    return (
      <p className="tr-issue">
        {t(
          strings.studioCollector.permissionWasWithdrawnThisVoiceIsUnavailable,
        )}
      </p>
    );
  const voice = proof.data.voice;
  if (!voice)
    return (
      <section className="tr-verdict">
        <h3>{t(strings.studioCollector.reviewPrivateUse)}</h3>
        <p>
          {t(
            strings.studioCollector
              .theRequiredReadingsAndAutomaticChecksPassedProseS,
          )}
        </p>
        <label className="tr-check">
          <input
            type="checkbox"
            checked={approve}
            onChange={(e) => setApprove(e.target.checked)}
          />
          {t(strings.studioCollector.iReviewedThisVoiceAndAuthorizePrivateUse)}
        </label>
        <button
          className="primary"
          disabled={!approve || action.busy}
          onClick={() =>
            action.run(async (send) => {
              setApprove(false);
              const verified = await send<Voice>(route + "/promote", {
                confirmation: "I reviewed this voice and authorize private use",
              });
              if (verified.jobId !== id || !verified.receipt)
                throw new Error(t(strings.studioTraining.wrongReceipt));
            })
          }
        >
          {t(strings.studioCollector.verifyPrivateVoice)}
        </button>
        <Notice error={action.error} />
      </section>
    );
  if (!voice.receipt || voice.jobId !== id)
    return (
      <p className="tr-issue">
        {t(
          strings.studioCollector
            .theReceiptDidNotMatchThisRunRefreshBeforeAttachin,
        )}
      </p>
    );
  return (
    <section className="tr-two">
      <div>
        <h3>{t(strings.studioCollector.tryThisVoiceOnOneDraft)}</h3>
        <p className="quiet">
          {t(
            strings.studioCollector
              .theDraftTextStaysUnchangedNewRevisionsUseThisPriv,
          )}
        </p>
        <Fact label={t(strings.studioCollector.model)}>{voice.model}</Fact>
        <Fact label={t(strings.studioCollector.verified)}>
          {new Date(voice.verifiedAt).toLocaleString()}
        </Fact>
      </div>
      <div>
        <DraftPicker selected={piece} setSelected={setPiece} />
        {piece && <DraftVoice pieceId={piece} voice={voice} key={piece} />}
      </div>
    </section>
  );
}
