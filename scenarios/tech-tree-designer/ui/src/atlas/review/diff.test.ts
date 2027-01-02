import { describe, expect, it } from 'vitest'
import { compare } from './diff'

describe('proposal text review', () => {
  it('shows edits around unchanged lines and preserves trailing newline changes', () => {
    expect(compare('before\nkeep\nthen', 'after\nkeep\nthen\n')).toEqual([
      {mark:'-',text:'before'}, {mark:'+',text:'after'}, {mark:' ',text:'keep'},
      {mark:' ',text:'then'}, {mark:'+',text:''},
    ])
  })
  it('preserves both sides of a large replacement without quadratic work', () => {
    const a = Array.from({length:2000}, (_,i)=>'old'+String(i)).join('\n')
    const b = Array.from({length:2000}, (_,i)=>'new'+String(i)).join('\n')
    const result = compare(a,b)
    expect(result.filter(row=>row.mark!=='+').map(row=>row.text).join('\n')).toEqual(a)
    expect(result.filter(row=>row.mark!=='-').map(row=>row.text).join('\n')).toEqual(b)
  })
})
