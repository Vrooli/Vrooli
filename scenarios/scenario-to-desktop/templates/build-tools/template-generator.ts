#!/usr/bin/env node

/**
 * Desktop Application Template Generator
 * Part of scenario-to-desktop system
 * 
 * This script generates desktop applications from templates and configuration.
 */

import * as fs from 'fs/promises';
import { existsSync } from 'fs';
import * as path from 'path';
import { execSync } from 'child_process';
import { NativeExtension, validateNativeExtension } from './native-extension';

import {
    DEFAULT_SPLASH_PALETTE,
    normalizeSplashColor,
    splashPaletteErrors,
} from './config-validator';

interface DesktopConfig {
    // Application identity (matching Go JSON tags)
    app_name: string;
    app_display_name: string;
    customer_display_name?: string;
    app_description: string;
    version: string;
    author: string;
    author_email?: string;
    homepage?: string;
    icon?: string;
    license: string;
    license_text?: string;
    license_provenance?: {
        status?: 'matched' | 'missing' | 'ambiguous' | 'invalid';
        reason?: string;
        notice?: { origin?: string; sha256?: string; bytes?: number };
        declarations?: Array<{ source?: string; value?: string }>;
    };
    app_id: string;
    app_url?: string;

    // Server configuration
    server_type: 'node' | 'static' | 'external' | 'executable';
    server_port?: number;
    server_path: string;
    api_endpoint: string;
    scenario_dist_path?: string;
    deployment_mode?: 'external-server' | 'cloud-api' | 'bundled';
    distribution_channel?: 'direct' | 'apple-store' | 'google-play' | 'microsoft-store';
    scenario_name?: string;
    auto_manage_vrooli?: boolean;
    auto_manage_tier1?: boolean; // Legacy alias from early builds
    proxy_url?: string;
    vrooli_binary_path?: string;
    bundle_runtime_root?: string;
    bundle_ipc?: {
        host?: string;
        port?: number;
        auth_token_path?: string;
    };
    bundle_ui_service_id?: string;
    bundle_ui_port_name?: string;
    bundle_telemetry_upload_url?: string;

    // Auth configuration
    lpbs_url?: string; // Vrooli platform URL for auth (defaults to https://vrooli.com)

    // Template configuration
    framework: 'electron';
    strategy_id?: string;
    optimization_profile?: {
        shared_runtime_readiness: boolean;
        secure_custom_scheme_ui: boolean;
        v8_snapshot_code_cache: boolean;
        electron_fuses: boolean;
    };
    template_type: 'basic' | 'universal' | 'advanced' | 'kiosk' | 'multi_window';

    native_extension?: NativeExtension;

    // Features
    features: {
        splash?: boolean;
        systemTray?: boolean;
        autoUpdater?: boolean;
        devTools?: boolean;
        singleInstance?: boolean;
        [key: string]: any;
    };

    // Window configuration
    window: {
        width?: number;
        height?: number;
        background?: string;
        [key: string]: any;
    };

    // Platform targets
    platforms: string[]; // OS names or concrete targets, e.g. darwin-arm64.

    // Output configuration
    output_path: string;
    
    // Styling (for splash, etc.)
    styling?: {
        // Derived from the assets staged by the generation service.
        splashArtwork?: boolean;
        splashBackgroundStart?: string;
        splashBackgroundEnd?: string;
        splashTextColor?: string;
        splashAccentColor?: string;
        [key: string]: any;
    };

    // Update/publish configuration
    update_config?: {
        // Update channel: dev, beta, or stable
        channel?: 'dev' | 'beta' | 'stable';
        // Provider type: github, generic (self-hosted), or none
        provider?: 'github' | 'generic' | 'none';
        // For GitHub provider
        github?: {
            owner: string;
            repo: string;
            private?: boolean;
            token?: string; // GH_TOKEN env var name, not actual token
        };
        // For generic (self-hosted) provider
        generic?: {
            url: string; // Base URL for update server
            channel_path?: string; // e.g., "/{channel}" to append channel to URL
        };
        // Whether to enable auto-update on startup
        auto_check?: boolean;
    };

    // Signing configuration is prepared by the Go signing owner. The Linux
    // hook is referenced here so electron-builder actually executes the
    // generated detached-signature step.
    code_signing?: {
        enabled?: boolean;
        windows?: Record<string, unknown>;
        linux?: {
            gpg_key_id?: string;
        };
    };

    // Port configuration for all service ports
    // Key is the port name (e.g., "api", "ui", "websocket")
    // Value includes env_var and default port
    ports?: Record<string, {
        env_var: string;
        port: number;
        description?: string;
    }>;
}

interface TemplateFile {
    sourcePath: string;
    targetPath: string;
    isTemplate: boolean;
}

function nsisString(value: string): string {
    return value
        .replace(/\r\n?/g, '\n')
        .split('$').join('$$')
        .split('"').join('$\\"')
        .split('\n').join('$\\r$\\n');
}

