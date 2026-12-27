import { useQuery } from "@tanstack/react-query";
import { useCopy } from "../../hooks/useCopy";
import { useKept } from "../../hooks/useKept";
import { useOverview } from "../../hooks/useLibrary";
import { useSetup } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { type Command, terminalLines } from "../../lib/terminal";
import { and } from "../../lib/words";
import { Chip, Chips, Press } from "../pieces/controls";
import { Pieces, Told } from "../pieces/Paragraph";
import { Back, Loaded, Title, Words } from "../pieces/words";

/** Everything here can also be done without a window: by hand, or by the agent a person already uses. */
export function Terminal() {
  const [agent, setAgent] = useKept("ask an agent", false);
  const lines = useQuery({ queryKey: ["terminal"], queryFn: terminalLines, staleTime: Infinity });
  return (
    <>
      <Back to="/rules">{t("title.rules")}</Back>
      <Title>{t("terminal.title")}</Title>
      <Chips label={t("terminal.way")}>
        <Chip on={!agent} onPress={() => { setAgent(false); }}>{t("terminal.byHand")}</Chip>
        <Chip on={agent} onPress={() => { setAgent(true); }}>{t("terminal.byAgent")}</Chip>
      </Chips>
      <Loaded query={lines} inside>{(commands) => (agent ? <ForAgent commands={commands} /> : <ByHand commands={commands} />)}</Loaded>
    </>
  );
}

function ByHand({ commands }: { commands: Command[] }) {
  const { data: setup } = useSetup();
  const copy = useCopy();
  return (
    <>
      <div className="screenful" tabIndex={0} role="group" aria-label={t("terminal.byHand")}>
        <p><b>$ {commands[0]?.line}</b></p>
        {setup ? <p><Pieces pieces={setup.paragraph} rules={setup.rules}>{(rule) => <Told><u>{rule.label}</u></Told>}</Pieces></p> : null}
      </div>
      <ul className="list tight">
        {commands.map(({ line, says }) => (
          <li key={line} className="arow"><Words name={<code>{line}</code>} note={says} /><Press small aria-label={t("copy.named", { line })} onClick={() => { void copy(line); }}>{t("copy.act")}</Press></li>
        ))}
      </ul>
    </>
  );
}

const A_FEW = 3;

function ForAgent({ commands }: { commands: Command[] }) {
  const { data: overview } = useOverview();
  const copy = useCopy();
  const names = (overview?.recent ?? []).slice(0, A_FEW).map((app) => app.name);
  const words = [t("terminal.ask"), commands[0] ? t("terminal.start", { line: commands[0].line }) : "", names.length ? t("terminal.want", { names: and(names) }) : "", t("terminal.showFirst")].filter(Boolean).join("\n");
  return (
    <>
      <pre className="screenful" tabIndex={0}>{words}</pre>
      <div className="acts"><Press look="main" onClick={() => { void copy(words); }}>{t("copy.act")}</Press></div>
    </>
  );
}
