/** Native modal dialogs keep keyboard focus inside until dismissed. */
export function openModalDialog(element: HTMLDialogElement | null) {
  if (!element || element.open) return;
  if (typeof element.showModal === "function") element.showModal();
  else element.setAttribute("open", "");
}
