import { useMemo } from 'react'
import { useAtlas } from '../context'
import { portfolio } from './model'

export function usePortfolio() {
  const { docs, tiles } = useAtlas()
  return useMemo(() => portfolio(tiles, docs), [tiles, docs])
}
