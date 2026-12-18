const { app, BrowserWindow, session } = require('electron')
const { writeSync, closeSync } = require('node:fs')
const { DeviceControlRenderer } = require(process.env.FIXTURE_RENDERER)
const authority = new DeviceControlRenderer()
const env = {}
authority.bindSupervisor(env)
writeSync(3, Buffer.from(env.VROOLI_DESKTOP_RENDERER_KEY, 'hex'))
closeSync(3)
authority.bind(process.env.FIXTURE_URL)
app.whenReady().then(async () => {
  const window = new BrowserWindow({ show: false, webPreferences: { sandbox: true, nodeIntegration: false, contextIsolation: true } })
  session.defaultSession.webRequest.onBeforeSendHeaders({ urls: ['<all_urls>'] }, (details, callback) => {
    authority.authorize(details, window.webContents)
    callback({ requestHeaders: details.requestHeaders })
  })
  await window.loadURL(process.env.FIXTURE_URL)
  const statuses = await window.webContents.executeJavaScript(`
    Promise.all([
      fetch('/api/v1/browser/probe?scope=local').then(r => r.status),
      fetch('/vrooli.device_control.v1.DeviceService/List', { method: 'POST' }).then(r => r.status),
      new Promise(resolve => {
        const frame = document.createElement('iframe')
        frame.srcdoc = '<script>fetch("/api/v1/browser/probe").then(r=>parent.postMessage(r.status,"*"))<\\/script>'
        addEventListener('message', e => { if (e.source === frame.contentWindow) resolve(e.data) })
        document.body.append(frame)
      })
    ])
  `)
  if (statuses.join(',') !== '204,204,403') throw Error('Unexpected statuses ' + statuses)
  console.log('verified main window and denied child frame')
  app.exit(0)
}).catch(error => {
  console.error(error.message)
  app.exit(1)
})
