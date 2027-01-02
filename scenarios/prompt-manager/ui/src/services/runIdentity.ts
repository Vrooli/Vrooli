// Agent Manager identifiers are canonical nonzero UUIDs. The nil UUID
// represents an absent binding, never an addressable run or task.
export function isOwnerId(id: string) {
  return id !== '00000000-0000-0000-0000-000000000000' &&
    /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/.test(id)
}
