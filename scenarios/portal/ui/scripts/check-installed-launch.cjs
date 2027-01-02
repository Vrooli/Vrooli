// Linux test harness. Run in a disposable graphical session with Portal running.
// Uses the real sandboxed preload and IPC with an isolated XDG application.
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { spawnSync } = require("node:child_process");
const template = path.resolve(__dirname, "../../../scenario-to-desktop/templates/vanilla");
const ts = require(path.join(template, "node_modules/typescript"));
const extension = require("../../desktop/native-extension.json");
const port = Number(process.argv[2]);
if (!Number.isInteger(port) || port < 1024 || port > 65535 || process.platform !== "linux") throw Error("Provide the local Portal port on Linux");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "portal-launch-"));
try {
  const audio = path.join(root, "speech.wav");
  if (spawnSync("ffmpeg", ["-loglevel", "error", "-i", path.join(__dirname, "fixtures/open-installed.mp3"),
    "-af", "adelay=1000,apad=pad_dur=20", "-ac", "1", "-ar", "48000", audio]).status !== 0) throw Error("Audio preparation failed");
  fs.mkdirSync(path.join(root, "applications"));
  fs.writeFileSync(path.join(root, "applications/probe.desktop"),
    `[Desktop Entry]\nType=Application\nName=Photo Editor\nExec=/usr/bin/touch ${root}/received\n`);
  for (const name of ["preload", "native/applications", "native/presentation"]) {
    const source = fs.readFileSync(path.join(template, name + ".ts"), "utf8")
      .replaceAll("{{NATIVE_EXTENSION_CONFIG}}", JSON.stringify(JSON.stringify(extension)).slice(1, -1))
      .replaceAll("{{SCENARIO_NAME}}", "portal").replaceAll("{{DISTRIBUTION_CHANNEL}}", "local")
      .replaceAll("{{ENABLE_AUTO_UPDATER}}", "false").replaceAll("{{ENABLE_SYSTEM_TRAY}}", "false");
    fs.writeFileSync(path.join(root, path.basename(name) + ".js"), ts.transpileModule(source, {
      compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
    }).outputText);
  }
  fs.writeFileSync(path.join(root, "main.js"), `
    const {app, BrowserWindow} = require("electron");
    const {installPresentation} = require("./presentation");
    const fs = require("node:fs");
    const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
    app.commandLine.appendSwitch("use-fake-device-for-media-stream");
    app.commandLine.appendSwitch("use-fake-ui-for-media-stream");
    app.commandLine.appendSwitch("use-file-for-fake-audio-capture", __dirname+"/speech.wav");
    app.setPath("userData", __dirname);
    app.whenReady().then(async () => {
      const win = new BrowserWindow({width:1200,height:850,webPreferences:{
        preload:__dirname+"/preload.js",sandbox:true,contextIsolation:true,nodeIntegration:false
      }});
      installPresentation(win, ${JSON.stringify(extension)});
      await win.loadURL("http://localhost:${port}/");
      win.focus();
      const run = code => win.webContents.executeJavaScript(code);
      for(let i=0;i<100;i++){
        if(await run('!!document.querySelector("[data-testid=chat-composer-input]")')) break;
        await sleep(100);
      }
      await run('document.querySelector("[data-testid=chat-composer-input]").focus()');
      await win.webContents.insertText("Open installed Photo Editor");
      await sleep(200);
      await run('document.querySelector("[data-testid=chat-composer-input]").form.requestSubmit()');
      async function verify() {
        for(let i=0;i<160;i++){
          if(fs.existsSync(__dirname+"/received") && await run('document.querySelector("[data-testid=chat-composer-input]").value === ""')){
            return;
          }
          await sleep(100);
        }
        throw Error("Launch receipt or composer reset missing");
      }
      await verify();
      console.log("Verified typed Portal command, sandboxed IPC, Linux gio handoff and cleared composer");
      fs.unlinkSync(__dirname+"/received");
      win.hide();
      require("node:child_process").execFileSync("xdotool", ["key", "ctrl+shift+space"]);
      await verify();
      console.log("Verified global shortcut from hidden window, spoken command and Linux gio handoff");
      app.exit(0);
    }).catch(error => { console.error(error); app.exit(1); });
  `);
  const electron = process.env.ELECTRON_EXECUTABLE || require(path.join(template, "node_modules/electron"));
  const result = spawnSync(electron, [path.join(root, "main.js")], {
    env: {...process.env, GSETTINGS_SCHEMA_DIR: "/usr/share/glib-2.0/schemas", XDG_DATA_HOME: root, XDG_DATA_DIRS: root, XDG_CONFIG_HOME: root},
    stdio: "inherit", timeout: 35000
  });
  process.exitCode = result.status ?? 1;
} finally {
  fs.rmSync(root, {recursive:true,force:true});
}
