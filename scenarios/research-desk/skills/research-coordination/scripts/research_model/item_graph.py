"""Supply a topological index for the explicit item graph; Lean checks every edge and id."""


def topological_index(items: list[dict]) -> dict[str, int]:
    ids = list(dict.fromkeys(item["id"] for item in items))
    known = set(ids)
    prerequisites = {ident: [] for ident in ids}
    dependents = {ident: [] for ident in ids}
    for item in items:
        ident = item["id"]
        prerequisites[ident].extend(dep for dep in dict.fromkeys(item["deps"]) if dep in known)
    for ident, deps in prerequisites.items():
        for dep in deps:
            dependents[dep].append(ident)

    ready = [ident for ident in ids if not prerequisites[ident]]
    ordered = []
    while ready:
        ident = ready.pop(0)
        ordered.append(ident)
        for dependent in dependents[ident]:
            prerequisites[dependent].remove(ident)
            if not prerequisites[dependent] and dependent not in ordered and dependent not in ready:
                ready.append(dependent)
    ordered.extend(ident for ident in ids if ident not in ordered)
    return {ident: index for index, ident in enumerate(ordered)}


def ranked_items(items: list[dict]) -> list[dict]:
    ranks = topological_index(items)
    return [{**item, "topological_index": ranks[item["id"]]} for item in items]
