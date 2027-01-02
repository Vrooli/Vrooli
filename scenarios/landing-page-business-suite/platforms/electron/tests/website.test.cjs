const { strict: assert } = require("node:assert");
const { EventEmitter } = require("node:events");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const vm = require("node:vm");

const site = "https://vrooli.com";
const root = path.resolve(__dirname, "..");
const pkg = require("../package.json");
const tick = () => new Promise(resolve => setImmediate(resolve));

// Drive the compiled entry point without a display or a network connection.
async function launch({ smoke = false, outcomes = [200] } = {}) {
    const log = [], urls = [], local = [], external = [], exits = [];
    const app = Object.assign(new EventEmitter(), {
        isPackaged: true,
        getAppPath: () => root,
        requestSingleInstanceLock: () => true,
        whenReady: () => Promise.resolve(),
        exit: code => exits.push(code),
    });
    const web = Object.assign(new EventEmitter(), {
        getURL: () => urls.at(-1) + "/",
        setWindowOpenHandler: fn => web.open = fn,
        session: {
            setPermissionCheckHandler: fn => web.permissions = fn,
            setPermissionRequestHandler: () => {},
        },
    });
    let preferences;
    class BrowserWindow extends EventEmitter {
        constructor(options) {
            super();
            preferences = options.webPreferences;
            this.webContents = web;
        }
        isDestroyed() { return false; }
        show() {}
        async loadFile(filename, options) {
            assert.equal(filename, path.join(root, "src", "connection.html"));
            local.push(options);
        }
        async loadURL(url) {
            urls.push(url);
            const status = outcomes.shift();
            if (status === "offline") {
                web.emit("did-fail-load", {}, -106, "ERR_INTERNET_DISCONNECTED", url, true);
                throw new Error("offline");
            }
            web.emit("did-navigate", {}, url, status);
        }
    }
    const electron = {
        app, BrowserWindow,
        Menu: { buildFromTemplate() {}, setApplicationMenu() {} },
        dialog: { showErrorBox: assert.fail, showMessageBox: async () => ({ response: 1 }) },
        shell: { openExternal: url => external.push(url) },
    };
    vm.runInNewContext(fs.readFileSync(path.join(root, pkg.main), "utf8"), {
        require: id => id === "electron" ? electron : require(id),
        exports: {}, process: { argv: smoke ? ["--smoke-test"] : [] },
        console: { info: line => log.push(line), warn() {}, error() {} },
        URL, setImmediate, setTimeout, clearTimeout,
    });
    function blocked(event, url) {
        let canceled = false;
        web.emit(event, { url, isMainFrame: true, preventDefault: () => canceled = true });
        return canceled;
    }
    await tick();
    await tick();
    return { web, blocked, log, local, urls, external, preferences, exits };
}

test("the packaged app uses the production website without a privileged bridge", async () => {
    assert.equal(pkg.main, "dist/website.js");
    assert.equal(pkg.homepage, site);
    assert.equal(pkg.desktop.mode, "external-server");
    assert.deepEqual(pkg.build.files, [pkg.main, "assets/icon.png", "src/connection.html"]);
    const { urls, preferences, web } = await launch();
    assert.deepEqual(urls, [site]);
    assert.equal(preferences.preload, undefined);
    assert.equal(preferences.sandbox, true);
    assert.equal(preferences.contextIsolation, true);
    assert.equal(preferences.nodeIntegration, false);
    assert.equal(preferences.webviewTag, false);
    assert.equal(web.permissions(), false);
});

test("retry uses a new local document and recovers after a site error", async () => {
    const { local, urls, blocked, exits } = await launch({ outcomes: ["offline", 503, 200] });
    assert.equal(local.at(-1).hash, "network");
    for (const expected of ["service", "opening"]) {
        assert.equal(blocked("will-navigate", site + "/"), true);
        await tick();
        await tick();
        assert.equal(local.at(-1).hash, expected);
    }
    assert.deepEqual(urls, [site, site, site]);
    assert.equal(new Set(local.map(page => page.query.attempt)).size, local.length);
    assert.deepEqual(exits, []);
});

test("untrusted navigation, redirects and popups never reach the shell", async () => {
    const { blocked, web, external, urls } = await launch();
    for (const url of ["http://vrooli.com", "https://preview.vrooli.com", "https://vrooli.com:8080",
        "https://user@vrooli.com", "blob:https://vrooli.com/file", "file:///etc/hosts", "invalid"]) {
        for (const event of ["will-navigate", "will-redirect"]) {
            assert.equal(blocked(event, url), true);
            await tick();
        }
        assert.equal(web.open({ url }).action, "deny");
        await tick();
    }
    assert.equal(blocked("will-navigate", site + "/account"), false);
    assert.deepEqual(urls, [site]);
    assert.ok(external.length > 0 && external.every(url => url === site));
});

test("smoke fails closed on network and service errors", async () => {
    for (const outcome of ["offline", 500, 200]) {
        const { exits, log, local } = await launch({ smoke: true, outcomes: [outcome] });
        assert.deepEqual(exits, [outcome === 200 ? 0 : 1]);
        assert.equal(log.includes("SMOKE_TEST_READY=true"), outcome === 200);
        assert.equal(log.includes("SMOKE_TEST_RESULT=passed"), outcome === 200);
        assert.equal(local.length, 0);
    }
});