function sanitizeWindowsFileStem(value: string): string {
    const sanitized = value
        .replace(/[\/?<>\\:*|"]/g, '')
        .replace(/[\u0000-\u001f\u0080-\u009f]/g, '')
        .replace(/^\.+$/, '')
        .replace(/^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$/i, '')
        .replace(/[. ]+$/g, '');
    return sanitized || 'app';
}

class DesktopTemplateGenerator {
    private config: DesktopConfig;
    private templateBasePath: string;
    private outputPath: string;
    
    constructor(config: DesktopConfig) {
        const strategyID = config.strategy_id || 'electron-sidecar';
        if (strategyID !== 'electron-sidecar' && strategyID !== 'electron-optimized') {
            throw new Error(`Unsupported packaging strategy: ${strategyID}`);
        }
        if (strategyID === 'electron-optimized' && (!config.optimization_profile || !Object.values(config.optimization_profile).some(Boolean))) {
            throw new Error('electron-optimized requires at least one explicit optimization toggle');
        }
        if (strategyID === 'electron-sidecar' && config.optimization_profile && Object.values(config.optimization_profile).some(Boolean)) {
            throw new Error('optimization toggles require the electron-optimized strategy');
        }
        config.strategy_id = strategyID;
        validateNativeExtension(config.native_extension, config.framework, config.platforms);
        this.config = config;
        this.resolveCustomerDisplayName();
        // Source tests run from build-tools/, while packaged invocations run
        // from build-tools/dist/. Resolve the canonical template root in both.
        const templateRoots = [path.resolve(__dirname, '..'), path.resolve(__dirname, '../..')];
        const templateRoot = templateRoots.find((candidate) => existsSync(path.join(candidate, 'vanilla', 'main.ts')));
        if (!templateRoot) {
            throw new Error(`Unable to locate canonical desktop templates from ${__dirname}`);
        }
        this.templateBasePath = templateRoot;

        // Determine output path - default to standard platforms/electron/ location
        let outputPath: string;

        if (!config.output_path || config.output_path === '') {
            // Use standard location: <vrooli-root>/scenarios/<scenario-name>/platforms/electron/
            const vrooliRoot = process.env.VROOLI_ROOT || path.resolve(__dirname, '../../../../../');
            outputPath = path.join(
                vrooliRoot,
                'scenarios',
                config.app_name,
                'platforms',
                (strategyID === 'electron-sidecar' ? 'electron' : strategyID)
            );
            console.log(`📁 Using standard location: ${outputPath}`);
        } else {
            // Validate and sanitize user-provided output path to prevent path traversal
            const resolvedPath = path.resolve(config.output_path);
            const normalizedPath = path.normalize(resolvedPath);

            // Ensure the path doesn't contain traversal patterns after normalization
            if (normalizedPath.includes('..')) {
                throw new Error('Invalid output path: path traversal detected');
            }

            outputPath = normalizedPath;
        }

        this.outputPath = outputPath;
    }

    private hasCustomerDisplayName(): boolean {
        return typeof this.config.customer_display_name === 'string' && this.config.customer_display_name.trim() !== '';
    }

    private targetsWindows(): boolean {
        const platforms = this.config.platforms;
        if (!platforms || platforms.length === 0) return true;
        return platforms.some(platform => /^(?:win|windows)(?:32|64)?(?:[-_]|$)/i.test(platform));
    }

    private resolveWindowsCustomerBrand(): { productName: string; fileStem: string } | null {
        if (!this.hasCustomerDisplayName() || !this.targetsWindows()) return null;
        const productName = this.resolveCustomerDisplayName();
        return { productName, fileStem: sanitizeWindowsFileStem(productName) };
    }

    private resolveCustomerDisplayName(): string {
        const raw = this.config.customer_display_name;
        if (raw === undefined || raw === '') {
            return this.config.app_display_name;
        }
        if (typeof raw !== 'string') {
            throw new Error('customer_display_name must be a string');
        }
        const trimmed = raw.trim();
        if (!trimmed) {
            throw new Error('customer_display_name must not be blank');
        }
        if ([...trimmed].length > 64) {
            throw new Error('customer_display_name must be at most 64 characters');
        }
        if (/[\u0000-\u001f\u007f"\\{}]/.test(trimmed)) {
            throw new Error('customer_display_name must be a single line without quotes, backslashes or braces');
        }
        return trimmed;
    }

    private approvedLicenseNotice(): string | null {
        return typeof this.config.license_text === 'string' && this.config.license_text.length > 0
            ? this.config.license_text
            : null;
    }

    private licenseEvidenceFailure(): string | null {
        const notice = this.approvedLicenseNotice();
        const provenance = this.config.license_provenance;
        const status = typeof provenance?.status === 'string' ? provenance.status : '';
        if (status === 'matched' && !notice) {
            return 'Matched license provenance requires approved license notice bytes.';
        }
        if (status && status !== 'matched' && notice) {
            return `License provenance is ${status}; refusing to present unmatched notice bytes as approved.`;
        }
        if (!notice) {
            if (this.config.code_signing?.enabled === true) {
                return 'Signing requires matched license provenance and an approved license notice.';
            }
            const channel = this.config.distribution_channel;
            if (channel && channel !== 'direct') {
                return `${channel} distribution requires matched license provenance and an approved license notice.`;
            }
        }
        return null;
    }

    private buildLicenseIntroBody(): string {
        const scenario = this.config.scenario_name || this.config.app_name || 'this scenario';
        const lines = [
            'Unsigned local test build',
            `This test build was prepared from the ${scenario} scenario for local testing only. No approved license notice is included, and it is not a public release.`,
            'Continue to select who can use the app and where to install it.',
        ];
        return lines.join('\n\n');
    }
    
    async generate(): Promise<void> {
        console.log(`🚀 Generating desktop application: ${this.config.app_display_name}`);
        console.log(`📁 Output directory: ${this.outputPath}`);
        console.log(`🎨 Template type: ${this.config.template_type}`);
        console.log(`⚡ Framework: ${this.config.framework}`);
        
        try {
            const licenseFailure = this.licenseEvidenceFailure();
            if (licenseFailure) {
                throw new Error(licenseFailure);
            }
            // Load template configuration
            const templateConfig = await this.loadTemplateConfig();
            
            // Create output directory
            await this.ensureOutputDirectory();
            
            // Copy and process template files
            await this.processTemplateFiles(templateConfig);
            
            // Generate additional files based on template
            await this.generateAdditionalFiles(templateConfig);
            
            // Create assets directory and icons
            await this.setupAssets();

            // Copy UI dist files if scenario_dist_path is provided
            await this.copyUIDistFiles();

            // Install dependencies
            await this.installDependencies();
            
            console.log(`✅ Desktop application generated successfully!`);
            console.log(`📝 Next steps:`);
            console.log(`   cd ${this.outputPath}`);
            console.log(`   npm run dev`);
            
        } catch (error) {
            console.error(`❌ Failed to generate desktop application:`, error);
            throw error;
        }
    }
    
    private async loadTemplateConfig(): Promise<any> {
        // Map template types to actual filenames
        const templateFiles: Record<string, string> = {
            'basic': 'universal-app.json',        // 'basic' is an alias for 'universal'
            'universal': 'universal-app.json',    // Default universal template
            'advanced': 'advanced-app.json',
            'multi_window': 'multi-window.json',
            'kiosk': 'kiosk-mode.json'
        };

        const filename = templateFiles[this.config.template_type];
        if (!filename) {
            throw new Error(`Invalid template type: ${this.config.template_type}`);
        }

        const templateConfigPath = path.join(
            this.templateBasePath,
            'advanced',
            filename
        );

        try {
            const configContent = await fs.readFile(templateConfigPath, 'utf-8');
            const config = JSON.parse(configContent);
            config.strategy_id = this.config.strategy_id;
            config.optimization_profile = this.config.optimization_profile || {
                shared_runtime_readiness: false,
                secure_custom_scheme_ui: false,
                v8_snapshot_code_cache: false,
                electron_fuses: false,
            };
            return config;
        } catch (error) {
            throw new Error(`Failed to load template configuration: ${templateConfigPath}`);
        }
    }
    
    private async ensureOutputDirectory(): Promise<void> {
        try {
            await fs.access(this.outputPath);
            console.log(`⚠️  Output directory exists: ${this.outputPath}`);
        } catch {
            await fs.mkdir(this.outputPath, { recursive: true });
            console.log(`📁 Created output directory: ${this.outputPath}`);
        }
    }
    
    private async processTemplateFiles(templateConfig: any): Promise<void> {
        const strategyPath = path.join(this.templateBasePath, 'strategies', templateConfig.strategy_id || 'electron-sidecar');
        const canonicalPath = path.join(this.templateBasePath, 'vanilla');
        const files = await this.getTemplateFiles(canonicalPath, canonicalPath);
        if (existsSync(strategyPath)) {
            files.push(...await this.getTemplateFiles(strategyPath, strategyPath));
        }
        
        for (const file of files) {
            await this.processTemplateFile(file, templateConfig);
        }

        await fs.rm(path.join(
            this.outputPath,
            'scripts',
            this.approvedLicenseNotice() !== null ? 'setup-intro.nsh' : 'setup-license.nsh',
        ), { force: true });

        if (this.config.optimization_profile?.v8_snapshot_code_cache !== true) {
            // These outputs are conditional generated files. Remove them when a
            // destination is regenerated with the snapshot toggle disabled.
            await fs.rm(path.join(this.outputPath, 'scripts/build-v8-snapshot.js'), { force: true });
            await fs.rm(path.join(this.outputPath, 'scripts/v8-startup-snapshot.js'), { force: true });
            await fs.rm(path.join(this.outputPath, 'snapshot-output'), { recursive: true, force: true });
        }
    }
    
    private async getTemplateFiles(dirPath: string, strategyRoot: string = dirPath): Promise<TemplateFile[]> {
        const files: TemplateFile[] = [];
        let entries;
        try {
            entries = await fs.readdir(dirPath, { withFileTypes: true });
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === 'ENOENT') return files;
            throw error;
        }

        // Files that are dev-only and should NOT be copied to generated projects.
        // These files exist in templates/vanilla/ for developing and testing the template itself,
        // but generated desktop apps don't need them - they get their own configs via generation.
        const devOnlyFiles = new Set([
            'package.json',        // Dev-only package (distinct from package.json.template)
            'package-lock.json',   // npm owns the app's lock for the rendered manifest.
            'tsconfig.dev.json',   // Dev-only tsconfig for template development (uses rootDir: ".")
            'vitest.config.ts',    // Dev-only test config for template module unit tests
            'eslint.config.js',    // Dev-only ESLint config
            '.gitignore',          // Templates have their own gitignore; generated projects get one via generateGitIgnore()
        ]);

        // Directories that are dev-only and should NOT be copied to generated projects.
        // These exist in templates/vanilla/ for development purposes only.
        const devOnlyDirs = new Set([
            'node_modules',        // Never copy node_modules - generated apps run npm install
            '__tests__',           // Test directories are dev-only (unit tests for template modules)
            'test-utils',          // Shared test mocks - only needed for template development
            'examples',            // Example code for template developers, not needed in production
        ]);

        for (const entry of entries) {
            const fullPath = path.join(dirPath, entry.name);

            if (entry.isDirectory()) {
                // Skip dev-only directories
                if (devOnlyDirs.has(entry.name)) {
                    continue;
                }
                const subFiles = await this.getTemplateFiles(fullPath, strategyRoot);
                files.push(...subFiles);
            } else {
                // Skip dev-only files at the root of vanilla/
                const relativePath = path.relative(strategyRoot, fullPath);
                if (devOnlyFiles.has(entry.name) && !relativePath.includes(path.sep)) {
                    continue;
                }

                const normalizedRelative = relativePath.split(path.sep).join('/');
                const approvedNotice = this.approvedLicenseNotice() !== null;
                if ((normalizedRelative === 'scripts/setup-license.nsh' && !approvedNotice)
                    || (normalizedRelative === 'scripts/setup-intro.nsh' && approvedNotice)) {
                    continue;
                }

                let targetPath = entry.name.endsWith('.template')
                    ? relativePath.replace('.template', '')
                    : relativePath;

                // CRITICAL: The 'bundle/' directory has a naming collision:
                // - templates/vanilla/bundle/ contains TypeScript code for bundle validation
                // - The actual bundle payload (created by bundle stage) is also at bundle/
                // To avoid collision, redirect bundle module files directly to src/bundle/.
                // This keeps the actual bundle payload at root level where electron-builder expects it.
                if (targetPath.startsWith('bundle' + path.sep) || targetPath.startsWith('bundle/')) {
                    targetPath = path.join('src', targetPath);
                }

                // Determine if file should be processed as template
                // Always process: .template files, and common code/config files that may contain variables
                const templateExtensions = ['.ts', '.js', '.json', '.html', '.md', '.yml', '.yaml', '.xml', '.sh', '.nsh'];
                const isTemplateByExtension = templateExtensions.some(ext => entry.name.endsWith(ext));
                const isTemplateByName = entry.name.includes('.template') || entry.name.includes('{{');

                const isSnapshotAsset = ['scripts/build-v8-snapshot.js', 'scripts/v8-startup-snapshot.js'].includes(targetPath);
                if (isSnapshotAsset && this.config.optimization_profile?.v8_snapshot_code_cache !== true) continue;
                files.push({
                    sourcePath: fullPath,
                    targetPath,
                    isTemplate: isTemplateByName || isTemplateByExtension
                });
            }
        }
        
        return files;
    }
    
    private async processTemplateFile(file: TemplateFile, templateConfig: any): Promise<void> {
        const targetPath = path.join(this.outputPath, file.targetPath);
        const targetDir = path.dirname(targetPath);
        
        // Ensure target directory exists
        await fs.mkdir(targetDir, { recursive: true });
        
        let content = await fs.readFile(file.sourcePath, 'utf-8');
        
        if (file.isTemplate) {
            content = await this.processTemplateContent(content, templateConfig);
        }

        const unresolved = [...content.matchAll(/\{\{[A-Z0-9_]+\}\}/g)].map(match => match[0]);
        if (unresolved.length > 0) {
            throw new Error(`unresolved template token(s) in ${file.targetPath}: ${[...new Set(unresolved)].join(', ')}`);
        }
        if (file.targetPath.endsWith('.json')) {
            try {
                JSON.parse(content);
            } catch (error) {
                throw new Error(`invalid JSON generated for ${file.targetPath}: ${error instanceof Error ? error.message : String(error)}`);
            }
        }
        
        await fs.writeFile(targetPath, content);
        console.log(`📄 Processed: ${file.targetPath}`);
    }
    
    private async processTemplateContent(content: string, templateConfig: any): Promise<string> {
        const variables = this.buildTemplateVariables(templateConfig);
        
        // Substitute once. A product name is data, even if it includes $& or a token.
        return content.replace(/\{\{([A-Z0-9_]+)\}\}/g, (token, key) =>
            Object.prototype.hasOwnProperty.call(variables, key) ? String(variables[key]) : token);
    }
    
    private buildTemplateVariables(templateConfig: any): Record<string, any> {
        const currentYear = new Date().getFullYear();
        // A cross-build must not claim a second architecture whose service
        // binaries were never staged. Keep both for unspecified Mac targets.
        const mac = new Set((this.config.platforms ?? []).flatMap(target => {
            const match = /^(?:darwin|mac|macos)-(arm64|amd64|x64)$/.exec(target);
            return match ? [match[1] === 'arm64' ? 'arm64' : 'x64'] : [];
        }));
        const templateVariables = templateConfig.template_variables ?? {};
        const channel = this.config.distribution_channel === undefined ? 'direct' : this.config.distribution_channel;
        if (!['direct', 'apple-store', 'google-play', 'microsoft-store'].includes(channel)) {
            throw new Error('Unsupported desktop distribution channel');
        }
        
        const color = (explicit: unknown, fromTemplate: unknown, fallback: string) =>
            normalizeSplashColor(explicit) ?? normalizeSplashColor(fromTemplate) ?? fallback;
        const candidatePalette = {
            splashBackgroundStart: color(this.config.styling?.splashBackgroundStart, templateVariables.SPLASH_BACKGROUND_START, DEFAULT_SPLASH_PALETTE.splashBackgroundStart),
            splashBackgroundEnd: color(this.config.styling?.splashBackgroundEnd, templateVariables.SPLASH_BACKGROUND_END, DEFAULT_SPLASH_PALETTE.splashBackgroundEnd),
            splashTextColor: color(this.config.styling?.splashTextColor, templateVariables.SPLASH_TEXT_COLOR, DEFAULT_SPLASH_PALETTE.splashTextColor),
            splashAccentColor: color(this.config.styling?.splashAccentColor, templateVariables.SPLASH_ACCENT_COLOR, DEFAULT_SPLASH_PALETTE.splashAccentColor),
        };
        const templatePalette = {
            splashBackgroundStart: color(undefined, templateVariables.SPLASH_BACKGROUND_START, DEFAULT_SPLASH_PALETTE.splashBackgroundStart),
            splashBackgroundEnd: color(undefined, templateVariables.SPLASH_BACKGROUND_END, DEFAULT_SPLASH_PALETTE.splashBackgroundEnd),
            splashTextColor: color(undefined, templateVariables.SPLASH_TEXT_COLOR, DEFAULT_SPLASH_PALETTE.splashTextColor),
            splashAccentColor: color(undefined, templateVariables.SPLASH_ACCENT_COLOR, DEFAULT_SPLASH_PALETTE.splashAccentColor),
        };
        const candidateErrors = splashPaletteErrors(candidatePalette);
        const palette = candidateErrors.length === 0
            ? candidatePalette
            : splashPaletteErrors(templatePalette).length === 0
                ? templatePalette
                : { ...DEFAULT_SPLASH_PALETTE };
        if (candidateErrors.length > 0) {
            console.warn(`[template-generator] WARNING: splash styling is not readable: ${candidateErrors.join('; ')}. Using the shared palette.`);
        }
        const artwork = this.config.styling?.splashArtwork === true;
        const customerDisplayName = this.resolveCustomerDisplayName();
        const hasCustomerDisplayName = this.hasCustomerDisplayName();
        const windowsBrand = this.resolveWindowsCustomerBrand();
        const snapshotBeforePack = this.config.optimization_profile?.v8_snapshot_code_cache === true
            ? 'scripts/build-v8-snapshot.js'
            : null;
        const beforePackHook = windowsBrand ? 'scripts/windows-branding.cjs' : snapshotBeforePack;
        const nsisCustomerDisplayName = customerDisplayName && String(customerDisplayName).trim() !== ''
            ? String(customerDisplayName)
            : String(this.config.app_name || 'this app');
        const nsisCustomerLabel = [
            '!ifdef APP_CUSTOMER_NAME',
            '!undef APP_CUSTOMER_NAME',
            '!endif',
            `!define APP_CUSTOMER_NAME "${nsisString(nsisCustomerDisplayName)}"`,
        ].join('\n');
        const nsisDisplayNameDefine = hasCustomerDisplayName
            ? [
                nsisCustomerLabel,
                '!ifdef PRODUCT_NAME',
                '!undef PRODUCT_NAME',
                '!endif',
                '!define PRODUCT_NAME "${APP_CUSTOMER_NAME}"',
            ].join('\n')
            : nsisCustomerLabel;
        const variables: Record<string, any> = {
            // Keep template-only capabilities, while derived identity/security
            // values below remain authoritative. Configurable presentation
            // fields use explicit caller > selected template > safe fallback.
            ...templateVariables,
            MAC_ARCHITECTURES: JSON.stringify(mac.size ? [...mac] : ['x64', 'arm64']),
            MAC_USAGE_DESCRIPTIONS: JSON.stringify(this.config.features?.microphone === true || this.config.scenario_name === 'portal'
                ? { NSMicrophoneUsageDescription: 'Use the microphone for voice commands and dictation when you start voice input.' }
                : {}),
            NATIVE_EXTENSION_CONFIG: JSON.stringify(JSON.stringify(this.config.native_extension ?? null)).slice(1, -1),
            // Basic app info. APP_PRODUCT_NAME is the stable internal identity;
            // APP_DISPLAY_NAME is the customer-facing name.
            APP_NAME: this.config.app_name,
            APP_PRODUCT_NAME: this.config.app_display_name,
            APP_DISPLAY_NAME: customerDisplayName,
            // One generated, escaped NSIS label for every customer-facing
            // heading. PRODUCT_NAME is only aliased when a scenario display
            // name differs, preserving the legacy no-displayName default.
            NSIS_DISPLAY_NAME_DEFINE: nsisDisplayNameDefine,
            NSIS_DISPLAY_PROPERTIES: hasCustomerDisplayName
                ? `,\n      "shortcutName": ${JSON.stringify(customerDisplayName)},\n      "uninstallDisplayName": ${JSON.stringify(customerDisplayName)}`
                : '',
            NSIS_ARTIFACT_PROPERTY: windowsBrand
                ? `,\n      "artifactName": ${JSON.stringify(`${windowsBrand.fileStem} Setup \${version}.\${ext}`)}`
                : '',
            APP_DESCRIPTION: this.config.app_description,
            VERSION: this.config.version,
            PACKAGING_STRATEGY: this.config.strategy_id || 'electron-sidecar',
            AUTHOR: this.config.author,
            AUTHOR_EMAIL: this.config.author_email || 'noreply@vrooli.com',
            HOMEPAGE: this.config.homepage || this.config.app_url || 'https://vrooli.com',
            LICENSE: this.config.license || '',
            PACKAGE_LICENSE_PROPERTY: this.approvedLicenseNotice() !== null && this.config.license
                ? `\n  "license": ${JSON.stringify(this.config.license)},`
                : '',
            NSIS_LICENSE_PROPERTY: this.approvedLicenseNotice() !== null
                ? ',\n      "license": "assets/license.txt"'
                : ',\n      "license": null',
            INSTALLER_PRESENTATION_INCLUDE: this.approvedLicenseNotice() !== null
                ? '!include "${__FILEDIR__}/setup-license.nsh"'
                : '!include "${__FILEDIR__}/setup-intro.nsh"',
            INSTALLER_INTRO_BODY: this.approvedLicenseNotice() !== null
                ? ''
                : nsisString(this.buildLicenseIntroBody()),
            APP_ID: this.config.app_id,
            APP_URL: this.config.app_url || '',
            YEAR: currentYear,
            
            // Server config
            SERVER_TYPE: this.config.server_type,
            SERVER_PORT: this.config.server_port || 3000,
            SERVER_PATH: this.config.server_path,
            API_ENDPOINT: this.config.api_endpoint,
            SCENARIO_DIST_PATH: this.config.scenario_dist_path || '../ui/dist',
            DEPLOYMENT_MODE: this.config.deployment_mode || 'external-server',
            DISTRIBUTION_CHANNEL: channel,
            SCENARIO_NAME: this.config.scenario_name || this.config.app_name,
            AUTO_MANAGE_VROOLI: this.config.auto_manage_vrooli === true || this.config.auto_manage_tier1 === true,
            VROOLI_BINARY_PATH: this.config.vrooli_binary_path || 'vrooli',

            // Bundled runtime metadata
            BUNDLED_RUNTIME_SUPPORTED: this.config.deployment_mode === 'bundled',
            BUNDLED_RUNTIME_ROOT: this.config.bundle_runtime_root || 'bundle',
            BUNDLED_RUNTIME_IPC_HOST: this.config.bundle_ipc?.host || '127.0.0.1',
            // No BUNDLED_RUNTIME_IPC_PORT: baking a port here turned a bundle's
            // "0 = allocate" declaration into a fixed number. The staged bundle
            // manifest carries the declaration; the runtime publishes the result.
            // CRITICAL: Token path must match bundle.json exactly!
            // If bundle_ipc.auth_token_path is not provided, we use a default.
            // This default MUST match what the runtime creates, or the desktop app will timeout.
            BUNDLED_RUNTIME_TOKEN_PATH: (() => {
                const tokenPath = this.config.bundle_ipc?.auth_token_path || 'runtime/auth-token';
                if (this.config.deployment_mode === 'bundled') {
                    const source = this.config.bundle_ipc?.auth_token_path ? 'bundle.json' : 'default';
                    console.log(`🔑 Token path: ${tokenPath} (source: ${source})`);
                    if (!this.config.bundle_ipc?.auth_token_path) {
                        console.warn(`⚠️  Using default token path - ensure runtime uses same path or bundled mode may fail!`);
                    }
                }
                return tokenPath;
            })(),
            BUNDLED_RUNTIME_UI_SERVICE: this.config.bundle_ui_service_id || '',
            BUNDLED_RUNTIME_UI_PORT_NAME: this.config.bundle_ui_port_name || 'http',
            BUNDLED_RUNTIME_TELEMETRY_UPLOAD_URL: this.config.bundle_telemetry_upload_url || '',
            OPT_SHARED_RUNTIME_READINESS: this.config.optimization_profile?.shared_runtime_readiness === true,
            OPT_SECURE_CUSTOM_SCHEME_UI: this.config.optimization_profile?.secure_custom_scheme_ui === true,
            OPT_V8_SNAPSHOT_CODE_CACHE: this.config.optimization_profile?.v8_snapshot_code_cache === true,
            OPT_ELECTRON_FUSES: this.config.optimization_profile?.electron_fuses === true,
            ELECTRON_FUSES: JSON.stringify(this.config.optimization_profile?.electron_fuses === true || this.config.optimization_profile?.v8_snapshot_code_cache === true ? {
                runAsNode: false,
                enableNodeOptionsEnvironmentVariable: false,
                enableNodeCliInspectArguments: false,
                enableEmbeddedAsarIntegrityValidation: true,
                onlyLoadAppFromAsar: true,
                grantFileProtocolExtraPrivileges: false,
                ...(this.config.optimization_profile?.v8_snapshot_code_cache === true ? { loadBrowserProcessSpecificV8Snapshot: true } : {}),
            } : null),
            ELECTRON_MKSNAPSHOT_DEPENDENCY: this.config.optimization_profile?.v8_snapshot_code_cache === true
                ? '"electron-mksnapshot": "44.7.2",'
                : '',
            BEFORE_PACK_HOOK: JSON.stringify(beforePackHook),
            EXTRA_RESOURCES: JSON.stringify([
                { from: this.config.scenario_dist_path || '../ui/dist', to: this.config.scenario_dist_path || '../ui/dist', filter: ['**/*'] },
                ...(this.config.optimization_profile?.v8_snapshot_code_cache === true ? [{ from: 'snapshot-output/browser_v8_context_snapshot.bin', to: 'browser_v8_context_snapshot.bin' }] : []),
            ], null, 2),
            
            // Window config (use optional chaining for safety)
            WINDOW_WIDTH: this.config.window?.width || templateVariables.WINDOW_WIDTH || 1200,
            WINDOW_HEIGHT: this.config.window?.height || templateVariables.WINDOW_HEIGHT || 800,
            WINDOW_BACKGROUND: this.config.window?.background || templateVariables.WINDOW_BACKGROUND || '#f5f5f5',

            // Features (boolean values) (use optional chaining for safety)
            ENABLE_SPLASH: this.config.features?.splash ?? templateVariables.ENABLE_SPLASH ?? true,
            ENABLE_MENU: this.config.features?.menu ?? templateVariables.ENABLE_MENU ?? true,
            ENABLE_SYSTEM_TRAY: this.config.features?.systemTray ?? templateVariables.ENABLE_SYSTEM_TRAY ?? false,
            ENABLE_AUTO_UPDATER: this.config.features?.autoUpdater ?? templateVariables.ENABLE_AUTO_UPDATER ?? true,
            ENABLE_SINGLE_INSTANCE: this.config.features?.singleInstance ?? templateVariables.ENABLE_SINGLE_INSTANCE ?? true,
            ENABLE_DEV_TOOLS: this.config.features?.devTools ?? templateVariables.ENABLE_DEV_TOOLS ?? true,
            
            // Styling
            SPLASH_TITLE: (customerDisplayName || this.config.app_name || 'App').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'),
            SPLASH_ART: artwork ? 'illustrated' : 'standard',
            SPLASH_IMAGE: artwork ? '../assets/splash.png' : '../assets/icon.png',
            // Resource editing belongs to electron-builder even on unsigned test builds.
            WIN_SIGN_EXECUTABLE: Boolean(this.config.code_signing?.enabled && this.config.code_signing.windows),
            SPLASH_BACKGROUND_START: palette.splashBackgroundStart,
            SPLASH_BACKGROUND_END: palette.splashBackgroundEnd,
            SPLASH_TEXT_COLOR: palette.splashTextColor,
            SPLASH_ACCENT_COLOR: palette.splashAccentColor,
            APP_ICON_PATH: 'assets/icon.png',
            
            // Distribution
            PUBLISHER_NAME: this.config.author,
            PUBLISH_CONFIG: JSON.stringify(this.getPublishConfig(), null, 2),

            // Update configuration (default to 'generic' for self-hosted updates)
            // IMPORTANT: UPDATE_PROVIDER must match getPublishConfig() - if publish is null,
            // provider must be "none" to prevent electron-updater from trying to check updates
            // without the app-update.yml file that electron-builder generates.
            UPDATE_CHANNEL: this.config.update_config?.channel || 'stable',
            UPDATE_PROVIDER: this.getEffectiveUpdateProvider(),
            UPDATE_AUTO_CHECK: this.config.update_config?.auto_check ?? false,
            UPDATE_SERVER_URL: this.getUpdateServerUrl(),

            LINUX_ARTIFACT_SIGNER_HOOK: JSON.stringify(
                this.config.code_signing?.enabled && this.config.code_signing.linux
                    ? 'scripts/sign-linux-artifacts.js'
                    : null
            ),

            // Auth configuration
            LPBS_URL: this.config.lpbs_url || 'https://vrooli.com',

            // Port configuration - all ports with env_var names for runtime injection
            // DOC: docs/internal/SEAMS.md#port-environment-seam-feb-2026
            PORTS_CONFIG: JSON.stringify(
                this.buildPortsConfig(),
                null,
                0  // No indentation for minimal output
            ),
        };

        return variables;
    }

    /**
     * Build the PORTS configuration object for template injection.
     * Transforms the config.ports map into a format suitable for main.ts.
     * DOC: docs/internal/SEAMS.md#port-environment-seam
     */
    private buildPortsConfig(): Record<string, { envVar: string; port: number }> {
        const ports = this.config.ports || {};
        const result: Record<string, { envVar: string; port: number }> = {};

        for (const portKey of Object.keys(ports).sort()) {
            const portDef = ports[portKey];
            if (portDef?.env_var) {
                result[portKey] = {
                    envVar: portDef.env_var,
                    port: portDef.port || 0,
                };
            }
        }

        return result;
    }
    
    private getPublishConfig(): any {
        const updateConfig = this.config.update_config;
        // Default to 'generic' (self-hosted) provider for auto-updates
        const provider = updateConfig?.provider || 'generic';
        const channel = updateConfig?.channel || 'stable';

        // If updates are explicitly disabled, return null
        if (provider === 'none') {
            return null;
        }

        // GitHub releases provider
        if (provider === 'github') {
            const github = updateConfig?.github;
            const config: any = {
                provider: "github",
                owner: github?.owner || "your-organization",
                repo: github?.repo || `${this.config.app_name}-desktop`,
                releaseType: channel === 'stable' ? 'release' : 'prerelease',
                channel,
            };

            // Add private repo support if needed
            if (github?.private) {
                config.private = true;
            }

            return config;
        }

        // Generic (self-hosted) update server
        if (provider === 'generic') {
            const generic = updateConfig?.generic;
            const url = generic?.url || '';

            // If no URL configured, emit warning and disable updates
            // This prevents broken update checks at runtime
            if (!url) {
                console.warn('[template-generator] WARNING: Generic update provider without URL configured.');
                console.warn('  Auto-updates disabled. To enable updates, set update_config.generic.url');
                console.warn('  Example: https://your-lpbs.com/api/v1/updates/{app_key}');
                return null;
            }

            // Build full URL with channel
            let fullUrl = url;
            if (generic?.channel_path) {
                fullUrl = url + generic.channel_path.replace('{channel}', channel);
            } else {
                // Default: append channel as path segment
                fullUrl = `${url}/${channel}`;
            }

            return {
                provider: "generic",
                url: fullUrl,
                // Stable uses electron-updater's default latest-<platform>.yml.
                ...(channel === "stable" ? {} : { channel }),
                useMultipleRangeRequest: false, // Better compatibility
            };
        }

        return null;
    }

    /**
     * Returns the effective update provider for the app.
     * This must match getPublishConfig() - if publish config is null (e.g., generic
     * provider without URL), the effective provider is "none" to prevent the app
     * from trying to check for updates without the app-update.yml file.
     */
    private getEffectiveUpdateProvider(): 'github' | 'generic' | 'none' {
        const updateConfig = this.config.update_config;
        const provider = updateConfig?.provider || 'generic';

        // Explicitly disabled
        if (provider === 'none') {
            return 'none';
        }

        // GitHub provider - always valid (electron-builder handles it)
        if (provider === 'github') {
            return 'github';
        }

        // Generic provider - only valid if URL is configured
        if (provider === 'generic') {
            const url = updateConfig?.generic?.url || '';
            if (!url) {
                // No URL = no app-update.yml generated = must disable updates
                return 'none';
            }
            return 'generic';
        }

        // Unknown provider - disable updates for safety
        return 'none';
    }

    private getUpdateServerUrl(): string {
        const updateConfig = this.config.update_config;
        // Default to 'generic' provider (matches getPublishConfig)
        const provider = updateConfig?.provider || 'generic';
        const channel = updateConfig?.channel || 'stable';

        if (provider === 'none') {
            return '';
        }

        if (provider === 'github') {
            const github = updateConfig?.github;
            const owner = github?.owner || 'your-organization';
            const repo = github?.repo || `${this.config.app_name}-desktop`;
            return `https://github.com/${owner}/${repo}/releases`;
        }

        if (provider === 'generic') {
            const generic = updateConfig?.generic;
            const url = generic?.url || '';
            // Return empty if no URL configured (updates effectively disabled)
            if (!url) {
                return '';
            }
            if (generic?.channel_path) {
                return url + generic.channel_path.replace('{channel}', channel);
            }
            return `${url}/${channel}`;
        }

        return '';
    }
    
    private async generateAdditionalFiles(templateConfig: any): Promise<void> {
        if (this.config.native_extension) {
            await fs.writeFile(path.join(this.outputPath, 'native-extension.json'), JSON.stringify({
                ...this.config.native_extension,
                main_entrypoint: 'dist/native/presentation.js',
                renderer_bridge: 'desktopPresentation',
                helper_providers: this.config.native_extension.helper_providers ?? [],
                native_dependencies: [],
            }, null, 2) + '\n');
        }
        // Generate README.md
        await this.generateReadme();
        
        // Generate .gitignore
        await this.generateGitIgnore();
        
        // Generate build scripts
        await this.generateBuildScripts(templateConfig);
        
        // Create src directory structure if needed
        await this.createSourceStructure();
    }
    
    private async generateReadme(): Promise<void> {
        const readme = `# ${this.config.app_display_name}

${this.config.app_description}

## 🚀 Quick Start

### Development
\`\`\`bash
# Install dependencies
npm install

# Start in development mode
npm run dev

# Build TypeScript
npm run build
\`\`\`

### Building for Distribution
\`\`\`bash
# Build for current platform
npm run dist

# Build for all platforms
npm run dist:all
\`\`\`

## 📦 Generated Application Details

- **Framework**: ${this.config.framework}
- **Template**: ${this.config.template_type}
- **Server Type**: ${this.config.server_type}
- **Target Platforms**: ${this.config.platforms.join(', ')}

## 🛠️ Development

This desktop application was generated using **scenario-to-desktop**.

### Project Structure
\`\`\`
${this.config.app_name}-desktop/
├── src/
│   ├── main.ts          # Main Electron process
│   ├── preload.ts       # Renderer bridge
│   └── splash.html      # Splash screen
├── assets/              # Icons and resources
├── dist/                # Built TypeScript
└── dist-electron/       # Final application builds
\`\`\`

### Customization

- **Main Process**: Edit \`src/main.ts\` for window management and native features
- **Preload Script**: Edit \`src/preload.ts\` for secure renderer APIs
- **Startup and installer appearance**: Keep optional desktop.json, splash.png, installerHeader.bmp and installerSidebar.bmp in the scenario's ui/desktop folder. Regenerate through Scenario to Desktop.
- **Build Config**: Edit \`package.json\` build section for distribution settings

${this.licenseReadmeSection()}

---

Generated by [scenario-to-desktop](https://github.com/vrooli/vrooli) v1.0.0
`;

        await fs.writeFile(path.join(this.outputPath, 'README.md'), readme);
        console.log('📄 Generated: README.md');
    }
    
    private licenseReadmeSection(): string {
        const notice = this.approvedLicenseNotice();
        if (!notice) {
            return '## 📝 License\n\nNo approved license notice is included in this private unsigned local test build.';
        }
        const declared = typeof this.config.license === 'string' && this.config.license.trim()
            ? this.config.license.trim()
            : 'Approved publisher notice';
        return `## 📝 License\n\n${declared}\n\nFull approved notice: \`assets/license.txt\`.`;
    }

    private async generateGitIgnore(): Promise<void> {
        const gitignore = `# Dependencies
node_modules/

# Build outputs
dist/
dist-electron/

# Logs
*.log
npm-debug.log*

# OS generated files
.DS_Store
Thumbs.db

# IDE files
.vscode/
.idea/
*.swp
*.swo

# Electron builder
app-update.yml
dev-app-update.yml

# Environment variables
.env
.env.local

# Temporary files
*.tmp
*.temp
`;

        await fs.writeFile(path.join(this.outputPath, '.gitignore'), gitignore);
        console.log('📄 Generated: .gitignore');
    }
    
    private async generateBuildScripts(templateConfig: any): Promise<void> {
        // Create scripts directory
        const scriptsDir = path.join(this.outputPath, 'scripts');
        await fs.mkdir(scriptsDir, { recursive: true });
        
        // Generate notarization script for macOS
        const notarizeScript = `const { notarize } = require('@electron/notarize');

exports.default = async function notarizing(context) {
    const { electronPlatformName, appOutDir } = context;
    if (electronPlatformName !== 'darwin') {
        return;
    }

    const appName = context.packager.appInfo.productFilename;

    return await notarize({
        appBundleId: '${this.config.app_id}',
        appPath: \`\${appOutDir}/\${appName}.app\`,
        appleId: process.env.APPLE_ID,
        // Keep the template generator aligned with the shared desktop
        // credential declaration. The API generator accepts a custom env
        // binding, while this legacy template uses the canonical default.
        appleIdPassword: process.env.APPLE_APP_SPECIFIC_PASSWORD,
        teamId: process.env.APPLE_TEAM_ID,
    });
};`;

        await fs.writeFile(path.join(scriptsDir, 'notarize.js'), notarizeScript);
        console.log('📄 Generated: scripts/notarize.js');

        const windowsBrand = this.resolveWindowsCustomerBrand();
        const brandingHookPath = path.join(scriptsDir, 'windows-branding.cjs');
        if (windowsBrand) {
            await fs.writeFile(brandingHookPath, this.windowsBrandingHook(windowsBrand));
            console.log('📄 Generated: scripts/windows-branding.cjs');
        } else {
            await fs.rm(brandingHookPath, { force: true });
        }
    }

    private windowsBrandingHook(brand: { productName: string; fileStem: string }): string {
        return `'use strict';

// electron-builder has one global productName. Apply the validated customer
// brand only to the Windows packager so executable ProductName/FileDescription,
// installer ProductName and the NSIS installer filename use it. productFilename
// stays the legacy value, preserving the installed executable, install root,
// uninstaller name, appId, NSIS GUID, app data profile and upgrade path.
const CUSTOMER_PRODUCT_NAME = ${JSON.stringify(brand.productName)};
const CUSTOMER_FILE_STEM = ${JSON.stringify(brand.fileStem)};

exports.default = async function beforePack(context) {
    ${this.config.optimization_profile?.v8_snapshot_code_cache === true
        ? "await require('./build-v8-snapshot.js').default(context);"
        : ''}
    if (!context || context.electronPlatformName !== 'win32') return;
    const appInfo = context.packager && context.packager.appInfo;
    if (!appInfo || typeof appInfo !== 'object') {
        throw new Error('Windows customer branding requires an electron-builder packager appInfo');
    }
    appInfo.productName = CUSTOMER_PRODUCT_NAME;
    // NSIS takes FileDescription from description, the app executable from productName.
    appInfo.description = CUSTOMER_PRODUCT_NAME;
    appInfo.sanitizedProductName = CUSTOMER_FILE_STEM;
};
`;
    }
    
    private async createSourceStructure(): Promise<void> {
        const srcDir = path.join(this.outputPath, 'src');
        await fs.mkdir(srcDir, { recursive: true });

        // Move template files to src/ if they exist in root
        const filesToMove = ['main.ts', 'preload.ts', 'splash.html', 'splash-preload.ts'];

        for (const fileName of filesToMove) {
            const rootPath = path.join(this.outputPath, fileName);
            const srcPath = path.join(srcDir, fileName);

            try {
                await fs.access(rootPath);
                await fs.rename(rootPath, srcPath);
                console.log(`📁 Moved ${fileName} to src/`);
            } catch {
                // File doesn't exist or already in src, skip
            }
        }

        // Move module directories to src/ if they exist in root.
        // These are the production modules that main.ts imports (e.g., import { ... } from './telemetry').
        // All modules must be in src/ alongside main.ts for imports to resolve correctly.
        //
        // IMPORTANT: 'bundle' is NOT in this list because there's a naming collision:
        // - templates/vanilla/bundle/ contains TypeScript code for bundle validation
        // - The actual bundle payload created by the bundle stage is also at bundle/
        // For bundled deployments, electron-builder's extraResources expects bundle/ at the root.
        // The template's bundle/ module files are copied directly to src/bundle/ by processTemplateFiles()
        // without going through this move step, preserving the actual bundle at the root.
        const dirsToMove = [
            'auth',          // Authentication (magic link, token management)
            // 'bundle' intentionally excluded - see comment above
            'native',        // Governed built-in native extensions
            'ipc',           // Inter-process communication handlers
            'runtime',       // Bundled runtime process management
            'splash',        // Splash screen lifecycle
            'storage',       // App data storage (userData directory)
            'telemetry',     // Event recording and upload
            'window-state',  // Window position/size persistence
        ];

        for (const dirName of dirsToMove) {
            const rootPath = path.join(this.outputPath, dirName);
            const srcPath = path.join(srcDir, dirName);

            try {
                const stat = await fs.stat(rootPath);
                if (stat.isDirectory()) {
                    await this.moveDirectory(rootPath, srcPath);
                    console.log(`📁 Moved ${dirName}/ to src/${dirName}/`);
                }
            } catch {
                // Directory doesn't exist or already in src, skip
            }
        }
    }

    private async moveDirectory(source: string, destination: string): Promise<void> {
        await fs.mkdir(destination, { recursive: true });

        const entries = await fs.readdir(source, { withFileTypes: true });

        for (const entry of entries) {
            const sourcePath = path.join(source, entry.name);
            const destPath = path.join(destination, entry.name);

            if (entry.isDirectory()) {
                await this.moveDirectory(sourcePath, destPath);
            } else {
                await fs.rename(sourcePath, destPath);
            }
        }

        // Remove the now-empty source directory
        await fs.rmdir(source);
    }
    
    private async setupAssets(): Promise<void> {
        // Validate and normalize output path to prevent path traversal
        const normalizedOutput = path.normalize(this.outputPath);
        const assetsDir = path.join(normalizedOutput, 'assets');

        // Ensure assetsDir is within the output path
        if (!assetsDir.startsWith(normalizedOutput)) {
            throw new Error('Invalid output path: potential path traversal detected');
        }

        await fs.mkdir(assetsDir, { recursive: true });

        // Brand Manager owns existing artwork. Go generation handles custom
        // sources and missing sizes before handing the wrapper to the builder.
        // Preserve only approved notice bytes. A declared identifier is not
        // license terms, and a private test build without notice gets no
        // synthetic license file or agreement text.
        const licensePath = path.join(assetsDir, 'license.txt');
        const notice = this.approvedLicenseNotice();
        if (notice) {
            await fs.writeFile(licensePath, notice);
            console.log('🎨 Prepared assets directory and approved license notice');
        } else {
            await fs.rm(licensePath, { force: true });
            console.log('🎨 Prepared assets directory without a license notice');
        }
    }
    
    private async copyUIDistFiles(): Promise<void> {
        // Check if scenario_dist_path is provided and valid
        const configured = this.config.scenario_dist_path;
        if (!configured || configured === '../ui/dist') {
            console.log('ℹ️  No UI dist path provided - desktop app will load from external server');
            return;
        }
        // A relative dist path is relative to the generated shell, which is
        // how electron-builder's extraResources reads it. Resolving it against
        // the generator's working directory copied whatever happened to sit
        // there (the API's own Go "bundle" package) into renderer/.
        const distPath = path.resolve(this.outputPath, configured);
        const fromShell = path.relative(path.resolve(this.outputPath), distPath);
        if (fromShell === '' || (!fromShell.startsWith('..') && !path.isAbsolute(fromShell))) {
            console.log(`ℹ️  UI dist path ${configured} already ships inside the desktop shell - nothing to copy`);
            return;
        }

        try {
            // Validate source path exists
            const stat = await fs.stat(distPath);
            if (!stat.isDirectory()) {
                console.log(`⚠️  UI dist path is not a directory: ${distPath}`);
                return;
            }

            // Create renderer directory in output
            const rendererDir = path.join(this.outputPath, 'renderer');
            await fs.mkdir(rendererDir, { recursive: true });

            // Copy all files from dist to renderer
            console.log(`📋 Copying UI files from ${distPath}...`);
            await this.copyDirectory(distPath, rendererDir);
            console.log(`✅ Copied UI dist files to renderer/`);

            // Update the template to reference the renderer directory
            // This happens automatically via the SCENARIO_DIST_PATH variable substitution

        } catch (error) {
            console.log(`⚠️  Failed to copy UI dist files: ${error}`);
            console.log('   Desktop app will attempt to load from external server instead');
        }
    }

    private async copyDirectory(source: string, destination: string): Promise<void> {
        await fs.mkdir(destination, { recursive: true });

        const entries = await fs.readdir(source, { withFileTypes: true });

        for (const entry of entries) {
            const sourcePath = path.join(source, entry.name);
            const destPath = path.join(destination, entry.name);

            if (entry.isDirectory()) {
                await this.copyDirectory(sourcePath, destPath);
            } else {
                await fs.copyFile(sourcePath, destPath);
            }
        }
    }

    private async installDependencies(): Promise<void> {
        if (process.env.SKIP_DESKTOP_DEPENDENCY_INSTALL === '1') {
            console.log('⏭️  Skipping dependency installation (SKIP_DESKTOP_DEPENDENCY_INSTALL=1)');
            return;
        }

        console.log('📦 Installing dependencies...');
        
        try {
            execSync('npm install', { 
                cwd: this.outputPath,
                stdio: 'inherit'
            });
            console.log('✅ Dependencies installed successfully');
        } catch (error) {
            console.warn('⚠️  Failed to install dependencies automatically');
            console.log('💡 Run "npm install" manually in the output directory');
        }
    }
}

// CLI interface
async function main() {
    const args = process.argv.slice(2);
    
    if (args.length === 0) {
        console.log('Usage: template-generator <config-file>');
        process.exit(1);
    }
    
    const configPath = path.resolve(args[0]);
    
    try {
        const configContent = await fs.readFile(configPath, 'utf-8');
        const config: DesktopConfig = JSON.parse(configContent);
        
        const generator = new DesktopTemplateGenerator(config);
        await generator.generate();
        
    } catch (error) {
        console.error('❌ Error:', error);
        process.exit(1);
    }
}

// Export for programmatic use
export { DesktopTemplateGenerator, DesktopConfig };

// Run if called directly
if (require.main === module) {
    main();
}
