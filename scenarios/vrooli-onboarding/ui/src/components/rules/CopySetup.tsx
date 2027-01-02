import { toJson } from "@bufbuild/protobuf";
import { type ExportSetupResponse, SetupSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useCopy } from "../../hooks/useCopy";
import { useScene } from "../../hooks/usePicture";
import { useTakenSetup } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { saveFile } from "../../lib/saveFile";
import { Press } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";

/** The plan of this house, for another computer. It holds apps and rules, and never a key. */
export function CopySetup() {
  useScene({ view: { at: "front", blueprint: true } });
  return (
    <>
      <Back to="/rules">{t("title.rules")}</Back>
      <Loaded query={useTakenSetup()}>{(taken) => <Plan taken={taken} />}</Loaded>
    </>
  );
}

function Plan({ taken: { computer, setup } }: { taken: ExportSetupResponse }) {
  const copy = useCopy();
  if (!setup) return <Title>{t("takeSetup.none")}</Title>;
  const text = JSON.stringify(toJson(SetupSchema, setup), null, 2);
  return (
    <>
      <Title>{t("takeSetup.title")}</Title>
      <Facts facts={[[t("takeSetup.goes"), t("takeSetup.appsAndRules", { count: setup.apps.length, rules: t("takeSetup.rules", { count: Object.keys(setup.rules).length }) })], [t("takeSetup.stays"), t("takeSetup.staysWhat")]]} />
      <Note icon="lock">{t("takeSetup.noKeys")}</Note>
      <div className="acts">
        <Press look="main" onClick={() => { saveFile(`${computer?.name || t("takeSetup.file")}.json`, text); }}>{t("takeSetup.save")}</Press>
        <Press onClick={() => { void copy(text); }}>{t("copy.act")}</Press>
      </div>
      <details className="more"><summary>{t("takeSetup.look")}</summary><pre className="line" tabIndex={0}>{text}</pre></details>
    </>
  );
}
