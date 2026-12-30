/**
 * Per-workspace localStorage outbox primitive.
 *
 * Entries are stored one key per record so independent tabs can write without
 * replacing a whole queue. Reads always go to the current storage. This helper
 * performs no reconciliation, retry, merge, or automatic edits.
 */

export interface WorkspaceOutboxOptions<T> {
  namespace: string
  key: (entry: T) => string
  accept: (entry: unknown, workspace: string) => entry is T
  compare: (a: T, b: T) => number
}

export interface WorkspaceOutbox<T> {
  list(workspace: string): T[]
  get(workspace: string, id: string): T | undefined
  put(workspace: string, entry: T): void
  remove(workspace: string, id: string): void
  subscribe(workspace: string, notify: () => void): () => void
  storageKey(workspace: string, id: string): string
}

function fail(message: string): never {
  throw new Error(`Workspace outbox: ${message}`)
}

function assertWorkspace(workspace: string): void {
  if (typeof workspace !== 'string' || workspace.length === 0) fail('invalid workspace')
}

function assertId(id: string): void {
  if (typeof id !== 'string' || id.length === 0) fail('invalid id')
}

// Keep browser exceptions and any serialized user data out of diagnostics.
function access<T>(operation: (storage: Storage) => T): T {
  try {
    return operation(globalThis.localStorage)
  } catch {
    fail('storage unavailable')
  }
}

function storageKeys(prefix: string): string[] {
  return access(storage => {
    const keys = new Set<string>()
    for (let index = 0, length = storage.length; index < length; index++) {
      const key = storage.key(index)
      if (key?.startsWith(prefix) && key.length > prefix.length) keys.add(key)
    }
    return [...keys]
  })
}

export function createWorkspaceOutbox<T>(options: WorkspaceOutboxOptions<T>): WorkspaceOutbox<T> {
  if (!options || typeof options !== 'object') fail('invalid options')
  const { namespace, key, accept, compare } = options
  if (typeof namespace !== 'string' || namespace.length === 0) fail('invalid namespace')
  if (typeof key !== 'function') fail('invalid key function')
  if (typeof accept !== 'function') fail('invalid accept function')
  if (typeof compare !== 'function') fail('invalid compare function')

  function prefixFor(workspace: string): string {
    try {
      return `${namespace}:${encodeURIComponent(workspace)}:`
    } catch {
      fail('invalid workspace')
    }
  }

  function storageKey(workspace: string, id: string): string {
    assertWorkspace(workspace)
    assertId(id)
    return `${prefixFor(workspace)}${id}`
  }

  function accepted(entry: unknown, workspace: string): entry is T {
    try {
      return accept(entry, workspace)
    } catch {
      return false
    }
  }

  function derivedKey(entry: T): string | undefined {
    try {
      const id = key(entry)
      return typeof id === 'string' && id.length > 0 ? id : undefined
    } catch {
      return undefined
    }
  }

  function parseEntry(
    raw: string | null,
    workspace: string,
    id: string,
  ): T | undefined {
    if (raw === null) return undefined
    let parsed: unknown
    try {
      parsed = JSON.parse(raw)
    } catch {
      return undefined
    }
    if (!accepted(parsed, workspace)) return undefined
    if (derivedKey(parsed) !== id) return undefined
    return parsed
  }

  return {
    storageKey,

    list(workspace) {
      assertWorkspace(workspace)
      const prefix = prefixFor(workspace)
      const entries: T[] = []
      for (const fullKey of storageKeys(prefix)) {
        const id = fullKey.slice(prefix.length)
        const entry = parseEntry(access(storage => storage.getItem(fullKey)), workspace, id)
        if (entry !== undefined) entries.push(entry)
      }
      return entries.sort(compare)
    },

    get(workspace, id) {
      assertWorkspace(workspace)
      assertId(id)
      return parseEntry(access(storage => storage.getItem(storageKey(workspace, id))), workspace, id)
    },

    put(workspace, entry) {
      assertWorkspace(workspace)
      if (!accepted(entry, workspace)) fail('invalid entry')
      const id = derivedKey(entry)
      if (id === undefined) fail('invalid entry key')
      const fullKey = storageKey(workspace, id)
      const existing = access(storage => storage.getItem(fullKey))
      if (existing !== null && parseEntry(existing, workspace, id) === undefined) {
        fail('existing entry is invalid')
      }
      let serialized: string | undefined
      try {
        serialized = JSON.stringify(entry)
      } catch {
        fail('entry is not serializable')
      }
      if (typeof serialized !== 'string' || parseEntry(serialized, workspace, id) === undefined) {
        fail('entry is not serializable')
      }
      access(storage => storage.setItem(fullKey, serialized))
    },

    remove(workspace, id) {
      assertWorkspace(workspace)
      assertId(id)
      const fullKey = storageKey(workspace, id)
      const raw = access(storage => storage.getItem(fullKey))
      if (raw === null) return
      if (parseEntry(raw, workspace, id) === undefined) fail('existing entry is invalid')
      access(storage => storage.removeItem(fullKey))
    },

    subscribe(workspace, notify) {
      assertWorkspace(workspace)
      if (typeof notify !== 'function') fail('invalid notify function')
      const view = typeof window !== 'undefined' ? window : undefined
      if (!view || typeof view.addEventListener !== 'function') return () => {}
      const prefix = prefixFor(workspace)
      const listener = (event: StorageEvent): void => {
        const area = event.storageArea
        if (area) {
          try {
            if (area !== view.localStorage) return
          } catch {
            return
          }
        }
        if (event.key === null) {
          notify()
          return
        }
        if (typeof event.key === 'string' && event.key.startsWith(prefix)) notify()
      }
      view.addEventListener('storage', listener)
      let active = true
      return () => {
        if (!active) return
        active = false
        view.removeEventListener('storage', listener)
      }
    },
  }
}
