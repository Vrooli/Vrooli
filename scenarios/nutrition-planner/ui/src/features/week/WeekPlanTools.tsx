import { useLocation } from "react-router-dom";
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { NotificationBadge } from "@vrooli/react-component-library/NotificationBadge/1";
import { BottomSheet } from "@vrooli/react-component-library/BottomSheet/1";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { CalendarClock, ChevronLeft, ChevronRight, CreditCard, Download, Ellipsis, FileText, RotateCw } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { getWeeklyDraft, weeklyDraftQueryKey } from "../../api/weeklyDrafts";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { getCurrentLocale, getLocaleConfig, useTranslation } from "../../i18n";

const copy = strings.week;
type Tool = "download" | "drafts" | "budget";

export function WeekPlanTools({ phone, workspaceId, hasPlan, replanDisabled, exportDisabled, exporting, onReplan, onExport, drafts, budget }: {
  phone: boolean;
  workspaceId: string;
  hasPlan: boolean;
  replanDisabled: boolean;
  exportDisabled: boolean;
  exporting: boolean;
  onReplan: () => void;
  onExport: (format: "A4" | "LETTER") => void;
  drafts: (dismiss: () => void) => ReactNode;
  budget: (dismiss: () => void) => ReactNode;
}) {
  const { t } = useTranslation();
  const { hash } = useLocation();
  const [open, setOpen] = useState(hash === "#drafts");
  const [tool, setTool] = useState<Tool | undefined>(hash === "#drafts" ? "drafts" : undefined);
  const backButton = useRef<HTMLButtonElement>(null);
  const sheetTitle = useRef<HTMLSpanElement>(null);
  const rtl = getLocaleConfig(getCurrentLocale()).dir === "rtl";
  const Forward = rtl ? ChevronLeft : ChevronRight;
  const Back = rtl ? ChevronRight : ChevronLeft;
  const mobileTrigger = useRef<HTMLButtonElement>(null);
  const desktopTrigger = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (phone && open && tool) backButton.current?.focus();
  }, [phone, open, tool]);
  const status = useQuery({
    queryKey: weeklyDraftQueryKey(workspaceId),
    queryFn: () => getWeeklyDraft(workspaceId),
    enabled: Boolean(workspaceId),
    retry: false,
    staleTime: 60_000,
    refetchInterval: 60_000,
  });
  const ready = Boolean(status.data?.latestDraft);
  const title = t(copy.planTools);
  const close = () => {
    setOpen(false);
    requestAnimationFrame(() => {
      if (phone) mobileTrigger.current?.focus();
      else desktopTrigger.current?.querySelector("button")?.focus();
    });
  };
  const exportPDF = (format: "A4" | "LETTER") => {
    close();
    onExport(format);
  };
  const replan = () => {
    close();
    onReplan();
  };
  const rows = [
    ...(hasPlan ? [
      { label: t(copy.replan), icon: RotateCw, testId: selectors.weekActions.replan, action: replan, opensDialog: false, disabled: replanDisabled },
      { label: t(exporting ? copy.exporting : copy.download), icon: Download, testId: undefined, action: () => setTool("download"), opensDialog: true, disabled: exportDisabled },
    ] : []),
    ...(workspaceId ? [{ label: t(strings.weeklyDraft.title), icon: CalendarClock, testId: undefined, action: () => setTool("drafts"), opensDialog: true, disabled: false }] : []),
    { label: t(copy.checkoutBudget.heading), icon: CreditCard, testId: undefined, action: () => setTool("budget"), opensDialog: true, disabled: false },
  ];
  const activeTitle = tool === "download" ? t(copy.download) : tool === "drafts" ? t(strings.weeklyDraft.title) : tool === "budget" ? t(copy.checkoutBudget.heading) : title;
  const content = tool === "download" ? <div className="week-tools-list">
    <button type="button" disabled={exportDisabled} onClick={() => exportPDF("A4")}><FileText aria-hidden="true" /><span>{t(strings.recipe.a4)}</span></button>
    <button type="button" disabled={exportDisabled} onClick={() => exportPDF("LETTER")}><FileText aria-hidden="true" /><span>{t(strings.recipe.letter)}</span></button>
  </div> : tool === "drafts" ? drafts(close) : tool === "budget" ? budget(close) : <div className="week-tools-list">
    {rows.map(({ label, icon: Icon, testId, disabled, action, opensDialog }) => <button key={label} data-testid={testId} type="button" disabled={disabled} onClick={action}>
      <Icon aria-hidden="true" /><span>{label}</span>{opensDialog && <Forward aria-hidden="true" className="week-tools-chevron" />}
    </button>)}
  </div>;
  const label = ready ? `${title} · ${t(strings.weeklyDraft.ready)}` : title;
  const glyph = ready ? <NotificationBadge dot tone="info" aria-hidden="true"><Ellipsis aria-hidden="true" /></NotificationBadge> : <Ellipsis aria-hidden="true" />;
  return phone ? <>
    <IconButton ref={mobileTrigger} data-testid={selectors.weekActions.tools} aria-label={label} title={title} surface="ghost" size="lg" aria-haspopup="dialog" aria-expanded={open} onClick={() => { setTool(undefined); setOpen(true); }}>{glyph}</IconButton>
    <BottomSheet open={open} onClose={close} title={<span className="week-tools-sheet-title" ref={sheetTitle} tabIndex={-1}>{activeTitle}</span>} ariaLabel={activeTitle} closeLabel={t(strings.cook.close)}
      initialFocusRef={sheetTitle} returnFocusRef={mobileTrigger} avoidKeyboard contentPadding="none" panelClassName="week-tools-sheet"
      headerActions={tool && (
        <IconButton ref={backButton} aria-label={t(copy.backToPlanTools)} surface="ghost" size="lg" onClick={() => {
          setTool(undefined);
          requestAnimationFrame(() => sheetTitle.current?.focus());
        }}>
          <Back aria-hidden="true" />
        </IconButton>
      )}>
      <div className="week-tools-sheet-body">{content}</div>
    </BottomSheet>
  </> : <>
    <div ref={desktopTrigger}>
      <Menu>
        <MenuTrigger data-testid={selectors.weekActions.tools} className="week-tools-trigger" aria-label={label} title={title}>{glyph}</MenuTrigger>
        <MenuContent>
          {rows.map(({ label: text, icon: Icon, testId, action, disabled, opensDialog }) => <MenuItem key={text} data-testid={testId} disabled={disabled} onSelect={() => {
            action();
            if (opensDialog) setOpen(true);
          }}><Icon aria-hidden="true" /><span data-testid={testId}>{text}</span></MenuItem>)}
        </MenuContent>
      </Menu>
    </div>
    <ResponsiveDialog open={open} onClose={close} title={activeTitle} closeLabel={t(strings.cook.close)} contentPadding="comfortable" size="sm">
      {content}
    </ResponsiveDialog>
  </>;
}
