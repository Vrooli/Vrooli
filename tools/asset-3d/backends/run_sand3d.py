"""Confined Sand3D program runner for tools/asset-3d.

Usage (with the Python 3.13 + sand3d/bpy venv):
  python run_sand3d.py --program source/program.py --out raw.glb --form parts --receipt receipt.json

Dust output is model-generated code. This runner applies a static AST policy,
restricted builtins/imports, blocks Sand3D file I/O except our own export,
runs in the caller-provided temporary working directory with resource limits,
and exports the first top-level part function (or the object passed to
s3d.export for flat programs). It is a practical local safeguard, not a
replacement for OS/container isolation when processing hostile input.
"""
from __future__ import annotations

import argparse
import ast
import builtins
import hashlib
import json
import os
import re
import resource
import sys
import time
from pathlib import Path

ALLOWED_MODULES = {
    "sand3d", "sky3d", "math", "cmath", "random", "numpy", "mathutils",
    "itertools", "functools", "collections", "colorsys", "statistics", "bisect",
    "heapq", "copy", "__future__",
}
DENIED_NAMES = {
    "open", "exec", "eval", "compile", "__import__", "globals", "locals", "vars",
    "dir", "input", "breakpoint", "help", "setattr", "delattr", "memoryview",
    "exit", "quit",
}
DENIED_ATTRIBUTES = {
    "system", "popen", "spawnl", "spawnv", "execv", "execve", "open", "environ",
    "getenv", "putenv", "modules", "builtins", "import_module", "loader", "globals",
    "locals", "ctypes", "tofile", "dump", "dumps", "save", "save_render", "filepath",
    "filepath_raw", "directory", "library", "libraries", "ops", "context", "texts",
    "modifiers", "node_tree", "handlers", "animation_data", "rna_type",
}
SAFE_DUNDERS = {"__name__", "__init__", "__repr__", "__str__", "__len__", "__iter__", "__next__", "__getitem__", "__call__"}
SAFE_BUILTINS = [
    "abs", "all", "any", "ascii", "bin", "bool", "bytearray", "bytes", "callable",
    "chr", "complex", "dict", "divmod", "enumerate", "filter", "float", "frozenset",
    "hash", "hex", "id", "int", "isinstance", "issubclass", "iter", "len", "list",
    "map", "max", "min", "next", "oct", "ord", "pow", "print", "range", "repr",
    "reversed", "round", "set", "slice", "sorted", "str", "sum", "tuple", "zip",
    "format", "object", "classmethod", "staticmethod", "property", "super",
    "NotImplemented", "Ellipsis", "None", "True", "False", "__build_class__",
]


class PolicyError(Exception):
    pass


def check_policy(source: str) -> ast.Module:
    if len(source) > 1_000_000:
        raise PolicyError("program exceeds 1 MB")
    try:
        tree = ast.parse(source, filename="program.py")
    except SyntaxError as exc:
        raise PolicyError(f"program is not valid Python: {exc}") from exc
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            for alias in node.names:
                top = alias.name.split(".")[0]
                if top not in ALLOWED_MODULES:
                    raise PolicyError(f"import of {alias.name!r} is not allowed")
        elif isinstance(node, ast.ImportFrom):
            if node.level:
                raise PolicyError("relative imports are not allowed")
            module = (node.module or "").split(".")[0]
            if module not in ALLOWED_MODULES:
                raise PolicyError(f"import from {node.module!r} is not allowed")
            if module in ("sand3d", "sky3d"):
                for alias in node.names:
                    if alias.name in ("export", "fingerprint", "text_file"):
                        raise PolicyError(f"sand3d.{alias.name} is not available to programs")
        elif isinstance(node, ast.Attribute):
            if node.attr.startswith("_") and node.attr not in SAFE_DUNDERS:
                raise PolicyError(f"private attribute access is not allowed: {node.attr}")
            if node.attr in DENIED_ATTRIBUTES:
                raise PolicyError(f"attribute {node.attr!r} is not allowed")
        elif isinstance(node, ast.Name):
            if node.id in DENIED_NAMES:
                raise PolicyError(f"name {node.id!r} is not allowed")
            if node.id.startswith("__") and node.id not in SAFE_DUNDERS and node.id not in ("__file__", "__debug__"):
                raise PolicyError(f"dunder name {node.id!r} is not allowed")
    return tree


def _safe_import(name, globals=None, locals=None, fromlist=(), level=0):
    if level:
        raise PolicyError("relative import is not allowed")
    top = name.split(".")[0]
    if top not in ALLOWED_MODULES or (name != top and name not in ("numpy.random", "numpy.linalg")):
        raise PolicyError(f"import of {name!r} is not allowed")
    if top == "sky3d":
        return __import__("sand3d")
    return __import__(name, globals, locals, fromlist, 0)


def _safe_getattr(obj, name, *default):
    if not isinstance(name, str):
        raise TypeError("attribute name must be a string")
    if (name.startswith("_") and name not in SAFE_DUNDERS) or name in DENIED_ATTRIBUTES:
        raise PolicyError(f"attribute {name!r} is not allowed")
    return getattr(obj, name, *default)


def _safe_type(obj):
    return type(obj)


