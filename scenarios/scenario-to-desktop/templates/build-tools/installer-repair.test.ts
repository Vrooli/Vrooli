import * as fs from 'fs-extra';
import * as os from 'os';
import * as path from 'path';
import { createHash } from 'crypto';

const repair = require('../vanilla/scripts/installer-repair.cjs');

const sha = (char: string) => char.repeat(64);

function fixture() {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'installer-repair-')));
  const project = path.join(root, 'project');
  const resources = path.join(project, 'assets');
  const appOut = path.join(root, 'app-tree', 'win-unpacked');
  const reviewed = path.join(root, 'reviewed');
  fs.mkdirSync(resources, { recursive: true });
  fs.mkdirSync(appOut, { recursive: true });
  fs.mkdirSync(reviewed, { recursive: true });
  return { root, project, resources, appOut, reviewed };
}

type Fixture = ReturnType<typeof fixture>;

function makePackager(fx: Fixture, overrides: Record<string, any> = {}) {
  return {
    projectDir: fx.project,
    appInfo: {
      id: 'com.example.app',
      productFilename: 'Example App',
      version: '1.2.4',
      ...(overrides.appInfo || {}),
    },
    info: {
      projectDir: fx.project,
      buildResourcesDir: fx.resources,
      ...(overrides.info || {}),
    },
  };
}

function makeRecord(overrides: Record<string, any> = {}) {
  return {
    schema: 'desktop-installer-repair/v1',
    appId: 'com.example.app',
    productFilename: 'Example App',
    version: '1.2.3',
    fileListSha256: sha('a'),
    removalSha256: sha('b'),
    iconSha256: sha('c'),
    iconBytes: 4096,
    ...overrides,
  };
}

function writeRecord(fx: Fixture, record: Record<string, any> | string, digest?: string) {
  const file = path.join(fx.reviewed, 'record-' + Math.random().toString(16).slice(2) + '.json');
  const bytes = Buffer.from(typeof record === 'string' ? record : JSON.stringify(record), 'utf8');
  fs.writeFileSync(file, bytes);
  const hash = createHash('sha256').update(bytes).digest('hex');
  return {
    file,
    env: {
      VROOLI_DESKTOP_REPAIR_RECORD: file,
      VROOLI_DESKTOP_REPAIR_SHA256: digest === undefined ? 'sha256:' + hash : digest,
    },
  };
}

