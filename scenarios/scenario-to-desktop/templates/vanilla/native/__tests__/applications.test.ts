import { afterEach, expect, it, vi } from 'vitest';
import { existsSync } from 'node:fs';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { EventEmitter } from 'node:events';
import { launchApplication } from '../applications';

const mocks = vi.hoisted(() => ({
    spawn: vi.fn(),
    execFile: vi.fn(),
    readdir: vi.fn(),
}));
vi.mock('node:child_process', async importOriginal => ({
    ...await importOriginal<typeof import('node:child_process')>(),
    spawn: mocks.spawn, execFile: mocks.execFile,
}));
vi.mock('node:fs/promises', async importOriginal => ({
    ...await importOriginal<typeof import('node:fs/promises')>(),
    readdir: mocks.readdir,
}));

let root: string | undefined;
afterEach(async () => {
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
    vi.resetAllMocks();
    if (root) await rm(root, { recursive: true, force: true });
    root = undefined;
});

it.each(['../app', 'app;exit', 'app.exe', 'app --flag', '', 'APP'])('rejects %s', async name => {
    expect(await launchApplication(name)).toBe('missing');
    expect(mocks.spawn).not.toHaveBeenCalled();
});

it.runIf(process.platform === 'linux' && existsSync('/usr/bin/gio'))('uses only a unique visible desktop entry and respects ID overrides', async () => {
    root = await mkdtemp(join(tmpdir(), 'apps-'));
    const user = join(root, 'applications');
    const system = join(root, 'system', 'applications');
    await mkdir(user);
    await mkdir(system, {recursive:true});
    vi.stubEnv('XDG_DATA_HOME', root);
    vi.stubEnv('XDG_DATA_DIRS', join(root, 'system'));
    mocks.readdir.mockImplementation((await vi.importActual<typeof import('node:fs/promises')>('node:fs/promises')).readdir);
    const marker = join(root, 'marker');
    const entry = '[Desktop Entry]\nType=Application\nName=Ｔest_App\nExec=/usr/bin/touch ' + marker + '\n';
    await writeFile(join(system, 'a.desktop'), entry);
    await writeFile(join(user, 'a.desktop'), entry + 'Hidden=true\n');
    await writeFile(join(user, 'b.desktop'), entry + 'Terminal=true\n');
    expect(await launchApplication('testapp')).toBe('missing');
    await writeFile(join(user, 'c.desktop'), entry);
    await writeFile(join(user, 'd.desktop'), entry);
    expect(await launchApplication('testapp')).toBe('ambiguous');
    expect(mocks.spawn).not.toHaveBeenCalled();
    await rm(join(user, 'd.desktop'));
    mocks.spawn.mockImplementation((await vi.importActual<typeof import('node:child_process')>('node:child_process')).spawn);
    expect(await launchApplication('testapp')).toBe('accepted');
    await vi.waitFor(() => expect(existsSync(marker)).toBe(true));
    expect(mocks.spawn).toHaveBeenCalledTimes(1);
});

function simulate(platform: NodeJS.Platform, code: number) {
    vi.spyOn(process, 'platform', 'get').mockReturnValue(platform);
    mocks.spawn.mockImplementation(() => {
        const child = new EventEmitter();
        queueMicrotask(() => child.emit('exit', code));
        return child;
    });
}

it('passes a macOS bundle as one argument and never retries after failure', async () => {
    simulate('darwin', 1);
    mocks.readdir.mockResolvedValue([]).mockResolvedValueOnce([{name:'My App.app', isDirectory:()=>true}]);
    expect(await launchApplication('myapp')).toBe('uncertain');
    expect(mocks.spawn).toHaveBeenCalledTimes(1);
    expect(mocks.spawn).toHaveBeenCalledWith('/usr/bin/open', ['/Applications/My App.app'], expect.anything());
});

it('uses only Start Apps identifiers on Windows', async () => {
    simulate('win32', 0);
    vi.stubEnv('SystemRoot', 'C:\\Windows');
    mocks.execFile.mockImplementation((_file, _args, _opts, done) => done(null, {stdout: JSON.stringify([
        {Name:'My App', AppID:'Package_123!App'}, {Name:'Bad', AppID:'C:\\file.cmd'},
    ])}));
    expect(await launchApplication('bad')).toBe('missing');
    expect(await launchApplication('myapp')).toBe('accepted');
    expect(mocks.spawn).toHaveBeenCalledTimes(1);
    expect(mocks.spawn).toHaveBeenCalledWith('C:\\Windows\\explorer.exe', ['shell:AppsFolder\\Package_123!App'], expect.anything());
});
