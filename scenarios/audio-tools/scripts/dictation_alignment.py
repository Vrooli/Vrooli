"""Minimum word edits shared by the writing critic and dictation benchmark."""

MATCH, SUBSTITUTE, DELETE, INSERT = range(4)
NAMES = ("match", "substitution", "deletion", "insertion")


def align(ref: list[str], hyp: list[str]) -> list[tuple[str, str | None, str | None]]:
    """Prefer a diagonal, then deletion, then insertion on equal costs."""
    if ref == hyp:
        return [("match", word, word) for word in ref]
    # Retain only the previous cost row and one direction byte per cell.
    width = len(hyp) + 1
    path = [bytearray([INSERT]) * width]
    previous = list(range(width))
    for i, word in enumerate(ref, 1):
        directions = bytearray(width)
        directions[0] = DELETE
        row = [i]
        for j, candidate in enumerate(hyp, 1):
            if word == candidate:
                row.append(previous[j - 1])
                continue
            diagonal, above, left = previous[j - 1], previous[j], row[-1]
            best = min(diagonal, above, left)
            directions[j] = SUBSTITUTE if best == diagonal else DELETE if best == above else INSERT
            row.append(best + 1)
        previous = row
        path.append(directions)

    ops = []
    i, j = len(ref), len(hyp)
    while i or j:
        step = path[i][j]
        i -= step != INSERT
        j -= step != DELETE
        ops.append((NAMES[step], None if step == INSERT else ref[i], None if step == DELETE else hyp[j]))
    ops.reverse()
    return ops
