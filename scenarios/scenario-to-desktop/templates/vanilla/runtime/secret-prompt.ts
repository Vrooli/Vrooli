import { BrowserWindow, ipcMain, type IpcMainEvent } from "electron";
import type { RuntimeSecret } from "./types";

function escapeHTML(input: string): string {
    return input.replace(/[&<>"']/g, char => {
        const map: Record<string, string> = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
        return map[char] || char;
    });
}

export async function promptForRuntimeSecret(
    secret: RuntimeSecret,
    appDisplayName: string,
    parent: BrowserWindow | null,
): Promise<string | null> {
    const channel = `secret-submit-${Date.now()}-${Math.random().toString(16).slice(2)}`;
    const modal = new BrowserWindow({
        modal: true, width: 460, height: 320, resizable: false, minimizable: false, maximizable: false,
        title: `Configure ${appDisplayName}`,
        webPreferences: { nodeIntegration: true, contextIsolation: false },
        show: false,
        ...(parent && { parent }),
    });
    const label = escapeHTML(secret.prompt?.label || secret.id);
    const description = escapeHTML(secret.prompt?.description || secret.description || "Enter a value for this secret.");
    const body = `<!doctype html><html><body style="font-family:sans-serif;padding:16px;background:#0f172a;color:#e2e8f0;"><h2 style="margin-top:0;">${label}</h2><p style="margin-bottom:12px;">${description}</p><form id="secret-form" style="display:flex;flex-direction:column;gap:12px;"><input id="secret-value" type="password" placeholder="Value" autofocus style="padding:10px 12px;border-radius:8px;border:1px solid #334155;background:#1e293b;color:#e2e8f0;"><div style="display:flex;justify-content:flex-end;gap:8px;"><button type="button" id="cancel" style="padding:8px 12px;border-radius:6px;border:1px solid #334155;background:#0f172a;color:#e2e8f0;">Cancel</button><button type="submit" style="padding:8px 12px;border-radius:6px;border:none;background:#10b981;color:#0f172a;font-weight:600;">Save</button></div></form><script>const{ipcRenderer}=require('electron');const form=document.getElementById('secret-form');const input=document.getElementById('secret-value');form.addEventListener('submit',e=>{e.preventDefault();ipcRenderer.send('${channel}',input.value);});document.getElementById('cancel').addEventListener('click',()=>{ipcRenderer.send('${channel}',null);});</script></body></html>`;
    return new Promise<string | null>((resolve, reject) => {
        const finish = (value: string | null) => {
            cleanup();
            resolve(value);
        };
        const onClosed = () => finish(null);
        const onSubmit = (event: IpcMainEvent, value: unknown) => {
            if (event.sender === modal.webContents && (value === null || typeof value === "string")) {
                finish(value);
            }
        };
        const cleanup = () => {
            ipcMain.removeListener(channel, onSubmit);
            modal.removeListener("closed", onClosed);
            if (!modal.isDestroyed()) modal.close();
        };

        modal.once("ready-to-show", () => modal.show());
        modal.once("closed", onClosed);
        ipcMain.on(channel, onSubmit);
        modal.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(body)}`).catch(error => {
            cleanup();
            reject(error);
        });
    });
}
