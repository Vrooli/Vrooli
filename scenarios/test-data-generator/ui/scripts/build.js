const fs = require('fs');
const path = require('path');

const rootDir = __dirname;
const uiDir = path.join(rootDir, '..');
const defaultDistDir = path.join(uiDir, 'dist');

function outputDirFromArgs(args) {
  const index = args.findIndex((value) => value === '--outDir' || value.startsWith('--outDir='));
  if (index < 0) return defaultDistDir;

  const value = args[index] === '--outDir' ? args[index + 1] : args[index].slice('--outDir='.length);
  if (!value) throw new Error('--outDir requires a directory');
  return path.resolve(uiDir, value);
}

function cleanDist(dir) {
  if (fs.existsSync(dir)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
  fs.mkdirSync(dir, { recursive: true });
}

function prepareOutputDir(dir) {
  if (dir === defaultDistDir) {
    cleanDist(dir);
    return;
  }
  const relative = path.relative(uiDir, dir);
  if (!relative || relative.startsWith('..') || path.isAbsolute(relative)) {
    throw new Error(`Output directory must be inside the UI directory: ${dir}`);
  }
  if (!fs.existsSync(dir)) {
    throw new Error(`Custom output directory must already exist: ${dir}`);
  }
  const realRoot = fs.realpathSync(uiDir);
  const realDir = fs.realpathSync(dir);
  const realRelative = path.relative(realRoot, realDir);
  if (!realRelative || realRelative.startsWith('..') || path.isAbsolute(realRelative)) {
    throw new Error(`Output directory must resolve inside the UI directory: ${dir}`);
  }
  if (fs.existsSync(dir) && fs.readdirSync(dir).length > 0) {
    throw new Error(`Output directory must be empty: ${dir}`);
  }
}

function copyAsset(asset, distDir) {
  const source = path.join(uiDir, asset);
  const dest = path.join(distDir, asset);
  if (!fs.existsSync(source)) {
    throw new Error(`Missing asset: ${asset}`);
  }
  fs.mkdirSync(path.dirname(dest), { recursive: true });
  fs.copyFileSync(source, dest);
}

function main() {
  const distDir = outputDirFromArgs(process.argv.slice(2));
  prepareOutputDir(distDir);
  ['index.html', 'app.js', 'styles.css'].forEach((asset) => copyAsset(asset, distDir));
  console.log(`Copied UI assets to ${distDir}`);
}

main();