def _restricted_builtins() -> dict:
    table = {}
    for name in SAFE_BUILTINS:
        if hasattr(builtins, name):
            table[name] = getattr(builtins, name)
    for name in dir(builtins):
        value = getattr(builtins, name)
        if isinstance(value, type) and issubclass(value, BaseException):
            table[name] = value
    table.update({"__import__": _safe_import, "getattr": _safe_getattr, "hasattr": lambda o, n: _hasattr(o, n), "type": _safe_type})
    return table


def _hasattr(obj, name):
    try:
        _safe_getattr(obj, name)
        return True
    except (PolicyError, AttributeError):
        return False


def _strip_fences(text: str) -> str:
    text = text.strip()
    if text.startswith("```"):
        lines = text.splitlines()
        if lines and lines[0].startswith("```"):
            lines = lines[1:]
        if lines and lines[-1].strip() == "```":
            lines = lines[:-1]
        text = "\n".join(lines)
    return text.strip() + "\n"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--program", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--receipt", required=True)
    parser.add_argument("--form", choices=("auto", "parts", "flat"), default="auto")
    args = parser.parse_args()

    try:
        resource.setrlimit(resource.RLIMIT_CPU, (180, 180))
        resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
        resource.setrlimit(resource.RLIMIT_FSIZE, (200 * 1024 * 1024, 200 * 1024 * 1024))
    except (ValueError, OSError):
        pass

    program_path = Path(args.program)
    source = _strip_fences(program_path.read_text(encoding="utf-8"))
    started = time.time()
    receipt = {
        "schema": "vrooli.asset-3d.sand3d-execution/v1",
        "program_sha256": hashlib.sha256(source.encode("utf-8")).hexdigest(),
        "form": args.form,
        "status": "failed",
        "python": sys.version.split()[0],
    }
    try:
        tree = check_policy(source)
        import bpy
        import sand3d as s3d

        real_export = s3d.export
        captured = []

        def capture_export(root, *a, **kw):
            captured.append(root)
            return None

        s3d.export = capture_export
        try:
            import sand3d.assembly as s3d_assembly
            if hasattr(s3d_assembly, "export"):
                s3d_assembly.export = capture_export
        except Exception:
            pass
        fingerprint = getattr(s3d, "fingerprint", None)
        if fingerprint is not None:
            s3d.fingerprint = lambda *a, **kw: (_ for _ in ()).throw(PolicyError("fingerprint unavailable"))

        form = args.form
        if form == "auto":
            has_function = any(isinstance(n, ast.FunctionDef) and not n.name.startswith("_") for n in tree.body)
            calls_export = any(isinstance(n, ast.Call) and isinstance(n.func, ast.Attribute) and n.func.attr == "export" for n in ast.walk(tree))
            form = "parts" if has_function and not calls_export else "flat"
        receipt["form"] = form
        code = compile(tree, "program.py", "exec")
        bpy.ops.wm.read_factory_settings(use_empty=True)
        scope = {"__name__": "__main__" if form == "flat" else "__sand3d__", "__builtins__": _restricted_builtins()}
        exec(code, scope, scope)
        root = None
        if form == "flat":
            if captured:
                root = captured[-1]
            else:
                # A flat program leaves its solid in the Blender scene; collect top-level meshes.
                meshes = [obj for obj in bpy.context.scene.objects if obj.type == "MESH" and obj.parent is None]
                if len(meshes) == 1:
                    root = meshes[0]
                elif meshes:
                    try:
                        root = s3d.assembly("asset", *meshes)
                    except Exception:
                        root = meshes[0]
        else:
            functions = [n for n in tree.body if isinstance(n, ast.FunctionDef) and not n.name.startswith("_")]
            if not functions:
                raise PolicyError("parts program defines no top-level object function")
            fn_name = functions[0].name
            receipt["entry_function"] = fn_name
            fn = scope.get(fn_name)
            if not callable(fn):
                raise PolicyError(f"entry function {fn_name} is missing after execution")
            root = fn()
            if hasattr(root, "root") and not isinstance(root, type(None)):
                try:
                    root = root.root
                except Exception:
                    pass
            if captured and root is None:
                root = captured[-1]
        if root is None:
            raise RuntimeError("program returned no Sand3D object and called s3d.export with none")
        out = Path(args.out)
        out.parent.mkdir(parents=True, exist_ok=True)
        real_export(root, str(out))
        if not out.is_file() or out.read_bytes()[:4] != b"glTF":
            raise RuntimeError("Sand3D export did not write a valid GLB")
        receipt.update({
            "status": "ok",
            "output": str(out),
            "output_bytes": out.stat().st_size,
            "output_sha256": hashlib.sha256(out.read_bytes()).hexdigest(),
            "latency_s": round(time.time() - started, 3),
        })
    except Exception as exc:  # noqa: BLE001
        receipt.update({"status": "failed", "error": f"{type(exc).__name__}: {exc}", "latency_s": round(time.time() - started, 3)})
    Path(args.receipt).parent.mkdir(parents=True, exist_ok=True)
    Path(args.receipt).write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(receipt))
    return 0 if receipt["status"] == "ok" else 1


if __name__ == "__main__":
    raise SystemExit(main())
