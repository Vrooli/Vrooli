// Stage only. A reviewed copy under administrator control is installed separately.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, copyFileSync, mkdtempSync, readFileSync, readdirSync, writeFileSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
const source = fileURLToPath(new URL(".", import.meta.url));
const scenario = resolve(source, "../..");
const stage = mkdtempSync(join(tmpdir(),"vrooli-vault-"));
const windows = process.platform==="win32";
const run = (cmd,args,cwd,env=process.env)=>execFileSync(cmd,args,{cwd,env,stdio:"inherit"});
const api=join(scenario,"api"),ui=join(scenario,"ui");
run("go",["build","-trimpath","-o",join(stage,windows?"secrets-manager-api.exe":"secrets-manager-api"),"."],api,{...process.env,CGO_ENABLED:"0"});
const vite=join(ui,"node_modules/vite/bin/vite.js");
if(!existsSync(vite)) throw new Error("Install the scenario UI dependencies with pnpm install --frozen-lockfile before packaging.");
run(process.execPath,[vite,"build","--outDir",join(stage,"ui")],ui);
for (const name of (windows?["install-windows.ps1"]:["install-unix.sh","com.vrooli.vault.plist","vrooli-vault.service","vrooli-vault.sysusers","vrooli-vault.tmpfiles"])) {
  copyFileSync(join(source,name),join(stage,name));
}
copyFileSync(join(scenario,"docs/operations/VAULT-ACCOUNT.md"),join(stage,"README.md"));
const manifest = [];
function add(dir) {
  for (const entry of readdirSync(join(stage,dir),{withFileTypes:true})) {
    const name=dir+entry.name;
    if (name.startsWith("ui/")) chmodSync(join(stage,name),entry.isDirectory()?0o755:0o644);
    if(entry.isDirectory()) add(name+"/");
    else if(entry.isFile()) manifest.push(createHash("sha256").update(readFileSync(join(stage,name))).digest("hex")+"  "+name);
    else throw new Error("Unexpected link in package");
  }
}
add("");
const checksums=manifest.sort().join("\n")+"\n";
writeFileSync(join(stage,"SHA256SUMS"),checksums);
console.log("Review the package at",stage);
console.log("SHA256SUMS digest:",createHash("sha256").update(checksums).digest("hex"));
console.log("No account or service changed. Follow README.md for the administrator installation.");
