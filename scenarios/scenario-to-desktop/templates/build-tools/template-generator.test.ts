/**
 * Tests for DesktopTemplateGenerator update configuration behavior.
 *
 * These tests validate that UPDATE_PROVIDER correctly reflects whether
 * electron-builder will generate an app-update.yml file. When publish
 * config is null, UPDATE_PROVIDER must be "none" to prevent ENOENT errors
 * when the app tries to check for updates.
 *
 * Root cause: When generic provider has no URL, getPublishConfig() returns null
 * (no app-update.yml), but UPDATE_PROVIDER was still "generic", causing
 * electron-updater to fail with ENOENT.
 */

import { DesktopConfig, DesktopTemplateGenerator } from './template-generator';
import * as fs from 'fs-extra';
import * as path from 'path';
import * as os from 'os';
import {
    DEFAULT_SPLASH_PALETTE,
    DesktopConfigValidator,
    normalizeSplashColor,
    splashContrastRatio,
    splashPaletteErrors,
} from './config-validator';

describe('DesktopTemplateGenerator update configuration', () => {
    let tempDir: string;

    beforeEach(async () => {
        tempDir = await fs.mkdtemp(path.join(os.tmpdir(), 'template-gen-test-'));
    });

    afterEach(async () => {
        if (tempDir) {
            await fs.remove(tempDir);
        }
    });

    function createMinimalConfig(overrides: Partial<DesktopConfig> = {}): DesktopConfig {
        return {
            app_name: 'test-app',
            app_display_name: 'Test App',
            app_description: 'Test description',
            version: '1.0.0',
            author: 'Test Author',
            author_email: 'test@example.com',
            license: 'MIT',
            app_id: 'com.test.app',
            server_type: 'static',
            api_endpoint: 'http://localhost:3000',
            framework: 'electron',
            template_type: 'basic',
            output_path: tempDir,
            scenario_dist_path: '/fake/dist',
            ...overrides,
        } as DesktopConfig;
    }

    it('preserves approved notice bytes and never synthesizes terms from a license identifier', async () => {
        const notice = '\uFEFFApproved publisher notice\r\nSecond line\n';
        const file = path.join(tempDir, 'assets', 'license.txt');
        await (new DesktopTemplateGenerator(createMinimalConfig({
            license: 'MIT', license_text: notice,
        })) as any).setupAssets();
        expect(await fs.readFile(file, 'utf8')).toBe(notice);

        await (new DesktopTemplateGenerator(createMinimalConfig({
            license: 'MIT', scenario_name: 'private-preview',
            license_provenance: { status: 'missing', reason: 'scenario LICENSE notice is absent' },
        })) as any).setupAssets();
        expect(await fs.pathExists(file)).toBe(false);
    });

    it.each([
        ['darwin-amd64', ['x64']], ['darwin-arm64', ['arm64']], ['mac', ['x64', 'arm64']],
    ] as const)('builds the declared Mac architectures for %s', (target, expected) => {
        const config = createMinimalConfig({platforms: [target]});
        const variables = (new DesktopTemplateGenerator(config) as any).buildTemplateVariables({});
        expect(JSON.parse(variables.MAC_ARCHITECTURES)).toEqual(expected);
    });

    it('preserves Brand Manager artwork and leaves missing sizes for generation', async () => {
        const asset = path.join(tempDir, 'assets', 'icon.png');
        await fs.outputFile(asset, 'existing artwork');
        await (new DesktopTemplateGenerator(createMinimalConfig()) as any).setupAssets();
        expect(await fs.readFile(asset, 'utf8')).toBe('existing artwork');
        expect(await fs.pathExists(path.join(tempDir, 'assets', 'icon-16x16.png'))).toBe(false);
    });

    describe('launch artwork', () => {
        it('regenerates from the staged art flag, with a packaged icon when the art is removed', async () => {
            const previous = process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
            process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = '1';
            try {
                for (const art of [true, false]) {
                    await new DesktopTemplateGenerator(createMinimalConfig({
                        app_display_name: 'Tools & Music <studio>',
                        app_description: 'Long catalog description',
                        license_text: 'Approved notice for launch fixture\n',
                        scenario_dist_path: '', platforms: ['win'], styling: { splashArtwork: art },
                    })).generate();
                    const html = await fs.readFile(path.join(tempDir, 'src', 'splash.html'), 'utf8');
                    expect(html).toContain('Tools &amp; Music &lt;studio&gt;');
                    expect(html).toContain(art ? 'src="../assets/splash.png"' : 'src="../assets/icon.png"');
                    expect(html).not.toContain(art ? 'src="../assets/icon.png"' : 'src="../assets/splash.png"');
                    expect(html).not.toContain('Long catalog description');
                    expect(html).not.toMatch(/\{\{[A-Z_]+\}\}/);
                    const {build} = await fs.readJSON(path.join(tempDir, 'package.json'));
                    expect(build.files).toContain('!assets/installer*.bmp');
                    expect(build.files).toContain('!assets/installerInventory.sha256');
                    expect(build.files).toContain('!assets/installerRepair.nsh');
                    expect(build.afterSign).toBe('scripts/after-sign.cjs');
                    expect(await fs.pathExists(path.join(tempDir, 'scripts', 'installer-repair.cjs'))).toBe(true);
                    const afterSign = await fs.readFile(path.join(tempDir, build.afterSign), 'utf8');
                    expect(afterSign).toContain('createRemovalInventory');
                    expect(afterSign).toContain('getNsisElevatePath');
                    expect(afterSign).toContain('packager.signIf(destination)');
                    expect(afterSign).toContain('packager.addBuildFinalizeTask');
                    expect(build.win.signAndEditExecutable).toBeUndefined();
                    expect(build.win.signExecutable).toBe(false);
                    expect(build.nsis).toMatchObject({
                        oneClick: false, perMachine: false, allowToChangeInstallationDirectory: true,
                        license: 'assets/license.txt', include: 'scripts/installer.nsh',
                        installerIcon: 'assets/icon.ico',
                        installerHeader: 'assets/installerHeader.bmp',
                        installerSidebar: 'assets/installerSidebar.bmp',
                        deleteAppDataOnUninstall: false, packElevateHelper: false,
                    });
                    expect(build.nsis.uninstallerIcon).toBeUndefined();
                    expect(build.win.icon).toBe('assets/icon.ico');
                    const page = await fs.readFile(path.join(tempDir, build.nsis.include), 'utf8');
                    expect(page).toContain('!ifdef UNINSTALLER_ICON');
                    expect(page).toContain('!error');
                    expect(page).toContain('MUI_PAGE_CUSTOMFUNCTION_SHOW');
                    expect(page).toContain('Call InstModeChange');
                    expect(page).toContain('!insertmacro setInstallModePerUser');
                    expect(page).toContain('!insertmacro setInstallModePerAllUsers');
                    expect(page).toContain('!insertmacro MUI_PAGE_DIRECTORY');
                    expect(page).toContain('MUI_FINISHPAGE_RUN_NOTCHECKED');
                    expect(page).not.toMatch(/isForce|UAC_RunElevated|RequestExecutionLevel/);
                    const space = await fs.readFile(path.join(tempDir, 'scripts', 'setup-space.nsh'), 'utf8');
                    expect(space).toContain('GetDiskFreeSpaceExW');
                    expect(space).toContain('GetVolumeNameForVolumeMountPointW');
                    expect(space).toContain('${APP_INSTALLER_STORE_FILE}');
                    expect(space).toContain('GetFileSizeEx');
                    expect(page).toContain('EnableWindow $ScopeNext 0');
                    expect(page).toContain('${NSD_OnClick} $ScopeRetry ScopeRecheck');
                    expect(page).toContain('Two installations found');
                    const policy = await fs.readFile(path.join(tempDir, 'scripts', 'setup-scope.nsh'), 'utf8');
                    expect(page).toContain('!insertmacro ScopePolicy');
                    expect(policy).toContain('!insertmacro ReadPrevious HKCU $perUserInstallationFolder currentuser');
                    expect(policy).toContain('!insertmacro ReadPrevious HKLM $perMachineInstallationFolder allusers');
                    expect(policy).toContain('${UNINSTALL_REGISTRY_KEY_2}');
                    expect(policy).toContain('${OrIf} $0 != ""');
                    const noFolder = policy.indexOf('${ElseIf} $ScopeProblem == ""');
                    expect(noFolder).toBeGreaterThan(policy.indexOf('!insertmacro ReadPrevious HKLM'));
                    expect(policy.indexOf('No registered installation found')).toBeGreaterThan(noFolder);
                    expect(policy.indexOf('Setup could not find the previous installation')).toBeGreaterThan(noFolder);
                    expect(policy).toContain('SetErrorLevel 1638');
                    expect(policy).toContain('${isDeleteAppData}');
                    expect(policy).toContain('${GetOptions} $0 "--delete-app-data" $1');
                    expect(space).toContain('PathIsDirectoryEmptyW');
                    expect(space).toContain('!insertmacro MatchMount Temp Destination');
                    expect(space).toContain('!insertmacro ChargeVolume $CacheVolume $InstallerMiB');
                    expect(space).toContain('${OrIf} ${volume} == ""');
                    expect(policy).toContain('${APP_EXECUTABLE_FILENAME}');
                    expect(policy).toContain('PathIsRootW');
                    const inventory = await fs.readFile(path.join(tempDir, 'scripts', 'setup-inventory.nsh'), 'utf8');
                    expect(policy).toContain('Call ${ScopePrefix}ScopeCheckFiles');
                    expect(inventory).toContain('!define /file InstalledFileList');
                    expect(inventory).toContain('!macro customInstall');
                    expect(inventory).toContain('${StdUtils.HashFile}');
                    expect(inventory).not.toMatch(/RMDir|DeleteReg|ExecWait|ExecShell/);
                    const removal = await fs.readFile(path.join(tempDir, 'scripts', 'setup-removal.nsh'), 'utf8');
                    for (const hook of ['customUnInit', 'customUnInstall']) {
                        const body = removal.split('!macro ' + hook + '\n')[1].split('!macroend')[0];
                        expect(body).toContain('Call un.ScopeCheck');
                    }
                    expect(removal).toContain('!insertmacro MUI_UNPAGE_WELCOME');
                    expect(removal).toContain('DELETE_APP_DATA_ON_UNINSTALL');
                    expect(removal).not.toMatch(/RMDir|DeleteReg|WriteReg|UAC_RunElevated|RequestExecutionLevel/);
                    expect(removal).toContain('CreateFont $RemovalHeadingFont "Segoe UI" 13 700');
                    expect(removal).toContain('CreateFont $RemovalBoldFont "Segoe UI" 10 700');
                    expect(removal).toContain('CreateFont $RemovalBodyFont "Segoe UI" 9 400');
                    expect(removal).toContain('Call un.RemovalReadTheme');
                    expect(removal).toContain('Function un.RemovalReadTheme');
                    expect(removal).toContain('SystemParametersInfoW(i 66, i 12');
                    expect(removal).toContain('${If} $RemovalDefaultTheme == 1');
                    expect(removal).toContain('${If} $LANGUAGE != 1033');
                    expect(removal).toContain('StrCpy $0 "Remove ${APP_CUSTOMER_NAME}?"');
                    expect(removal).toContain('This removes the app just for your Windows account.');
                    expect(removal).toContain('This removes the app for everyone on this PC.');
                    expect(removal).toContain('Choose Keep app to cancel and leave it installed.');
                    expect(removal).toContain('"App folder"');
                    expect(removal).toContain('|${SS_NOPREFIX}" 0 120u 44u');
                    expect(removal).toContain('0x8000|${SS_NOPREFIX}" 0 120u 84u 195u 14u "$INSTDIR"');
                    expect(removal).toContain('"Saved data"');
                    expect(removal).toContain('Saved app data stays in each Windows profile. Setup does not delete it.');
                    expect(removal).toContain('The app folder and its files will be deleted. Move any personal files out of it first.');
                    expect(removal).toContain('${NSD_SetText} $0 "&Uninstall"');
                    expect(removal).toContain('${NSD_SetText} $0 "&Keep app"');
                    expect(removal).toMatch(/GetDlgItem \$0 \$HWNDPARENT 2\s+\$\{NSD_SetText\} \$0 "&Keep app"\s+SendMessage \$HWNDPARENT \$\{WM_NEXTDLGCTL\} \$0 1/);
                    expect(removal).not.toMatch(/MUI_UNPAGE_INSTFILES|MUI_UNPAGE_FINISH|MUI_UNPAGE_CONFIRM|MessageBox|ExecWait|ExecShell|nsExec|inetc|NSISdl|feedback|survey|repair|--delete-app-data/i);
                    expect(build.nsis).toMatchObject({
                        installerSidebar: 'assets/installerSidebar.bmp',
                        uninstallerSidebar: 'assets/installerSidebar.bmp',
                    });
                    const initialize = policy.split('!macro customInit')[1].split('!macroend')[0];
                    const install = page.split('Function ScopeInstallPre')[1].split('FunctionEnd')[0];
                    for (const step of [initialize, install]) {
                        expect(step).toContain('Call ScopeCheck');
                        expect(step).toContain('Call ScopeRequireSpace');
                    }
                    expect(policy).not.toMatch(/UAC_RunElevated|RequestExecutionLevel|WriteReg|DeleteReg/);
                    const recheck = page.split('Function ScopeRecheck')[1].split('FunctionEnd')[0];
                    expect(recheck).toContain('Call ScopeRefreshSpace');
                    expect(recheck).not.toMatch(/BM_CLICK|UAC_RunElevated|ScopeLeave/);
                    const terms = await fs.readFile(path.join(tempDir, 'scripts', 'setup-license.nsh'), 'utf8');
                    expect(terms).toContain('MUI_PAGE_CUSTOMFUNCTION_SHOW ScopeLicenseShow');
                    expect(terms).toContain('$mui.LicensePage.LicenseText');
                    expect(terms).not.toMatch(/BM_CLICK|Abort|UAC_RunElevated|LicenseForceSelection/);
                }
            } finally {
                if (previous === undefined) delete process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
                else process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = previous;
            }
        });

        it('leaves Windows signing available to the configured Windows signer', () => {
            for (const enabled of [true, false]) {
                const generator = new DesktopTemplateGenerator(createMinimalConfig({
                    code_signing: { enabled, windows: { certificate_source: 'store' } },
                }));
                expect((generator as any).buildTemplateVariables({}).WIN_SIGN_EXECUTABLE).toBe(enabled);
            }
        });

        it('normalizes valid colours and falls back to the shared palette for unreadable styling', () => {
            expect(normalizeSplashColor(' #AbC ')).toBe('#aabbcc');
            expect(normalizeSplashColor('red')).toBeNull();
            expect(splashPaletteErrors(DEFAULT_SPLASH_PALETTE)).toEqual([]);
            expect(splashContrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 0);
            expect(splashPaletteErrors({ splashTextColor: '#17162f' })).toEqual(
                expect.arrayContaining([expect.stringContaining('contrast')]),
            );
            expect(splashPaletteErrors({ splashAccentColor: 'url(https://invalid.example)' })).toEqual(
                expect.arrayContaining([expect.stringContaining('valid hex color')]),
            );

            const fallback = new DesktopTemplateGenerator(createMinimalConfig({
                styling: {
                    splashBackgroundStart: '#ffffff',
                    splashBackgroundEnd: '#ffffff',
                    splashTextColor: '#ffffff',
                    splashAccentColor: '#ffffff',
                },
            }));
            const values = (fallback as any).buildTemplateVariables({});
            expect(values).toMatchObject({
                SPLASH_BACKGROUND_START: DEFAULT_SPLASH_PALETTE.splashBackgroundStart,
                SPLASH_BACKGROUND_END: DEFAULT_SPLASH_PALETTE.splashBackgroundEnd,
                SPLASH_TEXT_COLOR: DEFAULT_SPLASH_PALETTE.splashTextColor,
                SPLASH_ACCENT_COLOR: DEFAULT_SPLASH_PALETTE.splashAccentColor,
            });

            const normalized = new DesktopTemplateGenerator(createMinimalConfig({
                styling: { splashBackgroundStart: '#0B1020', splashTextColor: '#FFF' },
            }));
            expect((normalized as any).buildTemplateVariables({})).toMatchObject({
                SPLASH_BACKGROUND_START: '#0b1020',
                SPLASH_TEXT_COLOR: '#ffffff',
            });
        });

        it('treats names as text and allows only local assets and validated colours', async () => {
            const generator = new DesktopTemplateGenerator(createMinimalConfig({
                app_display_name: '$& {{VERSION}} </title><script>broken()</script>',
                styling: JSON.parse('{"splashArtwork":"https://invalid.example/x","splashTextColor":"#fff; background:url(https://invalid.example/y)"}'),
            }));
            const splash = await fs.readFile(path.resolve(__dirname, '../vanilla/splash.html'), 'utf8');
            const output = await (generator as any).processTemplateContent(splash, {});
            expect(output).toContain('$&amp; {{VERSION}} &lt;/title&gt;');
            expect(output).not.toContain('<script>broken()');
            expect(output).not.toContain('invalid.example');
            expect(output).toContain('src="../assets/icon.png"');
        });
    });

    describe('explicit configuration precedence', () => {
        const templateDefaults = {
            WINDOW_WIDTH: 1200, WINDOW_HEIGHT: 800, WINDOW_BACKGROUND: '#ffffff',
            ENABLE_SPLASH: true, ENABLE_MENU: true, ENABLE_SYSTEM_TRAY: false,
            ENABLE_AUTO_UPDATER: true, ENABLE_SINGLE_INSTANCE: true, ENABLE_DEV_TOOLS: true,
            SPLASH_BACKGROUND_START: '#4a90e2', SPLASH_BACKGROUND_END: '#357abd',
            SPLASH_TEXT_COLOR: '#ffffff', SPLASH_ACCENT_COLOR: '#64b5f6',
            TEMPLATE_ONLY_CAPABILITY: 'retained',
        };

        it('preserves explicit window, feature false values and splash styling over template defaults', () => {
            const config = createMinimalConfig({
                window: { width: 1400, height: 900, background: '#2e2c29' },
                features: { splash: false, menu: false, systemTray: true, autoUpdater: false, singleInstance: false, devTools: false },
                styling: { splashBackgroundStart: '#1a1a1a', splashBackgroundEnd: '#2d2d2d', splashTextColor: '#eeeeee', splashAccentColor: '#00d4ff' },
            });
            const values = (new DesktopTemplateGenerator(config) as any).buildTemplateVariables({ template_variables: templateDefaults });
            expect(values).toMatchObject({
                WINDOW_WIDTH: 1400, WINDOW_HEIGHT: 900, WINDOW_BACKGROUND: '#2e2c29',
                ENABLE_SPLASH: false, ENABLE_MENU: false, ENABLE_SYSTEM_TRAY: true,
                ENABLE_AUTO_UPDATER: false, ENABLE_SINGLE_INSTANCE: false, ENABLE_DEV_TOOLS: false,
                SPLASH_BACKGROUND_START: '#1a1a1a', SPLASH_BACKGROUND_END: '#2d2d2d', SPLASH_TEXT_COLOR: '#eeeeee', SPLASH_ACCENT_COLOR: '#00d4ff',
                TEMPLATE_ONLY_CAPABILITY: 'retained',
            });
            expect(templateDefaults.WINDOW_WIDTH).toBe(1200);
        });

        it('retains selected-template defaults and template-only variables when caller omits those fields', () => {
            const config = createMinimalConfig();
            const values = (new DesktopTemplateGenerator(config) as any).buildTemplateVariables({ template_variables: {
                WINDOW_WIDTH: 1440, WINDOW_HEIGHT: 960, WINDOW_BACKGROUND: '#000000',
                ENABLE_MENU: false, ENABLE_SPLASH: false, ENABLE_DEV_TOOLS: false,
                ENABLE_SYSTEM_TRAY: true, SPLASH_BACKGROUND_START: '#112233', ENABLE_KIOSK_MODE: true,
                APP_ID: 'template-must-not-replace-user-identity',
            } });
            expect(values).toMatchObject({
                WINDOW_WIDTH: 1440, WINDOW_HEIGHT: 960, WINDOW_BACKGROUND: '#000000',
                ENABLE_MENU: false, ENABLE_SPLASH: false, ENABLE_DEV_TOOLS: false,
                ENABLE_SYSTEM_TRAY: true, SPLASH_BACKGROUND_START: '#112233', ENABLE_KIOSK_MODE: true,
                APP_ID: 'com.test.app',
            });
        });

        it('keeps safe owner fallbacks when neither caller nor template specifies fields', () => {
            const values = (new DesktopTemplateGenerator(createMinimalConfig()) as any).buildTemplateVariables({});
            expect(values).toMatchObject({ WINDOW_WIDTH: 1200, WINDOW_HEIGHT: 800, WINDOW_BACKGROUND: '#f5f5f5', ENABLE_SINGLE_INSTANCE: true, ENABLE_DEV_TOOLS: true });
        });

        it.each(['direct', 'apple-store', 'google-play', 'microsoft-store'] as const)('sets the renderer distribution hint for %s', (channel) => {
            const values = (new DesktopTemplateGenerator(createMinimalConfig({ distribution_channel: channel })) as any).buildTemplateVariables({});
            expect(values.DISTRIBUTION_CHANNEL).toBe(channel);
        });

        it('defaults only an omitted distribution to direct and rejects invalid channels', () => {
            expect((new DesktopTemplateGenerator(createMinimalConfig()) as any).buildTemplateVariables({}).DISTRIBUTION_CHANNEL).toBe('direct');
            for (const invalid of ['unknown', '', null, 'apple_store']) {
                expect(() => (new DesktopTemplateGenerator(createMinimalConfig({ distribution_channel: invalid as any })) as any).buildTemplateVariables({})).toThrow('Unsupported desktop distribution channel');
            }
        });

        it.each(['direct', 'apple-store', 'google-play', 'microsoft-store'] as const)(
            'ships the %s channel in the generated preload', async (channel) => {
                const previous = process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
                process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = '1';
                try {
                    await new DesktopTemplateGenerator(createMinimalConfig({
                        distribution_channel: channel, scenario_dist_path: '', platforms: ['linux'],
                        ...(channel === 'direct' ? {} : { license_text: 'Approved notice for store fixture\n' }),
                    })).generate();
                    const preload = await fs.readFile(path.join(tempDir, 'src', 'preload.ts'), 'utf8');
                    expect(preload).toContain(`contextBridge.exposeInMainWorld("__VROOLI_DISTRIBUTION__", "${channel}")`);
                } finally {
                    if (previous === undefined) delete process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
                    else process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = previous;
                }
            },
        );
    });

    it('renders identical deterministic port configuration regardless of input insertion order', () => {
        const entries = [
            ['ui', { env_var: 'UI_PORT', port: 3000 }],
            ['api', { env_var: 'API_PORT', port: 8080 }],
            ['driver', { env_var: 'DRIVER_PORT', port: 4000 }],
        ];
        const render = (ports: DesktopConfig['ports']) => (new DesktopTemplateGenerator(createMinimalConfig({ ports })) as any).buildTemplateVariables({}).PORTS_CONFIG;
        const first = render(Object.fromEntries(entries));
        const second = render(Object.fromEntries([...entries].reverse()));
        expect(first).toBe(second);
        expect(first).toBe('{"api":{"envVar":"API_PORT","port":8080},"driver":{"envVar":"DRIVER_PORT","port":4000},"ui":{"envVar":"UI_PORT","port":3000}}');
    });

    describe('validator preserves caller-owned nested configuration', () => {
        function validatorConfig() {
            return { appName: 'test-app', appDisplayName: 'Test App', appDescription: 'Fixture', version: '1.0.0', author: 'Tester', appId: 'com.test.app', serverType: 'external', serverPath: 'https://example.test', apiEndpoint: 'https://example.test/api', framework: 'electron', templateType: 'basic', outputPath: 'output/app', platforms: ['linux'] };
        }

        it('copies explicit feature and window values without mutating even frozen nested inputs', () => {
            const config = { ...validatorConfig(), features: Object.freeze({ splash: false, systemTray: true }), window: Object.freeze({ width: 1400, height: 900, background: '#2e2c29' }) };
            const before = JSON.stringify(config);
            const result = new DesktopConfigValidator().validate(config);
            expect(result.isValid).toBe(true);
            expect(result.sanitizedConfig.features).toMatchObject({ splash: false, systemTray: true, autoUpdater: true });
            expect(result.sanitizedConfig.window).toEqual({ width: 1400, height: 900, background: '#2e2c29' });
            expect(result.sanitizedConfig.features).not.toBe(config.features);
            expect(result.sanitizedConfig.window).not.toBe(config.window);
            expect(JSON.stringify(config)).toBe(before);
        });

        it('fills omitted values, preserves template safety warnings and still rejects invalid dimensions', () => {
            const validator = new DesktopConfigValidator();
            const defaults = validator.validate(validatorConfig());
            expect(defaults.isValid).toBe(true);
            expect(defaults.sanitizedConfig.features).toMatchObject({ splash: true, systemTray: false });
            expect(defaults.sanitizedConfig.window).toEqual({ width: 1200, height: 800, background: '#f5f5f5' });
            const invalid = validator.validate({ ...validatorConfig(), window: { width: 100, height: 100 } });
            expect(invalid.isValid).toBe(false);
            expect(invalid.errors).toEqual(expect.arrayContaining([expect.objectContaining({ field: 'window.width', severity: 'error' }), expect.objectContaining({ field: 'window.height', severity: 'error' })]));
            const kiosk = validator.validate({ ...validatorConfig(), templateType: 'kiosk', features: { systemTray: true, devTools: true } });
            expect(kiosk.errors).toEqual(expect.arrayContaining([expect.objectContaining({ field: 'features.systemTray', severity: 'warning' }), expect.objectContaining({ field: 'features.devTools', severity: 'warning' })]));
        });
    });

    describe('getEffectiveUpdateProvider behavior', () => {
        it('returns "none" when generic provider has no URL configured', () => {
            const config = createMinimalConfig({
                update_config: {
                    provider: 'generic',
                    // No generic.url configured
                },
            });

            const generator = new DesktopTemplateGenerator(config);
            // Access private method via any cast for testing
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            expect(effectiveProvider).toBe('none');
        });

        it('returns "generic" when generic provider has URL configured', () => {
            const config = createMinimalConfig({
                update_config: {
                    provider: 'generic',
                    generic: {
                        url: 'https://updates.example.com/my-app',
                    },
                },
            });

            const generator = new DesktopTemplateGenerator(config);
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            expect(effectiveProvider).toBe('generic');
        });

        it('returns "github" when github provider is configured', () => {
            const config = createMinimalConfig({
                update_config: {
                    provider: 'github',
                    github: {
                        owner: 'myorg',
                        repo: 'myrepo',
                    },
                },
            });

            const generator = new DesktopTemplateGenerator(config);
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            expect(effectiveProvider).toBe('github');
        });

        it('returns "none" when provider is explicitly "none"', () => {
            const config = createMinimalConfig({
                update_config: {
                    provider: 'none',
                },
            });

            const generator = new DesktopTemplateGenerator(config);
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            expect(effectiveProvider).toBe('none');
        });

        it('returns "none" when no update_config at all (default to generic without URL)', () => {
            const config = createMinimalConfig({
                // No update_config
            });

            const generator = new DesktopTemplateGenerator(config);
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            expect(effectiveProvider).toBe('none');
        });
    });

    describe('getPublishConfig and getEffectiveUpdateProvider consistency', () => {
        it('both return appropriate values when URL is missing', () => {
            const config = createMinimalConfig({
                update_config: {
                    provider: 'generic',
                    // No URL
                },
            });

            const generator = new DesktopTemplateGenerator(config);
            const publishConfig = (generator as any).getPublishConfig();
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            // When publish config is null, provider must be "none"
            expect(publishConfig).toBeNull();
            expect(effectiveProvider).toBe('none');
        });

        it('both return appropriate values when URL is configured', () => {
            const config = createMinimalConfig({
                update_config: {
                    provider: 'generic',
                    channel: 'stable',
                    generic: {
                        url: 'https://updates.example.com',
                    },
                },
            });

            const generator = new DesktopTemplateGenerator(config);
            const publishConfig = (generator as any).getPublishConfig();
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            expect(publishConfig).not.toBeNull();
            expect(publishConfig.provider).toBe('generic');
            expect(publishConfig.url).toBe('https://updates.example.com/stable');
            expect(publishConfig.channel).toBeUndefined();
            expect(effectiveProvider).toBe('generic');
        });

        it('github provider always has publish config', () => {
            const config = createMinimalConfig({
                update_config: {
                    provider: 'github',
                    github: {
                        owner: 'test',
                        repo: 'test',
                    },
                },
            });

            const generator = new DesktopTemplateGenerator(config);
            const publishConfig = (generator as any).getPublishConfig();
            const effectiveProvider = (generator as any).getEffectiveUpdateProvider();

            expect(publishConfig).not.toBeNull();
            expect(publishConfig.provider).toBe('github');
            expect(effectiveProvider).toBe('github');
        });
    });

    describe('UI dist copy resolves relative paths against the shell', () => {
        it('copies nothing for a dist path inside the shell, whatever the working directory holds', async () => {
            const cwd = process.cwd();
            const elsewhere = await fs.mkdtemp(path.join(os.tmpdir(), 'cwd-'));
            await fs.mkdir(path.join(elsewhere, 'bundle'));
            await fs.writeFile(path.join(elsewhere, 'bundle', 'stray.go'), 'package bundle\n');
            try {
                process.chdir(elsewhere);
                const generator = new DesktopTemplateGenerator(createMinimalConfig({ scenario_dist_path: 'bundle' }));
                await (generator as any).copyUIDistFiles();
            } finally {
                process.chdir(cwd);
            }
            await expect(fs.stat(path.join(tempDir, 'renderer'))).rejects.toThrow();
        });

        it('copies an external UI dist into renderer/', async () => {
            const dist = await fs.mkdtemp(path.join(os.tmpdir(), 'dist-'));
            await fs.writeFile(path.join(dist, 'index.html'), '<!doctype html>');
            const generator = new DesktopTemplateGenerator(createMinimalConfig({ scenario_dist_path: dist }));
            await (generator as any).copyUIDistFiles();
            await expect(fs.readFile(path.join(tempDir, 'renderer', 'index.html'), 'utf8')).resolves.toBe('<!doctype html>');
        });
    });

    it('wires the Linux artifact signer only when Linux signing is enabled', () => {
        const unsigned = new DesktopTemplateGenerator(createMinimalConfig());
        expect((unsigned as any).buildTemplateVariables({}).LINUX_ARTIFACT_SIGNER_HOOK).toBe('null');

        const signed = new DesktopTemplateGenerator(createMinimalConfig({
            code_signing: { enabled: true, linux: { gpg_key_id: 'ABC123' } },
        }));
        expect((signed as any).buildTemplateVariables({}).LINUX_ARTIFACT_SIGNER_HOOK)
            .toBe(JSON.stringify('scripts/sign-linux-artifacts.js'));
    });

    it('rejects unresolved tokens before writing a rendered file', async () => {
        const generator = new DesktopTemplateGenerator(createMinimalConfig());
        const sourcePath = path.join(tempDir, 'input.ts');
        await fs.writeFile(sourcePath, '{{NOT_A_VARIABLE}}');

        await expect((generator as any).processTemplateFile({
            sourcePath,
            targetPath: 'output.ts',
            isTemplate: true,
        }, {})).rejects.toThrow(/output\.ts.*\{\{NOT_A_VARIABLE\}\}/);
        expect(await fs.pathExists(path.join(tempDir, 'output.ts'))).toBe(false);
    });

    it('rejects invalid JSON before writing a rendered file', async () => {
        const generator = new DesktopTemplateGenerator(createMinimalConfig());
        const sourcePath = path.join(tempDir, 'input.json');
        await fs.writeFile(sourcePath, '{ invalid json }');

        await expect((generator as any).processTemplateFile({
            sourcePath,
            targetPath: 'output.json',
            isTemplate: true,
        }, {})).rejects.toThrow(/invalid JSON generated for output\.json/);
        expect(await fs.pathExists(path.join(tempDir, 'output.json'))).toBe(false);
    });

    it('does not inject fixed Tier 1 ports into bundled runtime launches', async () => {
        const template = await fs.readFile(path.resolve(__dirname, '../vanilla/main.ts'), 'utf8');
        const launch = await fs.readFile(path.resolve(__dirname, '../vanilla/runtime/bundled-startup.ts'), 'utf8');
        expect(template).toContain('return startDesktopBundledRuntime(');
        expect(launch).toContain('bundledRuntimeEnvironment(process.env');
        expect(template + launch).not.toMatch(/env\.(?:API_PORT|UI_PORT|VROOLI_API_PORT)\s*=/);
        expect(template).not.toContain('WC_SESSION_STATE_ROOT');
        expect(template).not.toContain('web-console-sessions');
    });

    it('keeps the development lock out of new projects and preserves an existing app lock', async () => {
        const template = path.join(tempDir, 'template');
        const output = path.join(tempDir, 'app');
        const lock = path.join(output, 'package-lock.json');
        await fs.outputJson(path.join(template, 'package.json.template'), { name: '{{APP_NAME}}-desktop' });
        await fs.outputJson(path.join(template, 'package-lock.json'), { name: 'template-dependency-staging' });
        await fs.outputJson(path.join(template, 'worker', 'package-lock.json'), { name: 'worker' });

        const generator = new DesktopTemplateGenerator(createMinimalConfig({ output_path: output }));
        const render = async () => {
            for (const file of await (generator as any).getTemplateFiles(template)) {
                await (generator as any).processTemplateFile(file, {});
            }
        };
        await render();
        expect(await fs.readJson(path.join(output, 'package.json'))).toEqual({ name: 'test-app-desktop' });
        expect(await fs.pathExists(lock)).toBe(false);
        expect(await fs.readJson(path.join(output, 'worker', 'package-lock.json'))).toEqual({ name: 'worker' });

        const existing = '{"name":"test-app-desktop","lockfileVersion":3}\n';
        await fs.writeFile(lock, existing);
        await render();
        expect(await fs.readFile(lock, 'utf8')).toBe(existing);
    });

    it('pins generated projects to the governed Electron runtime version', async () => {
        const developerPackage = JSON.parse(await fs.readFile(path.resolve(__dirname, '../vanilla/package.json'), 'utf8'));
        const generatedTemplate = await fs.readFile(path.resolve(__dirname, '../vanilla/package.json.template'), 'utf8');
        const generatedElectronVersion = generatedTemplate.match(/"electron"\s*:\s*"([^"]+)"/)?.[1];

        expect(generatedElectronVersion).toBe(developerPackage.devDependencies.electron.replace(/^[~^]/, ''));
        expect(generatedElectronVersion).toBe('44.7.2');
        expect(generatedTemplate).toContain('{{ELECTRON_MKSNAPSHOT_DEPENDENCY}}');
    });

    it.each(['electron-sidecar', 'electron-optimized'] as const)(
        'generates the %s shell from the canonical vanilla source', async (strategy_id) => {
            const optimization_profile = strategy_id === 'electron-optimized'
                ? { shared_runtime_readiness: true, secure_custom_scheme_ui: false, v8_snapshot_code_cache: false, electron_fuses: false }
                : undefined;
            const generator = new DesktopTemplateGenerator(createMinimalConfig({ strategy_id, optimization_profile }));
            const canonicalMain = path.resolve(__dirname, '../vanilla/main.ts');
            const canonicalRoot = path.resolve(__dirname, '../vanilla');
            const mainFile = (await (generator as any).getTemplateFiles(canonicalRoot, canonicalRoot))
                .find((file: { targetPath: string }) => file.targetPath === 'main.ts');

            expect(mainFile).toBeDefined();
            expect(await fs.realpath(mainFile.sourcePath)).toBe(await fs.realpath(canonicalMain));

            await (generator as any).processTemplateFiles({ strategy_id });
            await (generator as any).createSourceStructure();

            const rendered = await fs.readFile(path.join(tempDir, 'src', 'main.ts'), 'utf8');
            const source = await fs.readFile(canonicalMain, 'utf8');
            expect(rendered).toBe(await (generator as any).processTemplateContent(source, { strategy_id }));

            // The legacy compiler ignores SectionSetSize in Linux-built installers.
            // Both strategies need the unpacked size on the Windows directory page.
            const { build } = await fs.readJson(path.join(tempDir, 'package.json'));
            expect(build.win.target).toContainEqual(expect.objectContaining({ target: 'nsis' }));
            expect(build.nsis).toMatchObject({ oneClick: false, allowToChangeInstallationDirectory: true });
            expect(build.toolsets?.nsis).toBe('1.2.1');
        },
    );

    it('includes startup snapshot build files only when the profile enables snapshots', async () => {
        const canonicalRoot = path.resolve(__dirname, '../vanilla');
        const sidecar = new DesktopTemplateGenerator(createMinimalConfig());
        const sidecarFiles = await (sidecar as any).getTemplateFiles(canonicalRoot, canonicalRoot);
        expect(sidecarFiles.some((file: { targetPath: string }) => file.targetPath.startsWith('scripts/') && file.targetPath.includes('snapshot'))).toBe(false);

        const optimized = new DesktopTemplateGenerator(createMinimalConfig({
            strategy_id: 'electron-optimized',
            optimization_profile: { shared_runtime_readiness: false, secure_custom_scheme_ui: false, v8_snapshot_code_cache: true, electron_fuses: false },
        }));
        const optimizedFiles = await (optimized as any).getTemplateFiles(canonicalRoot, canonicalRoot);
        expect(optimizedFiles.map((file: { targetPath: string }) => file.targetPath)).toEqual(expect.arrayContaining([
            'scripts/build-v8-snapshot.js',
            'scripts/v8-startup-snapshot.js',
        ]));
    });

    describe('license presentation and regeneration', () => {
        async function generateWith(config: Partial<DesktopConfig>) {
            const previous = process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
            process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = '1';
            try {
                await new DesktopTemplateGenerator(createMinimalConfig({
                    scenario_dist_path: '', platforms: ['win'], ...config,
                })).generate();
            } finally {
                if (previous === undefined) delete process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
                else process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = previous;
            }
        }

        it('switches between approved notice and neutral introduction without carrying obsolete output', async () => {
            const approved = 'Approved publisher notice\nExact bytes stay unchanged.\r\n';
            await generateWith({
                license: 'MIT', license_text: approved,
                license_provenance: { status: 'matched', reason: 'matched' },
            });

            const licenseFile = path.join(tempDir, 'assets', 'license.txt');
            const licensePage = path.join(tempDir, 'scripts', 'setup-license.nsh');
            const introPage = path.join(tempDir, 'scripts', 'setup-intro.nsh');
            expect(await fs.readFile(licenseFile, 'utf8')).toBe(approved);
            expect(await fs.pathExists(introPage)).toBe(false);
            const approvedPackage = await fs.readJSON(path.join(tempDir, 'package.json'));
            expect(approvedPackage.license).toBe('MIT');
            expect(approvedPackage.build.nsis.license).toBe('assets/license.txt');
            const approvedPage = await fs.readFile(licensePage, 'utf8');
            expect(approvedPage).toContain('MUI_PAGE_CUSTOMFUNCTION_SHOW ScopeLicenseShow');
            expect(approvedPage).toContain('$mui.LicensePage.LicenseText');
            expect(approvedPage).not.toMatch(/BM_CLICK|Abort|UAC_RunElevated|LicenseForceSelection/);
            expect(await fs.readFile(path.join(tempDir, 'scripts', 'installer.nsh'), 'utf8'))
                .toContain('!include "${__FILEDIR__}/setup-license.nsh"');

            await generateWith({
                license: 'MIT', scenario_name: 'private-preview',
                license_provenance: { status: 'missing', reason: 'scenario LICENSE notice is absent' },
                code_signing: { enabled: false },
            });
            expect(await fs.pathExists(licenseFile)).toBe(false);
            expect(await fs.pathExists(licensePage)).toBe(false);
            expect(await fs.pathExists(introPage)).toBe(true);
            const missingPackage = await fs.readJSON(path.join(tempDir, 'package.json'));
            expect(missingPackage.license).toBeUndefined();
            expect(missingPackage.build.nsis.license).toBeNull();
            expect(missingPackage.build.nsis).toMatchObject({
                oneClick: false, perMachine: false, allowToChangeInstallationDirectory: true,
                packElevateHelper: false, deleteAppDataOnUninstall: false,
                include: 'scripts/installer.nsh',
            });
            const intro = await fs.readFile(introPage, 'utf8');
            expect(intro).toContain('MUI_PAGE_WELCOME');
            expect(intro).toContain('MUI_WELCOMEPAGE_TITLE "Set up this app"');
            expect(intro).toContain('StrCpy $1 "Set up ${APP_CUSTOMER_NAME}"');
            expect(intro).toContain('StrLen $2 $1');
            expect(intro).toContain('${If} $2 > 33');
            expect(intro).toContain('${NSD_SetText} $mui.WelcomePage.Title $1');
            expect(intro).not.toContain('$(^Name)');
            expect(intro).toContain('MUI_WELCOMEPAGE_TEXT');
            expect(intro).toContain('Function ScopeIntroShow');
            expect(intro).toContain('${NSD_SetText} $ScopeNext "&Continue"');
            expect(intro).not.toMatch(/SetCtlColors|ScopeColor|nsDialogs::Create/i);
            expect(intro).toContain('Unsigned local test build');
            expect(intro).toContain('prepared from the private-preview scenario for local testing only.');
            expect(intro).toContain('No approved license notice is included, and it is not a public release.');
            expect(intro).toContain('Continue to select who can use the app and where to install it.');
            expect(intro).not.toMatch(/Origin:|Trust state:|License provenance:|\bmissing\b/i);
            expect(intro).not.toMatch(/\{\{[A-Z0-9_]+\}\}/);
            expect(intro).not.toMatch(/I Agree|LicenseForceSelection|BM_CLICK|Permission is hereby granted|MUI_PAGE_LICENSE/);
            const missingInstaller = await fs.readFile(path.join(tempDir, 'scripts', 'installer.nsh'), 'utf8');
            expect(missingInstaller).toContain('!define APP_CUSTOMER_NAME "Test App"');
            expect(missingInstaller).not.toContain('!undef PRODUCT_NAME');
            expect(missingInstaller).toContain('!include "${__FILEDIR__}/setup-intro.nsh"');
            expect(missingInstaller).not.toContain('setup-license.nsh');
            expect(missingInstaller).toContain('Call InstModeChange');
            expect(missingInstaller).toContain('!insertmacro MUI_PAGE_DIRECTORY');
            expect(missingInstaller).toContain('!insertmacro ScopePolicy');
            expect(await fs.pathExists(path.join(tempDir, 'scripts', 'setup-scope.nsh'))).toBe(true);
            expect(await fs.pathExists(path.join(tempDir, 'scripts', 'setup-inventory.nsh'))).toBe(true);
            const readme = await fs.readFile(path.join(tempDir, 'README.md'), 'utf8');
            expect(readme).toContain('No approved license notice is included');
            expect(readme).not.toContain(approved);
            const generatedFiles = await fs.readdir(path.join(tempDir, 'src'));
            expect(generatedFiles).not.toContain('license.txt');

            const secondApproved = 'Second approved publisher notice\n';
            await generateWith({
                license: 'Apache-2.0', license_text: secondApproved,
                license_provenance: { status: 'matched', reason: 'matched' },
            });
            expect(await fs.readFile(licenseFile, 'utf8')).toBe(secondApproved);
            expect(await fs.pathExists(introPage)).toBe(false);
            expect(await fs.pathExists(licensePage)).toBe(true);
            expect((await fs.readJSON(path.join(tempDir, 'package.json'))).build.nsis.license).toBe('assets/license.txt');
        });

        it('refuses missing notice for signing, store distribution or contradictory provenance', async () => {
            for (const [, overrides, expected] of [
                ['signing', { code_signing: { enabled: true } }, /signing requires/i],
                ['store', { distribution_channel: 'microsoft-store' }, /distribution requires/i],
                ['matched provenance', { license_provenance: { status: 'matched' } }, /matched license provenance/i],
                ['unmatched notice', { license_text: 'Unapproved bytes\n', license_provenance: { status: 'missing' } }, /unmatched notice/i],
            ] as const) {
                await expect(generateWith(overrides as Partial<DesktopConfig>)).rejects.toThrow(expected);
                expect(await fs.pathExists(path.join(tempDir, 'package.json'))).toBe(false);
            }
        });

        it('escapes intro values so they remain installer text', async () => {
            await generateWith({
                app_display_name: 'Demo$Test App',
                scenario_name: 'demo$INSTDIR',
                license_provenance: { status: 'missing' },
            });
            const intro = await fs.readFile(path.join(tempDir, 'scripts', 'setup-intro.nsh'), 'utf8');
            expect(intro).toContain('MUI_WELCOMEPAGE_TITLE "Set up this app"');
            expect(intro).toContain('StrCpy $1 "Set up ${APP_CUSTOMER_NAME}"');
            expect(intro).toContain('prepared from the demo$$INSTDIR scenario');
            const installer = await fs.readFile(path.join(tempDir, 'scripts', 'installer.nsh'), 'utf8');
            expect(installer).toContain('!define APP_CUSTOMER_NAME "Demo$$Test App"');
        });
    });

    describe('customer-facing display name', () => {
        async function generateWith(config: Partial<DesktopConfig>) {
            const previous = process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
            process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = '1';
            try {
                await new DesktopTemplateGenerator(createMinimalConfig({
                    scenario_dist_path: '', platforms: ['win'], ...config,
                })).generate();
            } finally {
                if (previous === undefined) delete process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL;
                else process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL = previous;
            }
        }

        it('preserves every existing default when no customer display name is set', async () => {
            await generateWith({});
            const pkg = await fs.readJSON(path.join(tempDir, 'package.json'));
            expect(pkg.name).toBe('test-app-desktop');
            expect(pkg.build.appId).toBe('com.test.app');
            expect(pkg.build.productName).toBe('Test App');
            expect(pkg.build.executableName).toBeUndefined();
            expect(pkg.build.artifactName).toBeUndefined();
            expect(pkg.build.nsis.guid).toBeUndefined();
            expect(pkg.build.nsis.shortcutName).toBeUndefined();
            expect(pkg.build.nsis.uninstallDisplayName).toBeUndefined();
            expect(pkg.build.nsis.artifactName).toBeUndefined();
            expect(pkg.build.beforePack).toBeNull();
            expect(await fs.pathExists(path.join(tempDir, 'scripts', 'windows-branding.cjs'))).toBe(false);
            const installer = await fs.readFile(path.join(tempDir, 'scripts', 'installer.nsh'), 'utf8');
            expect(installer).not.toContain('!undef PRODUCT_NAME');
            expect(installer).toContain('!define APP_CUSTOMER_NAME "Test App"');
            expect(installer).toContain('StrCpy $1 "Who can open ${APP_CUSTOMER_NAME}?"');
            expect(installer).not.toContain('$(^Name)');
            const removal = await fs.readFile(path.join(tempDir, 'scripts', 'setup-removal.nsh'), 'utf8');
            expect(removal).toContain('StrCpy $0 "Remove ${APP_CUSTOMER_NAME}?"');
            expect(removal).not.toContain('$(^Name)');
            const intro = await fs.readFile(path.join(tempDir, 'scripts', 'setup-intro.nsh'), 'utf8');
            expect(intro).toContain('StrCpy $1 "Set up ${APP_CUSTOMER_NAME}"');
            expect(intro).not.toContain('$(^Name)');
            const main = await fs.readFile(path.join(tempDir, 'src', 'main.ts'), 'utf8');
            expect(main).toContain('APP_DISPLAY_NAME: "Test App"');
            expect(main).toContain('WINDOW_TITLE: "Test App"');
        });

        it('brands Windows and app UI while keeping stable packaging identities', async () => {
            await generateWith({
                app_name: 'vrooli-onboarding',
                app_display_name: 'Vrooli Onboarding',
                customer_display_name: 'Cepheus',
                app_id: 'com.vrooli.vrooli-onboarding',
                version: '0.0.1',
                scenario_name: 'vrooli-onboarding',
            });
            const pkg = await fs.readJSON(path.join(tempDir, 'package.json'));
            expect(pkg.name).toBe('vrooli-onboarding-desktop');
            expect(pkg.build.appId).toBe('com.vrooli.vrooli-onboarding');
            expect(pkg.build.productName).toBe('Vrooli Onboarding');
            expect(pkg.build.executableName).toBeUndefined();
            expect(pkg.build.artifactName).toBeUndefined();
            expect(pkg.build.nsis.guid).toBeUndefined();
            expect(pkg.build.beforePack).toBe('scripts/windows-branding.cjs');
            expect(pkg.build.nsis.artifactName).toBe('Cepheus Setup ${version}.${ext}');
            expect(pkg.scripts['dist:win']).toBe('npm run build && electron-builder --win');
            expect(pkg.build.win.executableName).toBeUndefined();
            expect(pkg.build.nsis).toMatchObject({
                shortcutName: 'Cepheus',
                uninstallDisplayName: 'Cepheus',
                oneClick: false,
                perMachine: false,
                allowToChangeInstallationDirectory: true,
                deleteAppDataOnUninstall: false,
                installerSidebar: 'assets/installerSidebar.bmp',
                uninstallerSidebar: 'assets/installerSidebar.bmp',
            });
            expect(pkg.build.linux.desktop.entry.Name).toBe('Cepheus');
            const installer = await fs.readFile(path.join(tempDir, 'scripts', 'installer.nsh'), 'utf8');
            expect(installer).toContain('!define APP_CUSTOMER_NAME "Cepheus"');
            expect(installer).toContain('!ifdef PRODUCT_NAME\n!undef PRODUCT_NAME\n!endif\n!define PRODUCT_NAME "${APP_CUSTOMER_NAME}"');
            expect(installer).toContain('StrCpy $1 "Who can open ${APP_CUSTOMER_NAME}?"');
            expect(installer).not.toContain('$(^Name)');
            const removal = await fs.readFile(path.join(tempDir, 'scripts', 'setup-removal.nsh'), 'utf8');
            expect(removal).toContain('StrCpy $0 "Remove ${APP_CUSTOMER_NAME}?"');
            expect(removal).not.toContain('$(^Name)');
            expect(removal).not.toContain('Cepheus');
            const intro = await fs.readFile(path.join(tempDir, 'scripts', 'setup-intro.nsh'), 'utf8');
            expect(intro).toContain('StrCpy $1 "Set up ${APP_CUSTOMER_NAME}"');
            expect(intro).not.toContain('$(^Name)');
            expect(intro).toContain('Unsigned local test build');
            const main = await fs.readFile(path.join(tempDir, 'src', 'main.ts'), 'utf8');
            expect(main).toContain('APP_DISPLAY_NAME: "Cepheus"');
            expect(main).toContain('WINDOW_TITLE: "Cepheus"');
            const splash = await fs.readFile(path.join(tempDir, 'src', 'splash.html'), 'utf8');
            expect(splash).toContain('<title>Cepheus</title>');
        });

        it('keeps legacy identity continuous while branding Windows product metadata and installer filename', async () => {
            const identity = (pkg: any) => ({
                name: pkg.name,
                appId: pkg.build.appId,
                productName: pkg.build.productName,
                productFilename: pkg.build.productName,
                nsisGuid: pkg.build.nsis.guid,
                executableName: pkg.build.win.executableName,
                installRoot: pkg.build.productName,
                userDataProfile: pkg.name,
                updateProvider: pkg.build.publish,
            });
            await generateWith({
                app_name: 'vrooli-onboarding',
                app_display_name: 'Vrooli Onboarding',
                app_id: 'com.vrooli.vrooli-onboarding',
                scenario_name: 'vrooli-onboarding',
            });
            const legacyPkg = await fs.readJSON(path.join(tempDir, 'package.json'));
            const legacyIdentity = identity(legacyPkg);
            expect(legacyIdentity.nsisGuid).toBeUndefined();
            expect(await fs.pathExists(path.join(tempDir, 'scripts', 'windows-branding.cjs'))).toBe(false);

            await generateWith({
                app_name: 'vrooli-onboarding',
                app_display_name: 'Vrooli Onboarding',
                customer_display_name: 'Cepheus',
                app_id: 'com.vrooli.vrooli-onboarding',
                scenario_name: 'vrooli-onboarding',
            });
            const brandedPkg = await fs.readJSON(path.join(tempDir, 'package.json'));
            expect(identity(brandedPkg)).toEqual(legacyIdentity);
            expect(brandedPkg.build.nsis.guid).toBeUndefined();
            expect(brandedPkg.build.nsis.artifactName).toBe('Cepheus Setup ${version}.${ext}');

            const appInfo = {
                id: 'com.vrooli.vrooli-onboarding',
                name: 'vrooli-onboarding-desktop',
                productName: 'Vrooli Onboarding',
                sanitizedProductName: 'Vrooli Onboarding',
                productFilename: 'Vrooli Onboarding',
                updaterCacheDirName: 'vrooli-onboarding-desktop-updater',
            };
            const hook = require(path.join(tempDir, 'scripts', 'windows-branding.cjs'));
            const context = { electronPlatformName: 'win32', packager: { appInfo } };
            await hook.default(context);
            expect(appInfo).toEqual({
                id: 'com.vrooli.vrooli-onboarding',
                name: 'vrooli-onboarding-desktop',
                productName: 'Cepheus',
                description: 'Cepheus',
                sanitizedProductName: 'Cepheus',
                productFilename: 'Vrooli Onboarding',
                updaterCacheDirName: 'vrooli-onboarding-desktop-updater',
            });

            const linuxAppInfo = { ...appInfo, productName: 'Vrooli Onboarding', sanitizedProductName: 'Vrooli Onboarding' };
            await hook.default({ electronPlatformName: 'linux', packager: { appInfo: linuxAppInfo } });
            expect(linuxAppInfo).toEqual({ ...appInfo, productName: 'Vrooli Onboarding', sanitizedProductName: 'Vrooli Onboarding' });
        });

        it('leaves Linux and macOS generation untouched by the Windows branding hook', async () => {
            for (const platform of ['linux', 'darwin-arm64']) {
                await generateWith({ customer_display_name: 'Cepheus', platforms: [platform] });
                const pkg = await fs.readJSON(path.join(tempDir, 'package.json'));
                expect(pkg.build.beforePack).toBeNull();
                expect(pkg.build.nsis.artifactName).toBeUndefined();
                expect(pkg.build.win.executableName).toBeUndefined();
                expect(await fs.pathExists(path.join(tempDir, 'scripts', 'windows-branding.cjs'))).toBe(false);
            }
        });

        it('sanitizes the Windows installer filename without changing the version resource name', async () => {
            await generateWith({ customer_display_name: 'Cepheus: Beta' });
            const pkg = await fs.readJSON(path.join(tempDir, 'package.json'));
            expect(pkg.build.productName).toBe('Test App');
            expect(pkg.build.nsis.artifactName).toBe('Cepheus Beta Setup ${version}.${ext}');
            const hook = require(path.join(tempDir, 'scripts', 'windows-branding.cjs'));
            const appInfo = { productName: 'Test App', sanitizedProductName: 'Test App', productFilename: 'Test App' };
            await hook.default({ electronPlatformName: 'win32', packager: { appInfo } });
            expect(appInfo).toEqual({
                productName: 'Cepheus: Beta',
                description: 'Cepheus: Beta',
                sanitizedProductName: 'Cepheus Beta',
                productFilename: 'Test App',
            });
        });

        it('uses the generated customer label in the license heading as well', async () => {
            await generateWith({
                app_display_name: 'Vrooli Onboarding',
                customer_display_name: 'Cepheus',
                license: 'MIT',
                license_text: 'Approved publisher notice\n',
                license_provenance: { status: 'matched', reason: 'matched' },
            });
            const license = await fs.readFile(path.join(tempDir, 'scripts', 'setup-license.nsh'), 'utf8');
            expect(license).toContain('StrCpy $1 "Set up ${APP_CUSTOMER_NAME}"');
            expect(license).not.toContain('$(^Name)');
            expect(license).not.toContain('Set up Vrooli Onboarding');
            const installer = await fs.readFile(path.join(tempDir, 'scripts', 'installer.nsh'), 'utf8');
            expect(installer).toContain('!define APP_CUSTOMER_NAME "Cepheus"');
            expect(await fs.pathExists(path.join(tempDir, 'scripts', 'setup-intro.nsh'))).toBe(false);
        });

        it('escapes display names for installer and package JSON and rejects unsafe values', () => {
            const values = (new DesktopTemplateGenerator(createMinimalConfig({
                customer_display_name: 'Cepheus $INSTDIR $(^Name) $&',
            })) as any).buildTemplateVariables({});
            expect(values.APP_PRODUCT_NAME).toBe('Test App');
            expect(values.APP_DISPLAY_NAME).toBe('Cepheus $INSTDIR $(^Name) $&');
            expect(values.NSIS_DISPLAY_NAME_DEFINE).toContain('!define APP_CUSTOMER_NAME "Cepheus $$INSTDIR $$(^Name) $$&"');
            expect(values.NSIS_DISPLAY_NAME_DEFINE).toContain('!define PRODUCT_NAME "${APP_CUSTOMER_NAME}"');
            expect(values.NSIS_DISPLAY_NAME_DEFINE).not.toContain('"Cepheus $INSTDIR');
            expect(values.NSIS_DISPLAY_PROPERTIES).toContain('"shortcutName": "Cepheus $INSTDIR $(^Name) $&"');
            expect(values.NSIS_DISPLAY_PROPERTIES).toContain('"uninstallDisplayName": "Cepheus $INSTDIR $(^Name) $&"');
            for (const [invalid, expected] of [
                ['   ', 'must not be blank'],
                ['Cepheus\nNext', 'single line'],
                ['Cepheus "Next"', 'single line'],
                ['Cepheus {{VERSION}}', 'single line'],
                ['C'.repeat(65), 'at most 64'],
            ] as const) {
                expect(() => new DesktopTemplateGenerator(createMinimalConfig({
                    customer_display_name: invalid,
                }))).toThrow(expected);
            }
        });
    });
});
