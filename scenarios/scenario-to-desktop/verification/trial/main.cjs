// Bundled only into the local trial smoke images. No remote feed or customer data.
const {app, BrowserWindow} = require("electron");
const fs = require("node:fs");
const path = require("node:path");
const assert = require("node:assert/strict");
const {createUpdateTrial} = require("../../templates/vanilla/storage/update-trial.ts");
const {relaunchTrial} = require("../../templates/vanilla/storage/appimage-relaunch.ts");
const {artifactRefForStream} = require("../../templates/vanilla/storage/artifact-ref.ts");

const root = process.env.TRIAL_ROOT;
const version = app.getVersion();
const profile = path.join(root,"profile");
app.setPath("userData",profile);
const note = path.join(profile,"document");
const record = event => fs.appendFileSync(path.join(root,"events"),JSON.stringify({version,event})+"\n");
const digest = file => artifactRefForStream(fs.createReadStream(file),"sha512");
record("started");
if (version==="1.1.0") process.exit(17);

const server=process.env.TRIAL_URL;
assert.equal(new URL(server).hostname,"127.0.0.1");
const {verifyDownloadedUpdate}=require("../../templates/vanilla/storage/update-apply.ts");
const {load}=require("js-yaml");
const trial=createUpdateTrial({
    userData:profile, image:process.env.APPIMAGE, version,
    server,
    send:async (url,request)=>{
        const {event,artifact_id}=JSON.parse(request.body);
        record(event+" "+artifact_id);
        return fetch(url,request);
    },
});
async function get(file) {
    const updater={};
    trial.attach(updater);
    const response=await fetch(server+"/"+file,{headers:updater.requestHeaders});
    assert.equal(response.status,200);
    return response;
}
async function manifest() {
    return load(await (await get("latest-linux.yml")).text());
}
async function stage(next) {
    const info=await manifest();
    assert.equal(info.version,next);
    info.downloadedFile=path.join(profile,"download");
    const response=await get(info.path);
    await require("node:stream/promises").pipeline(response.body,fs.createWriteStream(info.downloadedFile));
    const checked=verifyDownloadedUpdate(info,{applicationId:"demo",serverURL:server,channel:"stable",platform:"linux",arch:"x64"});
    assert.ok(checked.ok && checked.update.trialId);
    assert.equal(await digest(info.downloadedFile),await digest(path.join(root,next+".AppImage")));
    const plan=await trial.stage(checked.update);
    relaunchTrial(plan,options=>app.relaunch(options));
    app.quit();
}

app.whenReady().then(async ()=>{
    assert.ok(app.isPackaged);
    const window=new BrowserWindow({width:640,height:420,webPreferences:{sandbox:true,contextIsolation:true,nodeIntegration:false}});
    await window.loadURL("data:text/plain,Trial%20"+version);
    assert.equal(window.isVisible(),true);
    if (!fs.existsSync(note)) {
        assert.equal(version,"1.0.0");
        fs.writeFileSync(note,"keep my saved work");
        trial.setEnabled(true);
        return stage("1.1.0");
    }
    assert.equal(fs.readFileSync(note,"utf8"),"keep my saved work");
    await trial.finish(true);
    if (version==="1.0.0") {
        record("recovered with document");
        assert.equal((await manifest()).version,"1.0.0");
        fs.writeFileSync(path.join(root,"crash.done"),"");
        while (!fs.existsSync(path.join(root,"repair"))) await new Promise(resolve=>setTimeout(resolve,100));
        return stage("1.1.1");
    }
    assert.equal(version,"1.1.1");
    assert.equal(await digest(path.join(root,"My app.AppImage")),await digest(path.join(root,"1.1.1.AppImage")));
    record("repaired with document");
    fs.writeFileSync(path.join(root,"repair.done"),"");
    app.quit();
}).catch(error=>{
    record(String(error));
    fs.writeFileSync(path.join(root,"error"),"");
    app.exit(1);
});
