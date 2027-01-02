import { useLocation } from "react-router-dom";
import { useGo } from "../app/navigation";
import { Pressable } from "@vrooli/react-component-library/Pressable/1";
import { type ButtonHTMLAttributes, type ReactNode, useEffect, useId, useRef } from "react";
import { ArrowLeft, Clock3, SlidersHorizontal, X } from "lucide-react";
import { useWorkspace } from "./workspace";
import { explainError } from "./problems";
import { useWords } from "./words";

type IconProps = ButtonHTMLAttributes<HTMLButtonElement> & { label: string };
export function IconButton({ label, children, className = "", ...props }: IconProps) {
  return (
    <Pressable
      type="button"
      size="icon"
      tone="ghost"
      title={label}
      aria-label={label}
      className={"ico " + className}
      {...props}
      style={{
        color: "var(--icon-ink, inherit)",
        width: 44,
        height: 44,
        padding: 0,
        borderRadius: "50%",
        ...props.style,
      }}
    >
      {children}
    </Pressable>
  );
}

export function Header({ title, children, back }: { title: string; children?: ReactNode; back?: string }) {
  const { pathname } = useLocation();
  const navigate = useGo();
  const { phone, guest } = useWorkspace();
  const w = useWords();
  return (
    <header className="lbar">
      {back && (
        <IconButton label={w("Back")} onClick={() => navigate(back)}>
          <ArrowLeft size={20} />
        </IconButton>
      )}
      <h1>{title}</h1>
      <span className="gap" />
      {children}
      {phone && !guest && !back && (
        <>
          {pathname !== "/activity" && (
            <IconButton label={w("Activity")} onClick={() => navigate("/activity")}>
              <Clock3 size={20} />
            </IconButton>
          )}
          {pathname !== "/settings" && (
            <IconButton label={w("Settings")} onClick={() => navigate("/settings")}>
              <SlidersHorizontal size={20} />
            </IconButton>
          )}
        </>
      )}
    </header>
  );
}

// A native modal makes the rest of the application inert, including keyboard
// navigation. Retain the opener because a routed action can outlive its sheet.
export function Sheet({
  title,
  children,
  onClose,
  wide,
  icon,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  wide?: boolean;
  icon?: ReactNode;
}) {
  const id = useId();
  const w = useWords();
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = ref.current;
    const opener = document.activeElement;
    dialog?.showModal();
    return () => {
      dialog?.close();
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus({ preventScroll: true });
    };
  }, []);
  return (
    <dialog
      aria-labelledby={id}
      ref={ref}
      className={"tz-sheet" + (wide ? " tz-wide" : "")}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onPointerDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <section>
        <header>
          {icon}
          <h2 id={id}>{title}</h2>
          <IconButton label={w("Close")} onClick={onClose}>
            <X size={20} />
          </IconButton>
        </header>
        {children}
      </section>
    </dialog>
  );
}

export function Problem({ error, retry }: { error: unknown; retry?: () => void }) {
  const w = useWords();
  return (
    <section role="alert" className="tz-empty">
      <h2>{w(explainError(error).title)}</h2>
      <p>{w(explainError(error).message)}</p>
      {retry && (
        <button type="button" className="solid" onClick={retry}>
          {w("Try again")}
        </button>
      )}
    </section>
  );
}
