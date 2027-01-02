// Invoked only by TestTrialDesktopCrashAndRepair against an ephemeral loopback feed.
const { createRequire } = require("node:module");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const assert = require("node:assert/strict");
const shell = createRequire(path.resolve("package.json"));
const { relaunchTrial } = shell("./storage/appimage-relaunch.ts");
const { createUpdateTrial } = shell("./storage/update-trial.ts");
const { verifyDownloadedUpdate } = shell("./storage/update-apply.ts");
const { load } = shell("js-yaml");

async function run() {
    const stable = '#!/bin/sh\nexec "$TRIAL_TSX" "$TRIAL_CLIENT" recovered "$0" "$@"\n';
    const repair = '#!/bin/sh\nexec "$TRIAL_TSX" "$TRIAL_CLIENT" ready "$0" "$@"\n';
    const args = process.argv.slice(2);
    if (args[0] === "recovered" || args[0] === "ready") {
        const [step, image, flag, server, userData, mode] = args;
        assert.equal(new URL(server).hostname, "127.0.0.1");
        assert.equal(flag, "--appimage-extract-and-run");
        assert.equal(step, mode === "crash" ? "recovered" : "ready");
        const version = step === "ready" ? "1.1.1" : "1.0.0";
        await createUpdateTrial({ userData, image, version, server }).finish(true);
        fs.writeFileSync(path.join(userData, step), version);
        return;
    }
    const [server, userData, mode] = args;
    assert.equal(new URL(server).hostname, "127.0.0.1");
    const original = path.join(userData, "demo.AppImage");
    const document = path.join(userData, "notes");
    if (mode === "crash") {
        fs.writeFileSync(original, stable, { mode: 0o755 });
        fs.writeFileSync(document, "my notes");
    }
    const launch = (image = original, version = "1.0.0") => createUpdateTrial({ userData, image, version, server });
    const trial = launch();
    if (mode === "crash") trial.setEnabled(true);
    assert.ok(trial.enabled);
    const updater = {};
    trial.attach(updater);
    const get = async file => {
        const response = await fetch(server + "/" + file, { headers: updater.requestHeaders });
        assert.equal(response.status, 200);
        return response.text();
    };
    const manifest = load(await get("latest-linux.yml"));
    const script = await get(manifest.path);
    // Only these two local fixtures may execute.
    assert.equal(script, mode === "crash" ? "#!/bin/sh\nexit 17\n" : repair);
    manifest.downloadedFile = path.join(userData, "download");
    fs.writeFileSync(manifest.downloadedFile, script);
    const checked = verifyDownloadedUpdate(manifest, {
        applicationId: "demo", serverURL: server, channel: "stable", platform: "linux", arch: "x64",
    });
    assert.ok(checked.ok);
    assert.ok(checked.update.trialId);
    const staged = await trial.stage(checked.update);
    relaunchTrial(staged, ({ execPath, args }) => {
        // Electron passes argv[1:] on restart. Replace the tsx entry path
        // with the three positional arguments the fixture images consume.
        const flag = args.indexOf("--appimage-extract-and-run");
        assert.ok(flag > 0);
        args.splice(flag + 1, 1);
        const child = spawnSync(execPath, args, {
            timeout: 20000,
            env: { ...process.env, TRIAL_TSX: path.resolve("node_modules/.bin/tsx"), TRIAL_CLIENT: __filename },
        });
        assert.equal(child.status, 0, String(child.stderr));
    });
    if (mode === "crash") {
        assert.equal(fs.readFileSync(path.join(userData, "recovered"), "utf8"), "1.0.0");
        assert.equal(fs.readFileSync(original, "utf8"), stable);
        assert.equal(load(await get("latest-linux.yml")).version, "1.0.0");
    } else {
        assert.equal(fs.readFileSync(path.join(userData, "ready"), "utf8"), manifest.version);
        assert.equal(fs.readFileSync(original, "utf8"), script);
    }
    assert.equal(fs.readFileSync(document, "utf8"), "my notes");
}
run().catch(error => { console.error(error); process.exitCode = 1; });
