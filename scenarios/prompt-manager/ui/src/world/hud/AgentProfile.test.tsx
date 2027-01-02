import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@/test-utils/renderWithProviders'
import {
  createAgentFile,
  getAgent,
  getAgentFileContent,
  getAgentSoul,
  getAgentTeams,
  listAgentFiles,
  setAgentFileContent,
  setAgentSoul,
  updateAgent,
} from '@/lib/api/agents'
import { previewPromptStructured } from '@/lib/api/heartbeat'
import { getTeamRunAccounting } from '@/services/heartbeatService'
import { conversationKey } from '../data/conversations'
import AgentProfile from './AgentProfile'

vi.mock('@/lib/api/agents', () => ({
  getAgent:vi.fn(),getAgentTeams:vi.fn(),getAgentSoul:vi.fn(),setAgentSoul:vi.fn(),
  listAgentFiles:vi.fn(),getAgentFileContent:vi.fn(),setAgentFileContent:vi.fn(),
  createAgentFile:vi.fn(),updateAgent:vi.fn(),
}))
vi.mock('@/lib/api/heartbeat', () => ({previewPromptStructured:vi.fn()}))
vi.mock('../data/useWorldGraph', () => ({useWorldGraph:() => ({})}))
vi.mock('@/services/heartbeatService', async importOriginal => ({...await importOriginal<typeof import('@/services/heartbeatService')>(),getTeamRunAccounting:vi.fn()}))

const agent = {id:'ada',name:'Ada'}
const teams = ['one','two'].map(id => ({id,name:id,memberIds:['ada']}))
const roster = {agents:[agent],teams,ready:true,chatReady:true}
const open = (params = '') => {
  const onChat = vi.fn()
  render(<AgentProfile id="ada" scope="local" roster={roster} query="" clear={vi.fn()} onChat={onChat} onReport={vi.fn()}/>,
    {initialEntries:['/agents/ada/profile'+params]})
  return onChat
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(getAgent).mockResolvedValue({id:'ada',displayName:'Ada',tags:[],connectors:[],fileOrder:[],status:'active',createdAt:'',updatedAt:''})
  vi.mocked(getAgentTeams).mockResolvedValue({agentId:'ada',memberships:teams.map(t => ({
    teamId:t.id,teamDisplayName:t.name,roles:[],status:'active',
  }))})
  vi.mocked(getTeamRunAccounting).mockImplementation(() => new Promise(() => {}))
})

