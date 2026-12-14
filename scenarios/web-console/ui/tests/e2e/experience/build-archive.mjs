import {buildFixture, entry} from './build-fixture.mjs'
import {archiveReader} from '../archive-reader.mjs'
import {transform} from './reader-transport.mjs'
import {readFileSync} from 'node:fs'
archiveReader(entry)
const sample=readFileSync(new URL('conversation.js',import.meta.url),'utf8')
await buildFixture({
 name:'fixtures',enforce:"pre",resolveId(id){if(id.startsWith("virtual:")||id.endsWith('/review.jsx'))return id},
 load(id){if(id.startsWith('virtual:'))return 'export default null';if(id.endsWith('/review.jsx'))return `
import React from 'react'
import {QueryClient,QueryClientProvider} from '@tanstack/react-query'
${sample}
fixture({id:'reader',body:['Can you check session recovery after a restart?', 'The saved conversation is intact. The next check is whether new replies appear in the original thread.','I reopened the session and confirmed the next reply appeared in order.']})

import {createRoot} from 'react-dom/client'
import {BaseStyles} from '@vrooli/react-component-library/BaseStyles/1'
import './src/i18n'
import './src/design-tokens.css'
import './src/styles.css'
import {sessionsClient} from './src/api/sessions'
import {continuityClient} from './src/api/continuity'
import {conversationClient} from './src/api/conversation'
import {ArchiveRestoreState} from '@vrooli/proto-types/web-console/v1/sessions/sessions_pb'
const repairMode = location.search.includes('repair')
const missing = () => repairMode && !window.repaired
sessionsClient.listArchived = async () => ({
  total: 500,
  sessions: Array.from({length: 500}, (_, i) => ({
    paneName: i === 499 ? 'Desktop audit 499 · Confirm the last message is visible when returning to a restored coding session' : 'Desktop audit ' + i,
    id: i === 499 ? 'archived-reader' : 's' + i,
    agentMissing: missing(), agentType: repairMode ? 'codex' : ['Codex','Claude','Grok','Codex'][i%4],
    cwd: '/workspace/vrooli/scenarios/' + (i < 495 ? 'web-console' : 'notification-hub'),
    messageCount: i * 17 + 7,
    archivedAt: new Date(Date.now() - 3600000 * (i + 1)).toISOString(),
    archiveNote: i === 499 && innerWidth < 700 && location.search.includes('archived')
      ? 'Long note ' + 'x'.repeat(4096)
      : ['Restore the original thread after reboot','Check consent before opening a new pane','Measure cold startup latency','Focus the selected row'][i],
    liveSessionId: i === 1 || i === 496 ? 'live' : i === 497 ? 'missing' : undefined,
    restoreState: missing() || i === 1 || i === 495 ? ArchiveRestoreState.READ_ONLY : ArchiveRestoreState.REOPENABLE,
    restoreStateReason: missing() ? 'Codex is missing.' : i === 1 ? 'The original session ID is missing.' : '',
    awaitingRecovery: location.search.includes('crash'),
  })),
})
continuityClient.health = async () => ({orphanConversations:0,orphanCheckpoints:0,orphanWorkspacePanes:0,uncatalogedConversations:0})
continuityClient.search = async (_, {signal}) => {
  window.searchSignal = signal
  return new Promise(resolve => signal.addEventListener('abort', () => resolve({
    matches: [{eventId:'late',sessionId:'s1',sequence:1,role:'user',excerpt:'Old reply'}],
    totalMatches:1,distinctSessions:1
  }), {once:true}))
}
conversationClient.searchSemantic = async () => ({
  local: {matches:[],totalMatches:0,distinctSessions:0},
  semanticAvailable: true, degradations: [], semanticTookMs: 7,
  semanticHits: [{eventId:'remote',sourceSessionId:'remote-session',role:'user',
    occurredAt:new Date().toISOString(),snippet:'Recovery log ' + 'x'.repeat(4096) + ' final line'}]
})
import TerminalLauncher from './src/components/TerminalLauncher'
import {useArchiveRepair} from './src/components/launcher/useArchiveRepair'
function Probe() {
 const {repair, manageArchivedAgent} = useArchiveRepair()
 return <>
  {repairMode && <TerminalLauncher open={false} repair={repair} shortcuts={[]}
   availableTargets={[{id:'local',kind:'local',label:'Local',available:true,state:'dispatchable',
     readiness:[{key:'capability:codex',label:'Codex',passed:false,state:'missing'}]}]}
   onInstallCapability={()=>{throw Error('Unexpected install')}} />}
  <ArchiveDrawer initialSessionId={repairMode?"archived-reader":null} onManageAgent={manageArchivedAgent} livePanes={[{sessionId:"live"}]} onActivateSession={id=>document.title=id}  open onClose={()=>{if(repairMode) throw Error('Unexpected archive close')}} onReopened={()=>{}} onSendToComposer={()=>{}} />
 </>
}
import ArchiveDrawer from './src/components/ArchiveDrawer'
import {CollectionPage, CollectionReader} from '@vrooli/react-component-library/CollectionPage/1'
if(location.search.includes('bounded')) createRoot(document.body.appendChild(document.createElement('div'))).render(<><BaseStyles/><div style={{height:320}}>
 <CollectionPage mobilePane={location.search.includes("list")?"collection":"inspector"} gutter="none" detailTitle="Report" regions={{
  header:false,filters:false,collection:'Reports',
  inspector:<CollectionReader contextLabel="Source" context={'log'.repeat(1200)}><div data-reading style={{height:'100%'}}>Report body</div></CollectionReader>,
  inspectorActions:<button>Download</button>
 }}/>
</div></>)
else
createRoot(document.body.appendChild(document.createElement('div'))).render(<QueryClientProvider client={new QueryClient()}><BaseStyles/><Probe/></QueryClientProvider>)`},
 transform
})
