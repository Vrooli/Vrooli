import { Button, Field, Note, Panel, PanelLoading, explain, useCompute, useComputers, useRefresh, useProblem } from "@vrooli/compute-ui";
import type { Computer } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { useState } from "react";

import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const LONGEST = 40;

export default function RenamePanel({ computerId }: { computerId: string }) {
  const { t } = useTranslation();
  const query = useComputers();
  const computer = query.data?.computers.find((one) => one.id === computerId);
  if (query.isPending) return <PanelLoading title={t(strings.one.rename)} />;
  if (!computer) return <Panel title={t(strings.one.rename)}><p>{t(strings.one.missing)}</p></Panel>;
  return <Form computer={computer} />;
}

function Form({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const { clients, w, close } = useCompute();
  const refresh = useRefresh();
  const [name, setName] = useState(computer.name);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useProblem();
  const save = async () => {
    const wanted = name.trim();
    if (!wanted || saving) return;
    setSaving(true);
    setProblem("");
    try {
      if (wanted !== computer.name) {
        await clients.computers.updateComputer({ id: computer.id, name: wanted });
        await refresh();
      }
      close();
    } catch (error) {
      setProblem(explain(error, w));
      setSaving(false);
    }
  };
  return (
    <Panel
      title={t(strings.one.rename)}
      footer={(
        <>
          {problem && <div role="alert"><Note hot>{problem}</Note></div>}
          <Button look="go" disabled={!name.trim()} busy={saving} onClick={() => { void save(); }}>{t(strings.account.save)}</Button>
        </>
      )}
    >
      <form onSubmit={(event) => { event.preventDefault(); void save(); }}>
        <Field label={t(strings.one.name)} value={name} maxLength={LONGEST} takesFocus onChange={setName} />
      </form>
    </Panel>
  );
}
