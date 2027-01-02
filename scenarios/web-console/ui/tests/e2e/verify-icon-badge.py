"""Run from ui with Python and Playwright. Only render synthetic header controls."""
import argparse
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

# Render real library slots. A bounding rectangle alone passes even when
# an ancestor hides nearly the entire indicator.
BUILD = """
import {build} from 'vite'
const entry = process.cwd() + '/badge-fixture.tsx'
await build({
  configFile:false, publicDir:false, logLevel:'error', esbuild:{jsx:'automatic'},
  plugins:[{
    name:'badge-fixture', resolveId(id){if(id===entry)return entry},
    load(id){if(id===entry)return `
      import {createRoot} from 'react-dom/client'
      import {BaseStyles} from '@vrooli/react-component-library/BaseStyles/1'
      import {Button} from '@vrooli/react-component-library/Button/2'
      import {IconBadge} from './src/components/IconBadge'
      import {Menu,ShieldCheck} from 'lucide-react'
      import './src/design-tokens.css'
      import './src/styles.css'
      createRoot(document.body).render(<div className="wc-rcl-theme flex justify-between px-4 py-2">
        <BaseStyles/>
        {[Menu,ShieldCheck].map((Icon,i)=>
          <Button key={i} size="icon" variant="ghost" className="size-11"
            icon={<IconBadge testId={'badge'+i} count={i?7:324}><Icon className="size-5"/></IconBadge>}>
            {null}
          </Button>)}
      </div>)
    `}
  }],
  build:{outDir:process.argv[2],lib:{entry,formats:['iife'],name:'Badge',fileName:()=>'app.js'}}
})
"""

parser = argparse.ArgumentParser()
parser.add_argument("--chromium")
args = parser.parse_args()
with TemporaryDirectory() as tmp, sync_playwright() as pw:
    subprocess.run(["node", "--input-type=module", "-", tmp], input=BUILD, text=True, check=True)
    browser = pw.chromium.launch(executable_path=args.chromium)
    page = browser.new_page()
    page.set_content('<body><script>window.process={env:{NODE_ENV:"production"}}</script></body>')
    page.add_style_tag(path=str(Path(tmp) / "style.css"))
    page.add_script_tag(path=str(Path(tmp) / "app.js"))
    badges = page.locator("[data-rcl-notification-badge-indicator]")
    badges.first.wait_for()
    assert badges.count() == 2
    for width in (320, 390, 1024):
        page.set_viewport_size({"width": width, "height": 800})
        for badge in badges.all():
            # IntersectionObserver accounts for all clipping ancestors.
            visible = badge.evaluate("""el => new Promise(resolve => {
              const observer = new IntersectionObserver(([entry]) => {
                observer.disconnect()
                resolve(entry.intersectionRatio)
              })
              observer.observe(el)
            })""")
            assert visible >= 0.98, (width, visible)
    browser.close()
