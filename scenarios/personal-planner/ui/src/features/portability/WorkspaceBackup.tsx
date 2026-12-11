import { useState, type ReactNode } from "react";
import { useMutation } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";

import { downloadWorkspaceFile } from "../../api/portability";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { localParts } from "../../lib/mealBlock";
import { WorkLifecycle } from "./WorkLifecycle";
import { NativeExport } from "./NativeExport";
import { NativeRestore } from "./NativeRestore";

const copy = strings.pages.portability;

export function WorkspaceBackup({ className, label, timezone }: { className?: string; label?: ReactNode; timezone?: string }) {
  const { t } = useTranslation();
  const [startDate, setStartDate] = useState<string>();
  const [endDate, setEndDate] = useState<string>();
  const from = startDate ?? localParts(new Date(), timezone || "UTC").date;
  const through = endDate ?? from;
  const [includeTitles, setIncludeTitles] = useState(false);
  const [includeSessions, setIncludeSessions] = useState(false);
  const backup = useMutation({ mutationFn: (format: "workspace.json" | "actuals.csv") => downloadWorkspaceFile(format) });
  const calendar = useMutation({ mutationFn: () => downloadWorkspaceFile("calendar.ics", { from, through, includeTitles, includeSessions }) });
  return (
    <SettingsList.Group className={className} label={label ?? t(copy.title)}>
      <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.download)} hint={t(copy.downloadHint)}>
        <div className="integration-actions">
          <Button type="button" variant="secondary" disabled={backup.isPending} onClick={() => backup.mutate("workspace.json")}>{t(copy.workspace)}</Button>
          <Button type="button" variant="secondary" disabled={backup.isPending} onClick={() => backup.mutate("actuals.csv")}>{t(copy.actuals)}</Button>
        </div>
        {backup.isError && <p role="alert">{t(copy.downloadError)}</p>}
      </SettingsList.Row>

      <NativeExport />

      <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.calendar)} hint={t(copy.calendarHint)}>
        <form className="settings-profile-form" onSubmit={(event) => { event.preventDefault(); calendar.mutate(); }}>
          <div className="settings-transition-grid">
            <FormField required label={t(copy.from)} control={<Input type="date" required value={from} onChange={(event) => {
              const next = event.target.value;
              setStartDate(next);
              if (endDate && next > endDate) setEndDate(next);
            }} />} />
            <FormField required label={t(copy.through)} control={<Input type="date" required min={from} value={through} onChange={(event) => setEndDate(event.target.value)} />} />
          </div>
          <Switch label={t(copy.titles)} checked={includeTitles} onCheckedChange={setIncludeTitles} />
          <Switch label={t(copy.sessions)} checked={includeSessions} onCheckedChange={setIncludeSessions} />
          <Button type="submit" variant="secondary" disabled={calendar.isPending || !from || !through || through < from}>{t(copy.downloadCalendar)}</Button>
          {calendar.isError && <p role="alert">{t(copy.downloadError)}</p>}
        </form>
      </SettingsList.Row>

      <NativeRestore />
      <WorkLifecycle />
    </SettingsList.Group>
  );
}
