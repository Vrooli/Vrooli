import { expect, it } from 'vitest'
import { scopedStorage, type LocalProfile } from '@/components/account/localProfile'
import { example, readPrompts, renderPrompt, savePrompts } from './promptTemplate'

function profile(scope:string): LocalProfile {
  return { scope, kind:'device', expiresAt:0, storage:scopedStorage(scope) }
}

it('substitutes once and reports each missing input once', () => {
  const values = new Map([['name','$& {{next}}'],['対象','  ']])
  expect(renderPrompt('{{name}} / {{ name }} / {{対象}} / {{対象}}',values)).toEqual({
    variables:['name','対象'], missing:['対象'], text:'$& {{next}} / $& {{next}} / {{対象}} / {{対象}}',
  })
})

it('persists only template fields, isolates profiles and rejects obsolete writes', () => {
  const a = profile('template-one')
  const b = profile('template-two')
  const record = {...example, values:{ models:'private' }}
  savePrompts(a,[],[record])
  expect(a.storage.getItem('library.prompts.v1')).not.toContain('private')
  expect(readPrompts(b)).toEqual([])
  expect(() => savePrompts(a,[],[])).toThrow()
  expect(readPrompts(a)).toEqual([example])
  savePrompts(a,[example],[])
})

it('preserves malformed storage and refuses temporary saves', () => {
  const a = profile('template-three')
  a.storage.setItem('library.prompts.v1','bad')
  expect(() => savePrompts(a,[],[example])).toThrow()
  expect(a.storage.getItem('library.prompts.v1')).toBe('bad')
  expect(() => savePrompts({...profile('template-four'),temporary:true},[],[example])).toThrow()
})
