/** Minimal roster shapes shared by the Worlds shell and legacy HUD components. */
export interface AgentColors {
  body: string
  head: string
  accent: string
}

export interface AgentInput {
  id: string
  name: string
  colors?: Partial<AgentColors>
  skillCount?: number
  memberType?: 'employee' | 'contractor'
}

export interface TeamInput {
  id: string
  name: string
  memberIds: string[]
  managedTeamIds?: string[]
}

export type ActorState = 'idle' | 'walkingToDesk' | 'working' | 'failed' | 'walkingToTable' | 'gathered' | 'socializing'

export interface RunningAgent {
  agentId: string
  teamId?: string
  runId: string
  state?: string
  startedAt?: number
}