describe('optional installer repair record', () => {
  it('compares Windows file attributes numerically in each installer guard', () => {
    // GetFileAttributesW returns decimal strings. NSIS string comparison rejects
    // a real directory ("16") when the expected mask is spelled 0x10.
    const scripts = path.resolve(__dirname, '../vanilla/scripts');
    for (const name of ['setup-scope.nsh', 'setup-repair.nsh', 'setup-inventory.nsh']) {
      const guards = fs.readFileSync(path.join(scripts, name), 'utf8');
      expect(guards).not.toMatch(/(?:==|!=)\s+0x[\da-f]+\b/i);
    }
  });

  const fixtures: string[] = [];
  afterEach(() => {
    for (const root of fixtures.splice(0)) fs.rmSync(root, { recursive: true, force: true });
  });
  const setup = () => {
    const fx = fixture();
    fixtures.push(fx.root);
    return fx;
  };

  it('writes only the anchored NSIS data defines and leaves no delivery in the app tree', async () => {
    const fx = setup();
    const { env } = writeRecord(fx, makeRecord());
    const target = await repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut, env,
    });
    expect(target).toBe(path.join(fx.resources, 'installerRepair.nsh'));
    expect(fs.readFileSync(target, 'utf8')).toBe([
      '!define RepairVersion "1.2.3"',
      '!define RepairFileList "' + sha('a') + '"',
      '!define RepairRemoval "' + sha('b') + '"',
      '!define RepairIcon "' + sha('c') + '"',
      '!define RepairIconBytes 4096',
      '',
    ].join('\n'));
    expect(fs.readdirSync(fx.resources)).toEqual(['installerRepair.nsh']);
    expect(fs.readdirSync(fx.appOut)).toEqual([]);
    const template = fs.readFileSync(path.join(__dirname, '../vanilla/package.json.template'), 'utf8');
    expect(template).toContain('"!assets/installerRepair.nsh"');
    const afterSign = fs.readFileSync(path.join(__dirname, '../vanilla/scripts/after-sign.cjs'), 'utf8');
    expect(afterSign).toContain('prepareInstallerRepair');
  });

  it.each([
    { appId: 'com.other.app' },
    { productFilename: 'Other App' },
  ])('refuses records whose identity differs: %o', async (change) => {
    const fx = setup();
    const { env } = writeRecord(fx, makeRecord(change));
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut, env,
    })).rejects.toThrow(/identity/);
    expect(fs.existsSync(path.join(fx.resources, 'installerRepair.nsh'))).toBe(false);
  });

  it.each([
    ['same version', '1.2.4', '1.2.4'],
    ['newer version', '1.2.5', '1.2.4'],
  ])('refuses %s', async (_label, previous, current) => {
    const fx = setup();
    const { env } = writeRecord(fx, makeRecord({ version: previous }));
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx, { appInfo: { version: current } }), appOutDir: fx.appOut, env,
    })).rejects.toThrow(/precede/);
  });

  it('accepts a strict semantic prerelease as an earlier version', async () => {
    const fx = setup();
    const { env } = writeRecord(fx, makeRecord({ version: '1.2.3-rc.1+build.5' }));
    await repair.prepareInstallerRepair({
      packager: makePackager(fx, { appInfo: { version: '1.2.3' } }), appOutDir: fx.appOut, env,
    });
    expect(fs.readFileSync(path.join(fx.resources, 'installerRepair.nsh'), 'utf8'))
      .toContain('!define RepairVersion "1.2.3-rc.1+build.5"');
  });

  it('binds the exact record bytes and accepts canonical or bare env digest', async () => {
    const fx = setup();
    const { file } = writeRecord(fx, makeRecord());
    const bytes = fs.readFileSync(file);
    const hash = createHash('sha256').update(bytes).digest('hex');
    for (const digest of ['sha256:' + hash, hash]) {
      const env = {
        VROOLI_DESKTOP_REPAIR_RECORD: file,
        VROOLI_DESKTOP_REPAIR_SHA256: digest,
      };
      await expect(repair.prepareInstallerRepair({
        packager: makePackager(fx), appOutDir: fx.appOut, env,
      })).resolves.toContain('installerRepair.nsh');
    }
    fs.writeFileSync(file, JSON.stringify(makeRecord({ version: '1.2.2' })));
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut,
      env: { VROOLI_DESKTOP_REPAIR_RECORD: file, VROOLI_DESKTOP_REPAIR_SHA256: 'sha256:' + hash },
    })).rejects.toThrow(/digest/);
  });

  it('requires both environment variables together', async () => {
    const fx = setup();
    const { file, env } = writeRecord(fx, makeRecord());
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut,
      env: { VROOLI_DESKTOP_REPAIR_RECORD: file },
    })).rejects.toThrow(/both repair environment variables/);
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut,
      env: { VROOLI_DESKTOP_REPAIR_SHA256: env.VROOLI_DESKTOP_REPAIR_SHA256 },
    })).rejects.toThrow(/both repair environment variables/);
  });

  it.each([
    ['unknown field', JSON.stringify({ ...makeRecord(), extra: 'value' }), /exact schema/],
    ['missing field', JSON.stringify((() => { const r: Record<string, any> = { ...makeRecord() }; delete r.schema; return r; })()), /exact schema/],
    ['duplicate field', '{"schema":"desktop-installer-repair/v1",' + JSON.stringify(makeRecord()).slice(1), /duplicate/],
    ['wrong schema', JSON.stringify(makeRecord({ schema: 'desktop-installer-repair/v2' })), /schema/],
    ['trailing data', JSON.stringify(makeRecord()) + 'true', /trailing/],
    ['nested value', JSON.stringify({ ...makeRecord(), appId: { value: 'com.example.app' } }), /unsupported/],
    ['fractional bytes', JSON.stringify(makeRecord({ iconBytes: 1.5 })), /canonical/],
    ['oversized icon', JSON.stringify(makeRecord({ iconBytes: 8 * 1024 * 1024 + 1 })), /bounded/],
    ['zero bytes', JSON.stringify(makeRecord({ iconBytes: 0 })), /canonical/],
    ['non-canonical digest', JSON.stringify(makeRecord({ iconSha256: 'sha256:' + 'c'.repeat(64) })), /canonical sha256/],
    ['uppercase digest', JSON.stringify(makeRecord({ removalSha256: 'B'.repeat(64) })), /canonical sha256/],
    ['oversized record', JSON.stringify(makeRecord()) + ' '.repeat(repair.MAX_RECORD_BYTES), /size/],
    ['byte order mark', '\uFEFF' + JSON.stringify(makeRecord()), /byte order mark/],
    ['version injection', JSON.stringify(makeRecord({ version: '1.2.3"\n!include "evil.nsh' })), /single-line|semantic/],
    ['path in filename', JSON.stringify(makeRecord({ productFilename: '../Example App' })), /filename/],
  ])('refuses %s', async (_label, raw, message) => {
    const fx = setup();
    const { env } = writeRecord(fx, raw);
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut, env,
    })).rejects.toThrow(message);
  });

  it('removes a stale generated repair file when no request is present', async () => {
    const fx = setup();
    const target = path.join(fx.resources, 'installerRepair.nsh');
    const { env } = writeRecord(fx, makeRecord());
    const packager = makePackager(fx);
    await repair.prepareInstallerRepair({ packager, appOutDir: fx.appOut, env });
    expect(fs.existsSync(target)).toBe(true);
    await expect(repair.prepareInstallerRepair({
      packager, appOutDir: fx.appOut, env: {},
    })).resolves.toBeNull();
    expect(fs.existsSync(target)).toBe(false);
    await expect(repair.prepareInstallerRepair({
      packager, appOutDir: fx.appOut, env: {},
    })).resolves.toBeNull();
  });

  it('replaces a generated repair file with changed approved parameters', async () => {
    const fx = setup();
    const target = path.join(fx.resources, 'installerRepair.nsh');
    const packager = makePackager(fx);
    const first = writeRecord(fx, makeRecord());
    await repair.prepareInstallerRepair({ packager, appOutDir: fx.appOut, env: first.env });
    const second = writeRecord(fx, makeRecord({ version: '1.2.2', iconBytes: 8192 }));
    await repair.prepareInstallerRepair({ packager, appOutDir: fx.appOut, env: second.env });
    expect(fs.readFileSync(target, 'utf8')).toContain('!define RepairVersion "1.2.2"');
    expect(fs.readFileSync(target, 'utf8')).toContain('!define RepairIconBytes 8192');
  });

  it('refuses symlinked record files and output paths without touching their targets', async () => {
    const fx = setup();
    const { file, env } = writeRecord(fx, makeRecord());
    const linkedRecord = path.join(fx.reviewed, 'linked.json');
    fs.symlinkSync(file, linkedRecord);
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut,
      env: { ...env, VROOLI_DESKTOP_REPAIR_RECORD: linkedRecord },
    })).rejects.toThrow(/symbolic link/);

    const victim = path.join(fx.root, 'victim.txt');
    fs.writeFileSync(victim, 'keep');
    fs.symlinkSync(victim, path.join(fx.resources, 'installerRepair.nsh'));
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut, env: {},
    })).rejects.toThrow(/unsafe/);
    expect(fs.readFileSync(victim, 'utf8')).toBe('keep');

    const otherAssets = path.join(fx.root, 'other-assets');
    fs.mkdirSync(otherAssets);
    const linkedAssets = path.join(fx.project, 'linked-assets');
    fs.symlinkSync(otherAssets, linkedAssets);
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx, { info: { buildResourcesDir: linkedAssets } }),
      appOutDir: fx.appOut, env: {},
    })).rejects.toThrow(/unsafe/);
    expect(fs.readdirSync(otherAssets)).toEqual([]);
  });

  it.each([
    ['relative path', (fx: Fixture, file: string) => path.relative(fx.root, file), /absolute normalized/],
    ['unnormalized path', (fx: Fixture, file: string) => fx.project + '/../reviewed/' + path.basename(file), /absolute normalized/],
    ['inside project', (fx: Fixture, file: string) => {
      const inside = path.join(fx.project, 'record.json');
      fs.copyFileSync(file, inside);
      return inside;
    }, /outside the generated project/],
    ['inside app tree', (fx: Fixture, file: string) => {
      const inside = path.join(fx.appOut, 'record.json');
      fs.copyFileSync(file, inside);
      return inside;
    }, /outside the application tree/],
  ])('refuses a record anchored at an unsafe path: %s', async (_label, locate, message) => {
    const fx = setup();
    const { file, env } = writeRecord(fx, makeRecord());
    const selected = locate(fx, file);
    await expect(repair.prepareInstallerRepair({
      packager: makePackager(fx), appOutDir: fx.appOut,
      env: { ...env, VROOLI_DESKTOP_REPAIR_RECORD: selected },
    })).rejects.toThrow(message);
  });

  it('rejects a repair request on a non-assisted build instead of silently ignoring it', async () => {
    const fx = setup();
    const { env } = writeRecord(fx, makeRecord());
    const afterSign = require('../vanilla/scripts/after-sign.cjs').default;
    const previous = {
      record: process.env.VROOLI_DESKTOP_REPAIR_RECORD,
      digest: process.env.VROOLI_DESKTOP_REPAIR_SHA256,
    };
    process.env.VROOLI_DESKTOP_REPAIR_RECORD = env.VROOLI_DESKTOP_REPAIR_RECORD;
    process.env.VROOLI_DESKTOP_REPAIR_SHA256 = env.VROOLI_DESKTOP_REPAIR_SHA256;
    try {
      const packager = makePackager(fx);
      await expect(afterSign({
        electronPlatformName: 'darwin', targets: [], packager, appOutDir: fx.appOut,
      })).rejects.toThrow(/assisted Windows NSIS/);
      await expect(afterSign({
        electronPlatformName: 'win32',
        targets: [{ name: 'nsis', options: { packElevateHelper: false } }],
        packager: { ...packager, config: { nsis: { oneClick: true } } },
        appOutDir: fx.appOut,
      })).rejects.toThrow(/assisted Windows NSIS/);
    } finally {
      for (const [key, value] of [
        ['VROOLI_DESKTOP_REPAIR_RECORD', previous.record],
        ['VROOLI_DESKTOP_REPAIR_SHA256', previous.digest],
      ] as const) {
        if (value === undefined) delete process.env[key];
        else process.env[key] = value;
      }
    }
  });
});
