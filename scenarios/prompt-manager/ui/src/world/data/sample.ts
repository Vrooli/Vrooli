import type { WorldRoster } from './roster'

/**
 * Simulated agents used by the first-run world sample. They are synthetic
 * identities local to the browser preview and never address a real run.
 */
export const sampleRoster: WorldRoster = {
  teams: [
    { id: 'sample-research', name: 'Local runtimes', memberIds: ['sample-pip', 'sample-lumi'] },
    { id: 'sample-studio', name: 'Studio', memberIds: ['sample-nova', 'sample-moss'] },
    { id: 'sample-field', name: 'Field guide', memberIds: ['sample-echo'] },
  ],
  agents: [
    {
      id: 'sample-pip',
      name: 'Pip',
      colors: { body: '#ffcc56', head: '#ffe6a3', accent: '#ff8a5c' },
      skillCount: 4,
      memberType: 'employee',
    },
    {
      id: 'sample-nova',
      name: 'Nova',
      colors: { body: '#f2a7b8', head: '#ffd6df', accent: '#c75b86' },
      skillCount: 3,
      memberType: 'employee',
    },
    {
      id: 'sample-moss',
      name: 'Moss',
      colors: { body: '#6fc3a8', head: '#c4f0df', accent: '#3b8268' },
      skillCount: 2,
      memberType: 'employee',
    },
    {
      id: 'sample-echo',
      name: 'Echo',
      colors: { body: '#9b8bf0', head: '#ded6ff', accent: '#6d5ac4' },
      skillCount: 3,
      memberType: 'employee',
    },
    {
      id: 'sample-lumi',
      name: 'Lumi',
      colors: { body: '#ff9f6b', head: '#ffd8bc', accent: '#b56a3c' },
      skillCount: 5,
      memberType: 'employee',
    },
  ],
  ready: true,
  chatReady: false,
}

/** Illustrative observed states for the first-run sample only. */
export const sampleStates: Record<string, { state: 'working' | 'idle'; ownerState?: string }> = {
  'sample-pip': { state: 'working' },
  'sample-nova': { state: 'idle' },
  'sample-moss': { state: 'working' },
  'sample-echo': { state: 'idle', ownerState: 'needs_review' },
  'sample-lumi': { state: 'idle' },
}
