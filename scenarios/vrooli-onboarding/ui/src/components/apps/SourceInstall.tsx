import { PackageSourceKind, type PackageSourceOffer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Input } from "@vrooli/react-component-library/Input/1";
import { useEffect, useId, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { t } from "../../i18n";
import { reason } from "../../lib/refusal";
import { go } from "../../lib/router";
import { plainMomentOf, sentence, size } from "../../lib/words";
import { Act, Go, Press } from "../pieces/controls";
import { Back, Facts, Note, Title } from "../pieces/words";

/** Verified identity of a package, with its cost and limits, before any change is planned. */
export function SourceInstall() {
  const api = useApi();
  const { mayChange, busy } = useChange();
  const fieldId = useId();
  const field = useRef<HTMLInputElement>(null);
  const result = useRef<HTMLElement>(null);
  const returning = useRef(false);
  const [location, setLocation] = useState("");
  const [checking, setChecking] = useState(false);
  const [reviewing, setReviewing] = useState(false);
  const [failed, setFailed] = useState("");
  const [found, setFound] = useState<{ offer: PackageSourceOffer; location: string }>();

  // The result replaces the form, so keyboard focus moves to it. Checking
  // another source puts the focus back in the empty field.
  useEffect(() => {
    if (found) {
      result.current?.focus();
      return;
    }
    if (returning.current) {
      returning.current = false;
      field.current?.focus();
    }
  }, [found]);

  const checkAnother = (): void => {
    returning.current = true;
    setFound(undefined);
    setFailed("");
    setLocation("");
  };

  const kindWord = (kind: PackageSourceKind): string => {
    switch (kind) {
      case PackageSourceKind.LOCAL_FILE: return t("source.kindLocal");
      case PackageSourceKind.HTTPS_LINK: return t("source.kindLink");
      case PackageSourceKind.OFFICIAL: return t("source.kindOfficial");
      default: return t("source.kind");
    }
  };

  const inspect = async (): Promise<void> => {
    const asked = location.trim();
    if (!asked || checking) return;
    setChecking(true);
    setFailed("");
    setFound(undefined);
    try {
      const offer = await api.inspectSource("", asked);
      setFound({ offer, location: asked });
      // The private locator is kept only for the next exact plan, not shown again.
      setLocation("");
    } catch (error) {
      setFailed(reason(error) || t("source.failed"));
    } finally {
      setChecking(false);
    }
  };

  const review = async (offer: PackageSourceOffer, source: string): Promise<void> => {
    if (reviewing) return;
    setReviewing(true);
    setFailed("");
    try {
      const one = offer.installed ? wish.updateFrom(offer.appId, source) : wish.addFrom(offer.appId, source);
      // Plan on the server with the private locator in the request body only.
      // The page and history carry the opaque review handle, never the locator.
      const plan = await api.plan([one]);
      if (!plan.planId) throw new Error(t("source.failed"));
      const done = t(offer.installed ? "done.updated" : "done.added", { name: offer.name || offer.appId });
      setReviewing(false);
      go(`/plan?review=${encodeURIComponent(plan.planId)}`, { data: { done } });
    } catch (error) {
      setFailed(reason(error) || t("source.failed"));
      setReviewing(false);
    }
  };

  const usable = Boolean(found && found.offer.compatible && found.offer.proof && !(found.offer.installed && !found.offer.canUpdate));

  const offerName = found ? (found.offer.name || found.offer.publisher || found.offer.appId) : "";

  return (
    <>
      <Back to="/apps/more">{t("nav.apps")}</Back>
      <Title sub={found ? undefined : t("source.hint")}>{t("source.title")}</Title>
      <p className="unseen" role="status" aria-live="polite">
        {found ? `${t("source.identity")}: ${offerName}` : ""}
      </p>
      {found ? (
        <section ref={result} tabIndex={-1} aria-label={t("source.identity")}>
          <h2>{offerName}</h2>
          <Facts
            facts={[
              found.offer.name && found.offer.publisher && [t("source.publisher"), found.offer.publisher],
              found.offer.version && [t("source.version"), found.offer.version],
              [t("source.download"), size(found.offer.downloadBytes)],
              found.offer.expandedBytes > 0n && [t("source.expanded"), size(found.offer.expandedBytes)],
            ]}
          />
          {!found.offer.compatible ? <Note tone="bad" icon="mind">{t("source.incompatible")}</Note> : null}
          {!found.offer.proof ? <Note tone="bad" icon="mind">{t("source.unproven")}</Note> : null}
          {failed ? <Note tone="bad" icon="mind">{sentence(failed)}</Note> : null}
          <div className="acts">
            <Act look="main" disabled={!usable || busy || reviewing} onPress={() => { if (found) void review(found.offer, found.location); }}>
              {t(found.offer.installed ? "source.reviewUpdate" : "source.reviewAdd")}
            </Act>
            <Go to="/apps/more" className="textbutton">{t("act.notNow")}</Go>
            <Press type="button" look="quiet" small onClick={checkAnother}>{t("source.another")}</Press>
          </div>
          <details className="more">
            <summary>{t("app.moreAbout", { name: offerName })}</summary>
            <Facts
              facts={[
                [t("source.kind"), kindWord(found.offer.kind)],
                found.offer.fingerprint && [t("source.fingerprint"), <code key="fingerprint">{found.offer.fingerprint}</code>],
                found.offer.releasedAt && [t("source.released"), plainMomentOf(found.offer.releasedAt)],
                [t("source.compatible"), found.offer.compatible ? t("source.yes") : t("source.no")],
                [t("source.proof"), found.offer.proof ? t("source.yes") : t("source.no")],
                found.offer.installed && [t("source.installed"), t(found.offer.canUpdate ? "source.canUpdate" : "source.alreadyCurrent")],
              ]}
            />
          </details>
        </section>
      ) : (
        <>
          <form
            className="field"
            onSubmit={(event) => {
              event.preventDefault();
              void inspect();
            }}
          >
            <label htmlFor={fieldId}>{t("source.label")}</label>
            <Input
              ref={field}
              id={fieldId}
              type="text"
              inputMode="url"
              autoComplete="off"
              spellCheck={false}
              value={location}
              placeholder={t("source.placeholder")}
              onChange={(event) => { setLocation(event.target.value); setFailed(""); }}
            />
            <p className="fine">{t("source.localNote")}</p>
            <div className="acts">
              <Press type="submit" look="main" disabled={!mayChange || checking || !location.trim()}>
                {t(checking ? "source.checking" : "source.check")}
              </Press>
            </div>
          </form>
          {failed ? <Note tone="bad" icon="mind">{sentence(failed)}</Note> : null}
        </>
      )}
    </>
  );
}
