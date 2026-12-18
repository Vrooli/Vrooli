import { Menu, type BrowserWindow, type MenuItemConstructorOptions } from "electron";

// Leave editing and clipboard operations with Chromium. In particular the
// main process never needs the selected text, field value or clipboard.
export function installEditingMenu(window: BrowserWindow): void {
    window.webContents.on("context-menu", (event, { isEditable, editFlags }) => {
        if (event.defaultPrevented || window.isDestroyed()) return;
        const items: MenuItemConstructorOptions[] = [];
        if (isEditable) {
            items.push(
                { role: "undo", enabled: editFlags.canUndo },
                { role: "redo", enabled: editFlags.canRedo },
                { type: "separator" },
                { role: "cut", enabled: editFlags.canCut },
            );
        }
        items.push({ role: "copy", enabled: editFlags.canCopy });
        if (isEditable) items.push({ role: "paste", enabled: editFlags.canPaste });
        items.push({ role: "selectAll", enabled: editFlags.canSelectAll });
        Menu.buildFromTemplate(items).popup({ window });
    });
}
