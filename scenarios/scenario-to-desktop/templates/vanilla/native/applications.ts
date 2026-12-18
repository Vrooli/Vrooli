import { execFile, spawn } from 'node:child_process';
import { readdir, readFile, stat } from 'node:fs/promises';
import { homedir } from 'node:os';
import { isAbsolute, join, win32 } from 'node:path';
import { promisify } from 'node:util';

type Result = 'accepted' | 'missing' | 'ambiguous' | 'unavailable' | 'uncertain';
type App = { name: string; id: string };

function key(name: string): string {
    return name.normalize('NFKC').toLowerCase().replace(/[\s_-]+/gu, '');
}

async function entries(directory: string) {
    try {
        return await readdir(directory, { withFileTypes: true });
    } catch (error) {
        if ((error as NodeJS.ErrnoException).code === 'ENOENT') return [];
        throw error;
    }
}

async function linuxApps(): Promise<App[]> {
    const roots = [
        process.env.XDG_DATA_HOME || join(homedir(), '.local/share'),
        ...(process.env.XDG_DATA_DIRS || '/usr/local/share:/usr/share').split(':'),
    ];
    // A higher-priority desktop ID shadows lower copies even when hidden.
    const files = new Map<string, string>();
    for (const root of roots.filter(isAbsolute)) {
        const directory = join(root, 'applications');
        for (const entry of await entries(directory)) {
            if (entry.name.endsWith('.desktop') && !files.has(entry.name)
                && (entry.isFile() || entry.isSymbolicLink())) {
                files.set(entry.name, join(directory, entry.name));
            }
        }
    }
    const apps: App[] = [];
    await Promise.all(Array.from(files.values(), async id => {
        let data: string;
        try {
            const info = await stat(id);
            if (!info.isFile() || info.size > 1024 * 1024) return;
            data = await readFile(id, 'utf8');
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === 'ENOENT') return;
            throw error;
        }
        const section = data.split(/^\[Desktop Entry\]\s*$/m)[1]?.split(/^\[/m)[0];
        if (!section || !/^Type=Application$/m.test(section)
            || /^(Hidden|NoDisplay|Terminal)=true$/mi.test(section)
            || !/^(Exec=.+|DBusActivatable=true)$/m.test(section)) return;
        const name = /^Name=(.+)$/m.exec(section)?.[1];
        if (name) apps.push({ name, id });
    }));
    return apps;
}

async function macApps(): Promise<App[]> {
    const apps: App[] = [];
    for (const root of ['/Applications', '/System/Applications', join(homedir(), 'Applications')]) {
        for (const directory of [root, join(root, 'Utilities')]) {
            for (const entry of await entries(directory)) {
                if (entry.isDirectory() && entry.name.endsWith('.app')) {
                    apps.push({ name: entry.name.slice(0, -4), id: join(directory, entry.name) });
                }
            }
        }
    }
    return apps;
}

async function windowsApps(system: string): Promise<App[]> {
    const { stdout } = await promisify(execFile)(
        win32.join(system, 'System32/WindowsPowerShell/v1.0/powershell.exe'),
        ['-NoProfile', '-NonInteractive', '-Command',
            "[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ErrorActionPreference='Stop'; ConvertTo-Json -Compress -InputObject @(Get-StartApps | Select-Object Name,AppID)"],
        { timeout: 5000, windowsHide: true },
    );
    const records: unknown = JSON.parse(stdout.replace(/^\uFEFF/, ''));
    if (!Array.isArray(records)) throw new Error('Invalid Start Apps catalog');
    return records.flatMap((record: unknown) => {
        if (!record || typeof record !== 'object' || !('Name' in record) || !('AppID' in record)
            || typeof record.Name !== 'string' || typeof record.AppID !== 'string'
            || !/^[\w.!{}-]+$/.test(record.AppID)) return [];
        return [{ name: record.Name, id: record.AppID }];
    });
}

// Ignore inherited streams so a GUI process cannot hold the launch receipt open.
function dispatch(program: string, args: string[]): Promise<Result> {
    return new Promise(resolve => {
        const child = spawn(program, args, { stdio: 'ignore', windowsHide: true });
        const timer = setTimeout(() => {
            child.unref();
            resolve('uncertain');
        }, 5000);
        child.once('error', () => {
            clearTimeout(timer);
            resolve('unavailable');
        });
        child.once('exit', code => {
            clearTimeout(timer);
            resolve(code === 0 ? 'accepted' : 'uncertain');
        });
    });
}

export async function launchApplication(name: string): Promise<Result> {
    if (!/^[\p{L}\p{N}]+$/u.test(name) || key(name) !== name) return 'missing';
    const system = process.env.SystemRoot;
    try {
        let apps: App[];
        if (process.platform === 'linux') apps = await linuxApps();
        else if (process.platform === 'darwin') apps = await macApps();
        else if (process.platform === 'win32' && system && win32.isAbsolute(system)) apps = await windowsApps(system);
        else return 'unavailable';

        const ids = new Set(apps.filter(app => key(app.name) === name).map(app => app.id));
        if (!ids.size) return 'missing';
        if (ids.size > 1) return 'ambiguous';
        const [id] = ids;
        if (!id) return 'unavailable';
        if (process.platform === 'linux') return await dispatch('/usr/bin/gio', ['launch', id]);
        if (process.platform === 'darwin') return await dispatch('/usr/bin/open', [id]);
        if (system) return await dispatch(win32.join(system, 'explorer.exe'), ['shell:AppsFolder\\' + id]);
        return 'unavailable';
    } catch {
        return 'unavailable';
    }
}
