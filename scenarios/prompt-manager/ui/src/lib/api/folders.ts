import { z } from 'zod'
import { buildApiUrl } from '@vrooli/api-base'

export const folderRootSchema = z.object({
  id: z.string().min(1),
  name: z.string(),
  linked: z.boolean(),
})

export const folderDirectorySchema = z.object({
  adapter: z.literal('folder/v1'),
  readOnly: z.literal(true),
  enabled: z.boolean(),
  roots: z.array(folderRootSchema),
})

export const folderReportSchema = z.object({
  root: folderRootSchema,
  status: z.enum(['available', 'missing', 'partial', 'unlinked']),
  readOnly: z.literal(true),
  duplicates: z.number().int().nonnegative(),
  matches: z.array(z.object({ id: z.string(), name: z.string(), path: z.string() })),
})

export type FolderRoot = z.infer<typeof folderRootSchema>
export type FolderDirectory = z.infer<typeof folderDirectorySchema>
export type FolderReport = z.infer<typeof folderReportSchema>
export type FolderAction = 'preview' | 'link' | 'unlink'

export async function requestFolderSource(
  signal: AbortSignal,
  action?: FolderAction,
  id?: string,
): Promise<unknown> {
  const url = buildApiUrl('/api/v1/agent-folders' + (action ? '/' + action : ''))
  const response = await fetch(url, {
    signal,
    cache: 'no-store',
    ...(action && {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id }),
    }),
  })
  if (!response.ok) throw new Error(String(response.status))
  return response.json()
}

export async function listFolderDirectory(signal: AbortSignal): Promise<FolderDirectory> {
  return folderDirectorySchema.parse(await requestFolderSource(signal))
}
