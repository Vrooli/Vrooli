import {createContext, useContext} from 'react'
import type {Atlas} from './model'
export const AtlasContext = createContext<Atlas | null>(null)
export function useAtlas(): Atlas {
  const atlas = useContext(AtlasContext)
  if (!atlas) throw new Error('Atlas requires an active workspace')
  return atlas
}

// Native dialogs occupy a separate top layer. A notice behind that layer
// would hide a failed compare-and-swap from the person editing the draft.
export const SaveStatus = createContext<{message:string;conflict:string;keepDraft:()=>void;reload:()=>void}>({
  message:'',conflict:'',keepDraft:()=>undefined,reload:()=>undefined
})
