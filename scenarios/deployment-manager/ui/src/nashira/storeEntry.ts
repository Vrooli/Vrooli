// Store setup sends the destination, requirement and manual action together.
// Keep all three in the reviewed payload while showing the destination once.
export function storeEntry(issue: string) {
  const [destination, requirement, detail, ...more] = issue.split(" · ");
  if (
    !destination ||
    !requirement ||
    !detail ||
    more.length ||
    ![
      "Developer account",
      "Download website",
      "Business details",
      "Signing key",
      "Store listing",
    ].includes(requirement)
  )
    return;
  return { destination, requirement, detail };
}
