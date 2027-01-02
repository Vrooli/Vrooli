import {buildFixture, entry, hub, root} from './build-fixture.mjs'
import {componentRegion} from '../../../../../../packages/ux-feature-audit-tools/component-region.mjs'
// Keep the real document, answer bridge and structured fallback in this journey.
componentRegion(hub ? {
  consumer: root + '/src/features/packet/PacketPage.tsx', entry,
  component: 'ExplainerFrame', from: './explainer/ExplainerFrame', exported: 'ExplainerFrame',
  required: ['askId', 'explainer', 'attachments', 'templateName', 'templateData', 'answerChanges', 'onAnswerChange'],
  bindings: {onPrefill: 'onExplainerPrefill'},
} : {
  consumer: root + '/src/components/approvals/ApprovalsDrawer.tsx', entry,
  component: 'DecisionPacket', from: './DecisionPacket', exported: 'DecisionPacket',
  required: ['id', 'revision'],
  bindings: {actions: 'packetActions', children: 'brief'},
})
const app = hub ? `
import App from './src/App'
import {identityClient, conversationsClient} from './src/api/notifications'
import {makeAsk, makeAttachment} from './src/features/packet/mocks/askFactory'
identityClient.getSession = async () => ({signedIn:true,subject:'fixture'})
conversationsClient.getAsk = async () => ({ask:makeAsk({id:'packet',revisionCount:3,reversible:false,defaultAnswer:'',
  recommended:'yes',recommendationReason:'The reader preserves keyboard focus and keeps your place.',
  options:window.longChoices || [{key:'yes',label:'Ship'},{key:'no',label:'Hold'}],question:'Ship the archive reader?',attachments:[makeAttachment({name:'brief.html',mediaType:'text/html',explainer:true})]})})
conversationsClient.listAsks = async () => ({asks:[]})
const content = <App/>
` : `
import './src/design-tokens.css'
import {MemoryRouter} from 'react-router-dom'
import ApprovalsDrawer from './src/components/approvals/ApprovalsDrawer'
import {useApprovalsStore} from './src/stores/useApprovalsStore'
window.openDecision = id => useApprovalsStore.getState().requestOpen(id)
const content = <MemoryRouter><ApprovalsDrawer open onClose={()=>{}}/></MemoryRouter>
`
await buildFixture({name:'offline-packet', enforce:'pre',resolveId(id){if(id==='virtual:presentation-runtime-url')return id; if(id===entry)return id},
    load(id){if(id==='virtual:presentation-runtime-url')return 'export default ""'; if(id===entry)return `
import {createRoot} from 'react-dom/client'
import {BaseStyles} from '@vrooli/react-component-library/BaseStyles/1'
import {QueryClient,QueryClientProvider} from '@tanstack/react-query'
import './src/i18n'
import './src/styles.css'
${app}
createRoot(document.getElementById("root")).render(<QueryClientProvider client={new QueryClient()}><BaseStyles/>{content}</QueryClientProvider>)
`},
    transform(code,id){
      if(!hub && id.endsWith('/hooks/useApprovals.ts'))return `
const packet={id:'packet',projectName:'Web Console', title:'Archive reader release',question:'Ship the archive reader?',revision:3,hasExplainer:true,state:'pending',reversible:false,options:[{key:'yes',label:'Ship'},{key:'no',label:'Hold'}],recommended:'yes',recommendationReason:'The reader preserves keyboard focus and keeps your place.',source:'notification-hub',kind:'review',deadline:'',createdAt:'',updatedAt:'',sourceEventType:'',contextUrl:'',urgency:'high'}
const data=[packet,...[
  ['Deployment Manager','Remove outdated staging builds','Delete 43 builds and their logs permanently?'],
  ['Agent Manager','Retry the interrupted review','Continue from the last saved message?'],
  ['Swarm Manager','Publish the mobile layout','Make the new reader available to everyone?'],
].map(([source,title,question],i)=>({...packet,projectName:["Desktop release","Web Console",undefined][i],source:source.toLowerCase().replace(' ','-'),title,question,reversible:i!==0,id:'other'+i,urgency:'normal',hasExplainer:false,recommended:'',options:[]}))]
if (location.hash === '#long') {
  for (let i=0;i<150;i++) data.push({...data[2],id:'review'+i,title:'Review change '+i})
}
export function useApprovals(){return {data}}
`
      if(!hub && id.endsWith('/hooks/useNotificationHubLink.ts'))return code.replace('fetchScenarioLink("notification-hub")','Promise.resolve("https://hub.test")')
    }
  })
