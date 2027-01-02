import { recoveryFor, type SaveStatus } from "./saveQueue";

/** Keep the recovery controls independent of transient action toasts. */
export function saveNotice(root: HTMLElement) {
  let dismiss: ReturnType<typeof setTimeout> | undefined;
  return (status: SaveStatus) => {
    clearTimeout(dismiss);
    root.dataset.state = status.state;
    root.hidden = status.state === "idle";
    root.replaceChildren();
    if (root.hidden) return;
    const message = document.createElement("span");
    root.append(message);
    if (status.state === "blocked") {
      message.setAttribute("role", "alert");
      const { error } = status;
      const recovery = recoveryFor(error);
      const uncertain = recovery === "unconfirmed";
      message.textContent =
        (uncertain ? "Save unconfirmed. " : "Changes unsaved. ") +
        error.message;
      if (recovery !== "retry") {
        const link = document.createElement("a");
        link.className = "btn";
        link.href = location.href;
        link.target = "_blank";
        link.rel = "noopener";
        link.textContent = "Open saved copy";
        root.append(link);
      } else {
        root.append(action("Retry save", "retrySave"));
      }
      root.append(action("Download edits", "downloadEdits"));
      return;
    }
    message.setAttribute("role", "status");
    message.textContent = status.state === "saving" ? "Saving…" : "Saved";
    if (status.state === "saved") {
      dismiss = setTimeout(() => {
        root.hidden = true;
      }, 2000);
    }
  };
}

function action(label: string, name: string) {
  const button = document.createElement("button");
  button.className = "btn";
  button.dataset.a = name;
  button.textContent = label;
  return button;
}
