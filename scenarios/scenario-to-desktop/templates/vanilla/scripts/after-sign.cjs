const { createHash, randomUUID } = require('node:crypto')
const { constants, promises: fs } = require('node:fs')
const { createRequire } = require('node:module')
const { join } = require('node:path')
const { clearInstallerRepair, isRequested, prepareInstallerRepair } = require('./installer-repair.cjs')

// Electron Builder normally inserts its updater helper into the archive
// after executable editing. Resolve it through the same builder installation
// and use its signing policy once, before taking the file inventory.
async function stageElevationHelper(packager, target, appOutDir) {
  const builder = createRequire(require.resolve('electron-builder'))
  const { getNsisElevatePath } = builder('app-builder-lib/out/toolsets/windows')
  const source = await getNsisElevatePath(packager.config.toolsets?.nsis, target.options.customNsisBinary)
  const destination = join(appOutDir, 'resources', 'elevate.exe')
  await fs.copyFile(source, destination, constants.COPYFILE_EXCL)
  const { signAndEditExecutable, signExecutable } = packager.platformSpecificBuildOptions
  if (signAndEditExecutable !== false && signExecutable !== false) await packager.signIf(destination)
}

// The hook also runs for explicitly unsigned applications after resource
// editing. Its name alone says nothing about the publisher.
exports.default = async function afterSign({ electronPlatformName, targets, packager, appOutDir }) {
  const repairRequested = isRequested(process.env)
  if (electronPlatformName !== 'win32') {
    if (repairRequested) {
      throw new Error('Desktop installer repair records apply only to assisted Windows NSIS builds')
    }
    return
  }
  const target = targets.find(item => item.name === 'nsis')
  const options = packager.config.nsis
  const assisted = target && !options?.perMachine && options?.oneClick === false && options?.allowToChangeInstallationDirectory
  if (!assisted) {
    if (repairRequested) {
      throw new Error('Desktop installer repair records apply only to assisted Windows NSIS builds')
    }
    await clearInstallerRepair({ packager })
    return
  }
  if (target.options.packElevateHelper !== false) {
    throw new Error('Assisted NSIS setup must stage the updater helper before measuring the payload')
  }
  await prepareInstallerRepair({ packager, appOutDir, env: process.env })
  const { createRemovalInventory, removalInventory, verifyFinalizedWindowsPayload } = require('../dist/storage/windows-inventory.js')
  await stageElevationHelper(packager, target, appOutDir)
  const executable = join(appOutDir, packager.appInfo.productFilename + '.exe')
  const contents = await createRemovalInventory(fs, executable)
  await fs.writeFile(join(appOutDir, removalInventory), contents, { flag: 'wx' })

  // NSIS embeds this digest in setup and removal. Replace the generated
  // intermediate atomically and keep it out of packaged app assets.
  const digest = createHash('sha256').update(contents).digest('hex')
  const pin = join(packager.info.buildResourcesDir, 'installerInventory.sha256')
  const temp = pin + '.' + randomUUID()
  await fs.writeFile(temp, digest, { flag: 'wx' })
  await fs.rename(temp, pin)
  packager.addBuildFinalizeTask(() => verifyFinalizedWindowsPayload(fs, executable, digest))
}
