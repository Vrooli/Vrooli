import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useId, useRef, useEffect, type ReactNode } from "react";
import {
  Monitor,
  Smartphone,
  Tablet,
  Laptop,
  LockKeyhole,
  History,
  ShieldCheck,
  ArrowRight,
  ArrowLeft,
  Download,
  Check,
  CircleHelp,
  ChevronRight,
  ChevronDown,
  Cable,
  Globe,
  RotateCcw,
  Settings,
  Menu,
  X,
  Plus,
  Wifi,
  Cloud,
  MousePointerClick,
  Mail,
  KeyRound,
  Clock,
  Power,
  CircleAlert,
  LayoutGrid,
  Terminal,
  SquareTerminal,
  NotebookPen,
  Network,
  Shield,
  Ban,
  Unplug,
  Activity,
  Radio,
  PanelsTopLeft,
  Settings2,
  Notebook,
  Folder,
  Image,
  Ellipsis,
  QrCode,
  Sparkles,
  type LucideIcon,
} from "lucide-react";
import scene from "./scene.svg";

const glyphs = new Map<string, LucideIcon>([
  ["monitor", Monitor],
  ["smartphone", Smartphone],
  ["tablet", Tablet],
  ["laptop", Laptop],
  ["lock-keyhole", LockKeyhole],
  ["history", History],
  ["shield-check", ShieldCheck],
  ["arrow-right", ArrowRight],
  ["arrow-left", ArrowLeft],
  ["download", Download],
  ["check", Check],
  ["circle-help", CircleHelp],
  ["chevron-right", ChevronRight],
  ["chevron-down", ChevronDown],
  ["cable", Cable],
  ["globe", Globe],
  ["rotate-ccw", RotateCcw],
  ["settings", Settings],
  ["menu", Menu],
  ["x", X],
  ["plus", Plus],
  ["wifi", Wifi],
  ["cloud", Cloud],
  ["mouse-pointer-click", MousePointerClick],
  ["mail", Mail],
  ["key-round", KeyRound],
  ["clock", Clock],
  ["power", Power],
  ["circle-alert", CircleAlert],
  ["layout-grid", LayoutGrid],
  ["terminal", Terminal],
  ["square-terminal", SquareTerminal],
  ["notebook-pen", NotebookPen],
  ["network", Network],
  ["shield", Shield],
  ["ban", Ban],
  ["unplug", Unplug],
  ["activity", Activity],
  ["radio", Radio],
  ["panels-top-left", PanelsTopLeft],
  ["settings-2", Settings2],
  ["notebook", Notebook],
  ["folder", Folder],
  ["image", Image],
  ["ellipsis", Ellipsis],
  ["qr-code", QrCode],
  ["sparkles", Sparkles],
]);
export function Icon({ name }: { name: string }) {
  const Glyph = glyphs.get(name) ?? Monitor;
  return <Glyph className="i" aria-hidden strokeWidth={1.85} />;
}
export function Square({
  name,
  className = "",
}: {
  name: string;
  className?: string;
}) {
  return (
    <span className={"sq " + className}>
      <Icon name={name} />
    </span>
  );
}
export function Label({
  title,
  detail,
}: {
  title: ReactNode;
  detail?: ReactNode;
}) {
  return (
    <div className="fill">
      <h3>{title}</h3>
      {detail && <small>{detail}</small>}
    </div>
  );
}
export function Vista({ on }: { on: boolean }) {
  return (
    <div className="vista" aria-hidden>
      <svg
        className={"scene scenery " + (on ? "" : "idle")}
        viewBox="0 0 1000 240"
        preserveAspectRatio="none"
      >
        <image
          width="1000"
          height="240"
          href={scene}
          preserveAspectRatio="none"
        />
        <path
          className="flow"
          strokeDasharray="7 10"
          strokeLinecap="round"
          d="M200 120Q500 -62 800 120"
          stroke="currentColor"
          strokeWidth="3"
          fill="none"
        />
      </svg>
      <div className="node">
        <Icon name="monitor" />
      </div>
      <div className={"node " + (on ? "" : "off")}>
        <Icon name="smartphone" />
      </div>
    </div>
  );
}
export function Dialog({
  title,
  detail,
  children,
  back,
  close,
}: {
  title: string;
  detail?: ReactNode;
  children: ReactNode;
  back?: () => void;
  close: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    const el = dialog.current;
    if (!el || typeof el.showModal !== "function") return;
    el.showModal();
    return () => el.close();
  }, []);
  useEffect(() => {
    heading.current?.focus();
    if (dialog.current) dialog.current.scrollTop = 0;
  }, [title]);
  return (
    <dialog
      ref={dialog}
      aria-labelledby={id}
      onCancel={(event) => {
        event.preventDefault();
        close();
      }}
    >
      <div className="row spread" style={{ marginBottom: 6 }}>
        {back ? (
          <button
            type="button"
            aria-label={t(strings.remote.back)}
            className="ico flat"
            onClick={back}
          >
            <Icon name="arrow-left" />
          </button>
        ) : (
          <span />
        )}
        <button
          type="button"
          aria-label={t(strings.remote.close)}
          className="ico flat"
          onClick={close}
        >
          <Icon name="x" />
        </button>
      </div>
      <h2 ref={heading} tabIndex={-1} id={id}>
        {title}
      </h2>
      {detail && <p>{detail}</p>}
      <div className="stack">{children}</div>
    </dialog>
  );
}
