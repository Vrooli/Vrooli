import { DesktopConfig, DesktopTemplateGenerator } from "./template-generator";
import * as fs from "fs-extra";
import * as path from "path";

function config(): DesktopConfig {
    return {
        app_name: "demo-desktop",
        app_display_name: "Demo Desktop",
        app_description: "Windows icon contract fixture",
        version: "1.0.0",
        author: "Vrooli",
        license: "MIT",
        app_id: "com.vrooli.demo-desktop",
        server_type: "node",
        server_path: "server.js",
        api_endpoint: "http://127.0.0.1:3000",
        framework: "electron",
        template_type: "basic",
        platforms: ["win"],
        output_path: "/tmp/icon-contract-test",
    } as DesktopConfig;
}

describe("Windows icon contract", () => {
    it("uses the multi-resolution ICO for the executable and installer without emitting an unmeasured uninstaller icon", async () => {
        const generator = new DesktopTemplateGenerator(config());
        const template = await fs.readFile(path.resolve(__dirname, "../vanilla/package.json.template"), "utf8");
        const rendered = await (generator as any).processTemplateContent(template, {});
        const pkg = JSON.parse(rendered);

        expect(pkg.build.win.icon).toBe("assets/icon.ico");
        expect(pkg.build.nsis.installerIcon).toBe("assets/icon.ico");
        expect(pkg.build.nsis).not.toHaveProperty("uninstallerIcon");
        expect(pkg.build.mac.icon).toBe("assets/icon.png");
        expect(pkg.build.linux.icon).toBe("assets/icon.png");
        expect(pkg.build.files).toContain("assets/**/*");

        const main = await fs.readFile(path.resolve(__dirname, "../vanilla/main.ts"), "utf8");
        const runtime = main.match(/process\.platform === "win32"[^\n]*path\.join\(iconPath, "([^"]+)"\)/);
        expect(runtime?.[1]).toBe(path.basename(pkg.build.win.icon));
        expect(path.basename(pkg.build.nsis.installerIcon)).toBe(path.basename(pkg.build.win.icon));

        // electron-builder maps win.icon/nsis.installerIcon to MUI_ICON and
        // MUI_UNICON (removal executable) and defaults DisplayIcon to $appExe,0.
        // Only UNINSTALLER_ICON writes uninstallerIcon.ico into $INSTDIR, so
        // reject any generated configuration that reintroduces that define.
        const include = await fs.readFile(path.resolve(__dirname, "../vanilla/scripts/installer.nsh"), "utf8");
        expect(include).toContain("!ifdef UNINSTALLER_ICON");
        expect(include).toContain("!error");
        expect(include).toContain("nsis.uninstallerIcon");
        expect(include).toMatch(/Remove nsis\.uninstallerIcon and build\/uninstallerIcon\.ico/);
        expect(include).not.toMatch(/File\s+\/oname=uninstallerIcon\.ico/);
    });
});
