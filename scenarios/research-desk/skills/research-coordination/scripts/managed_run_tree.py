"""Read one exact, complete Agent Manager hierarchy for a research commission."""

import json
import shutil
import subprocess
from uuid import UUID


def verified_run_tree(root_run_id: str) -> dict[str, dict]:
    """Index by canonical run ID only after every edge and the total count agree."""
    if not isinstance(root_run_id, str) or str(UUID(root_run_id)) != root_run_id:
        raise ValueError("expected a canonical Agent Manager root UUID")
    executable = shutil.which("agent-manager")
    if executable is None:
        raise ValueError("cannot verify nested actor lineage: agent-manager CLI is unavailable")
    try:
        result = subprocess.run(
            [executable, "run", "tree", root_run_id, "--json"],
            text=True, capture_output=True, check=False, timeout=30,
        )
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise ValueError("cannot verify nested actor lineage through Agent Manager") from exc
    if result.returncode != 0:
        raise ValueError("Agent Manager refused to verify the commission run tree")
    try:
        tree = json.loads(result.stdout)
        root = tree["root"]
        if not isinstance(root, dict) or root.get("run_id") != root_run_id:
            raise ValueError("tree root does not match launch root")
        if tree.get("truncated", False) is not False:
            raise ValueError("tree is truncated")
        expected_count = tree.get("node_count")
        if type(expected_count) is not int or expected_count < 1:
            raise ValueError("tree node count is invalid")
        nodes = {}

        def visit(node: dict, expected_parent: str | None, expected_depth: int) -> None:
            if not isinstance(node, dict):
                raise ValueError("tree node is invalid")
            run_id = node.get("run_id")
            if not isinstance(run_id, str) or str(UUID(run_id)) != run_id:
                raise ValueError("tree node run ID is not a canonical UUID")
            parent_id = node.get("parent_run_id")
            depth = node.get("depth", 0 if expected_depth == 0 else None)
            if parent_id != expected_parent or type(depth) is not int or depth != expected_depth:
                raise ValueError("tree parent edge or depth is inconsistent")
            if run_id in nodes:
                raise ValueError("tree contains a duplicate run ID")
            nodes[run_id] = node
            children = node.get("children", [])
            if not isinstance(children, list):
                raise ValueError("tree children are invalid")
            for child in children:
                visit(child, run_id, expected_depth + 1)

        visit(root, None, 0)
        if len(nodes) != expected_count:
            raise ValueError(f"tree count is wrong ({len(nodes)}/{expected_count})")
        return nodes
    except (KeyError, TypeError, ValueError, RecursionError) as exc:
        raise ValueError(f"Agent Manager run tree is incomplete or does not prove unique membership: {exc}") from None