describe('agent profile membership', () => {
  it('requires a choice and passes the exact same address to chat and work', async () => {
    const chat = open()
    const button = await screen.findByRole('button',{name:'Chat'})
    expect(button).toBeDisabled()
    expect(getTeamRunAccounting).not.toHaveBeenCalled()
    fireEvent.change(screen.getByRole('combobox'),{target:{value:'two'}})
    fireEvent.click(button)
    expect(chat).toHaveBeenCalledWith(conversationKey({...agent,teamId:'two'}))
    expect(getTeamRunAccounting).toHaveBeenCalledWith('two','ada')
  })

  it('withholds both chat and history when the membership owner disagrees', async () => {
    vi.mocked(getAgentTeams).mockResolvedValue({agentId:'other',memberships:[]})
    open('?team=two')
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t verify')
    expect(getTeamRunAccounting).not.toHaveBeenCalled()
    expect(screen.queryByRole('button',{name:'Chat'})).toBeNull()
  })

  it('edits and saves AGENT.md instructions from the profile', async () => {
    vi.mocked(getAgentSoul).mockResolvedValue({agentId:'ada',content:'Original instructions'})
    vi.mocked(setAgentSoul).mockResolvedValue({agentId:'ada',content:'Updated instructions'})
    open('?team=one&panel=Instructions')
    const editor = await screen.findByLabelText('Starting instructions')
    expect(editor).toHaveValue('Original instructions')
    fireEvent.change(editor,{target:{value:'Updated instructions'}})
    fireEvent.click(screen.getByRole('button',{name:'Save instructions'}))
    expect(await screen.findByText('Instructions saved to AGENT.md.')).toBeInTheDocument()
    expect(setAgentSoul).toHaveBeenCalledWith('ada','Updated instructions')
  })

  it('lists, edits and creates agent files from the profile', async () => {
    vi.mocked(listAgentFiles).mockResolvedValue({agentId:'ada',files:[{path:'SOUL.md',isDir:false,size:3},{path:'AGENT.md',isDir:false,size:12}]})
    vi.mocked(getAgentFileContent).mockResolvedValue({agentId:'ada',path:'AGENT.md',content:'Hello soul'})
    vi.mocked(setAgentFileContent).mockResolvedValue(undefined)
    vi.mocked(createAgentFile).mockResolvedValue(undefined)
    open('?team=one&panel=Files')
    const editor = await screen.findByLabelText('Content of AGENT.md')
    expect(editor).toHaveValue('Hello soul')
    expect(screen.getByText(/every Markdown file/)).toHaveTextContent('.txt')
    fireEvent.change(editor,{target:{value:'Hello updated'}})
    fireEvent.click(screen.getByRole('button',{name:'Save file'}))
    expect(await screen.findByText('File saved.')).toBeInTheDocument()
    expect(setAgentFileContent).toHaveBeenCalledWith('ada','AGENT.md','Hello updated')
    fireEvent.change(screen.getByLabelText('New file path'),{target:{value:'notes/checklist.md'}})
    fireEvent.click(screen.getByRole('button',{name:'Create file'}))
    expect(await screen.findByText('File created.')).toBeInTheDocument()
    expect(createAgentFile).toHaveBeenCalledWith('ada',{path:'notes/checklist.md',content:''})
  })

  it('updates name, description, tags and world colors from Appearance', async () => {
    vi.mocked(getAgent).mockResolvedValueOnce({
      id:'ada',displayName:'Ada',description:'Old',tags:['one'],connectors:[],fileOrder:[],
      status:'active',createdAt:'',updatedAt:'',
      appearance:{body:'#4f46e5',head:'#818cf8',accent:'#c7d2fe'},
    })
    vi.mocked(updateAgent).mockResolvedValue({
      id:'ada',displayName:'Ada Lovelace',description:'Analyst',tags:['one','two'],connectors:[],fileOrder:[],
      status:'active',createdAt:'',updatedAt:'',
      appearance:{body:'#112233',head:'#818cf8',accent:'#c7d2fe'},
    })
    open('?team=one')
    await screen.findByRole('button',{name:'Chat'})
    fireEvent.click(screen.getByRole('button',{name:'Appearance'}))
    fireEvent.change(screen.getByLabelText('Agent display name'),{target:{value:'Ada Lovelace'}})
    fireEvent.change(screen.getByLabelText('Agent description'),{target:{value:'Analyst'}})
    fireEvent.change(screen.getByLabelText('Agent tags'),{target:{value:'one, two'}})
    fireEvent.change(screen.getByLabelText('body color'),{target:{value:'#112233'}})
    fireEvent.click(screen.getByRole('button',{name:'Save profile'}))
    expect(await screen.findByText('Profile saved.')).toBeInTheDocument()
    expect(updateAgent).toHaveBeenCalledWith('ada',{
      displayName:'Ada Lovelace',description:'Analyst',status:'active',tags:['one','two'],
      appearance:{body:'#112233',head:'#818cf8',accent:'#c7d2fe'},
    })
  })

  it('shows source order without rendering private text or the absolute path', async () => {
    vi.mocked(previewPromptStructured).mockResolvedValue({agentId:'ada',teamId:'one',sections:[
      {kind:'agent',label:'First',content:'secret instructions',sourcePath:'/private/AGENT.md'},
      {kind:'agent',label:'Second',content:'more instructions',sourcePath:'/private/AGENT.md'},
    ]})
    open('?team=one&panel=Context')
    expect(await screen.findByRole('list')).toHaveTextContent(/First.*Second.*Repeated source/)
    expect(screen.getByText(/heartbeat/i)).toHaveTextContent(/chat/i)
    expect(document.body.textContent).not.toMatch(/private|secret instructions/)
    expect(previewPromptStructured).toHaveBeenCalledWith('ada','one')
    expect(screen.getByRole('link',{name:'Prompt editor'})).toHaveAttribute('href','/agents/ada?tab=prompt&teamId=one')
  })
})

it('may choose the first active membership on the Worlds profile route', async () => {
  const chat = vi.fn()
  render(<AgentProfile id="ada" scope="local" roster={roster} query="" clear={vi.fn()} onChat={chat} onReport={vi.fn()} allowDefaultTeam/>,
    {initialEntries:['/profile/ada']})
  const button = await screen.findByRole('button',{name:'Chat'})
  expect(button).toBeEnabled()
  expect(getTeamRunAccounting).toHaveBeenCalledWith('one','ada')
  fireEvent.click(button)
  expect(chat).toHaveBeenCalledWith(conversationKey({...agent,teamId:'one'}))
})

it('keeps tracked reports scoped to the selected membership', async () => {
  const feed = {mode:'stream' as const,lastEventAt:10,reconnects:0,lastError:null,runs:[
    {teamId:'one',agentId:'ada',runId:'first',state:'paused'},
    {teamId:'two',agentId:'ada',runId:'second'},
  ]}
  render(<AgentProfile id="ada" scope="local" roster={roster} query="" clear={vi.fn()} onChat={vi.fn()} onReport={vi.fn()} feed={feed}/>,
    {initialEntries:['/agents/ada/profile']})
  const choice = await screen.findByRole('combobox')
  expect(screen.queryByLabelText('Tracked runs')).toBeNull()
  fireEvent.change(choice,{target:{value:'one'}})
  expect(screen.getByLabelText('Tracked runs')).toHaveTextContent('Paused · one')
  expect(screen.getByLabelText('Tracked runs')).not.toHaveTextContent('second')
  fireEvent.change(choice,{target:{value:'two'}})
  expect(screen.getByLabelText('Tracked runs')).toHaveTextContent('Running · two')
  expect(screen.getByLabelText('Tracked runs')).not.toHaveTextContent('first')
})
