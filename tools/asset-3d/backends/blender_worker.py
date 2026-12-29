"""Blender-side worker for tools/asset-3d.

Run with:
  blender --background --python tools/asset-3d/backends/blender_worker.py -- <spec.json>

Modes:
  normalize        import a mesh, scale to metres, center on X/Y with base at Z=0,
                   export canonical GLB + LODs + mesh inspection + staged preview PNG.
  prepare_targets  export interchange formats, extract C++ arrays, voxelize for
                   Minecraft/Roblox and build a staged editable .blend scene.
  make_fixture     create a small deterministic GLB (used by tests and smoke runs).

The worker uses only Blender's Python API and writes files named by the spec.
"""
from __future__ import annotations

import json
import math
import os
import sys
from collections import deque
from pathlib import Path

import bpy
import bmesh
from mathutils import Matrix, Vector


def load_spec() -> dict:
    argv = sys.argv
    if "--" not in argv:
        raise SystemExit("usage: blender --background --python blender_worker.py -- <spec.json>")
    spec_path = argv[argv.index("--") + 1]
    return json.loads(Path(spec_path).read_text(encoding="utf-8"))


def write_json(path: str | Path, value) -> None:
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")


def reset_scene() -> None:
    bpy.ops.wm.read_factory_settings(use_empty=True)


def import_mesh(path: str | Path) -> None:
    path = Path(path)
    suffix = path.suffix.lower()
    if suffix in (".glb", ".gltf"):
        bpy.ops.import_scene.gltf(filepath=str(path))
    elif suffix == ".obj":
        bpy.ops.wm.obj_import(filepath=str(path))
    elif suffix == ".stl":
        bpy.ops.wm.stl_import(filepath=str(path))
    elif suffix == ".fbx":
        bpy.ops.import_scene.fbx(filepath=str(path))
    else:
        raise ValueError(f"unsupported mesh format: {suffix}")


def mesh_objects() -> list:
    return [obj for obj in bpy.context.scene.objects if obj.type == "MESH"]


def world_bounds(objects=None) -> tuple[Vector, Vector]:
    objects = objects if objects is not None else mesh_objects()
    if not objects:
        raise ValueError("scene has no mesh objects")
    bpy.context.view_layer.update()
    lo = Vector((float("inf"), float("inf"), float("inf")))
    hi = Vector((float("-inf"), float("-inf"), float("-inf")))
    for obj in objects:
        for corner in obj.bound_box:
            p = obj.matrix_world @ Vector(corner)
            for axis in range(3):
                lo[axis] = min(lo[axis], p[axis])
                hi[axis] = max(hi[axis], p[axis])
    if not all(math.isfinite(v) for v in (*lo, *hi)):
        raise ValueError("mesh bounds are not finite")
    return lo, hi


def export_glb(path: str | Path, selection: bool = False) -> None:
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    kwargs = dict(
        filepath=str(path),
        export_format="GLB",
        use_selection=selection,
        export_apply=True,
        export_yup=True,
        export_materials="EXPORT",
        export_extras=True,
    )
    try:
        result = bpy.ops.export_scene.gltf(**kwargs)
    except TypeError:
        kwargs.pop("export_extras", None)
        result = bpy.ops.export_scene.gltf(**kwargs)
    if result != {"FINISHED"}:
        raise RuntimeError("Blender GLB export failed")


def normalize_scene(spec: dict) -> dict:
    reset_scene()
    import_mesh(spec["input"])
    target_meters = float(spec["target_meters"])
    lo, hi = world_bounds()
    extents = hi - lo
    max_extent = max(extents.x, extents.y, extents.z)
    if not (max_extent > 0):
        raise ValueError("input mesh has zero extent")
    scale = target_meters / max_extent
    center = Vector(((lo.x + hi.x) / 2.0, (lo.y + hi.y) / 2.0, lo.z))
    transform = Matrix.Scale(scale, 4) @ Matrix.Translation(-center)
    for obj in list(bpy.context.scene.objects):
        if obj.parent is None:
            obj.matrix_world = transform @ obj.matrix_world
    bpy.context.view_layer.update()

    output_dir = Path(spec["out_dir"])
    mesh_dir = output_dir / "mesh"
    mesh_dir.mkdir(parents=True, exist_ok=True)
    glb_path = mesh_dir / "model.glb"

    scene = bpy.context.scene
    scene["vrooli_asset_id"] = spec.get("asset_id", "")
    scene["vrooli_units"] = "metres"
    scene["vrooli_license"] = json.dumps(spec.get("license", {}), sort_keys=True)
    export_glb(glb_path)

    lo2, hi2 = world_bounds()
    inspection = inspect_scene(lo2, hi2, spec)
    write_json(spec["inspection_out"], inspection)

    lods = []
    for lod in spec.get("lods", []):
        lod_path = mesh_dir / "lods" / f"model.{lod['id']}.glb"
        export_decimated_lod(lod_path, float(lod["ratio"]))
        if lod_path.is_file():
            lods.append({"id": lod["id"], "ratio": float(lod["ratio"]), "path": str(lod_path.relative_to(output_dir))})
    inspection["lods"] = lods

    if spec.get("preview"):
        preview = spec["preview"]
        recipe = preview["recipe"]
        center2 = (lo2 + hi2) / 2.0
        radius = max((hi2 - lo2).x, (hi2 - lo2).y, (hi2 - lo2).z) / 2.0
        setup_staging(recipe, center2, radius, spec.get("seed", 1))
        render_still(preview["out_path"], recipe)
        inspection["preview_recipe"] = recipe.get("id", "")

    inspection["bounds_m"] = [list(lo2), list(hi2)]
    inspection["dimensions_m"] = [hi2.x - lo2.x, hi2.y - lo2.y, hi2.z - lo2.z]
    write_json(spec["inspection_out"], inspection)
    return {"status": "ok", "glb": str(glb_path), "inspection": inspection}


def inspect_scene(lo: Vector, hi: Vector, spec: dict) -> dict:
    objects = mesh_objects()
    vertices = 0
    triangles = 0
    polygons = 0
    materials = []
    has_colors = False
    non_manifold_edges = 0
    boundary_edges = 0
    object_records = []
    for obj in objects:
        mesh = obj.data
        vertices += len(mesh.vertices)
        polygons += len(mesh.polygons)
        mesh.calc_loop_triangles()
        triangles += len(mesh.loop_triangles)
        if getattr(mesh, "color_attributes", None) and len(mesh.color_attributes) > 0:
            has_colors = True
        for slot in obj.material_slots:
            if slot.material and slot.material.name not in materials:
                materials.append(slot.material.name)
        bm = bmesh.new()
        try:
            bm.from_mesh(mesh)
            for edge in bm.edges:
                if len(edge.link_faces) != 2:
                    boundary_edges += 1
                if not edge.is_manifold and len(edge.link_faces) > 2:
                    non_manifold_edges += 1
        finally:
            bm.free()
        object_records.append({"name": obj.name, "vertices": len(mesh.vertices), "triangles": len(mesh.loop_triangles)})
    return {
        "schema": "vrooli.asset-3d.mesh-inspection/v1",
        "asset_id": spec.get("asset_id", ""),
        "units": "metres",
        "objects": object_records,
        "vertices": vertices,
        "polygons": polygons,
        "triangles": triangles,
        "materials": materials,
        "has_vertex_colors": has_colors,
        "boundary_edges": boundary_edges,
        "non_manifold_edges": non_manifold_edges,
        "bounds_model_units": [list(lo), list(hi)],
        "scale_policy": "longest side scaled to the brief's largest_dimension_mm and converted to metres; hidden/occluded geometry is not verified",
    }


def export_decimated_lod(path: Path, ratio: float) -> None:
    ratio = max(0.02, min(1.0, ratio))
    copies = []
    for obj in list(mesh_objects()):
        copy = obj.copy()
        copy.data = obj.data.copy()
        copy.parent = None
        bpy.context.collection.objects.link(copy)
        copy.matrix_world = obj.matrix_world.copy()
        copies.append(copy)
    try:
        for copy in copies:
            mod = copy.modifiers.new(name="lod_decimate", type="DECIMATE")
            mod.ratio = ratio
            bpy.ops.object.select_all(action="DESELECT")
            bpy.context.view_layer.objects.active = copy
            copy.select_set(True)
            bpy.ops.object.modifier_apply(modifier=mod.name)
        bpy.ops.object.select_all(action="DESELECT")
        for copy in copies:
            copy.select_set(True)
        bpy.context.view_layer.objects.active = copies[0] if copies else None
        export_glb(path, selection=True)
    finally:
        bpy.ops.object.select_all(action="DESELECT")
        for copy in copies:
            data = copy.data
            bpy.data.objects.remove(copy, do_unlink=True)
            if data.users == 0:
                bpy.data.meshes.remove(data)


# ---------------------------------------------------------------------------
# Staging and preview
# ---------------------------------------------------------------------------


def _linear_to_srgb(value: float) -> float:
    value = max(0.0, min(1.0, float(value)))
    if value <= 0.0031308:
        return value * 12.92
    return 1.055 * (value ** (1.0 / 2.4)) - 0.055


def _srgb_to_linear(value: float) -> float:
    value = max(0.0, min(1.0, float(value)))
    if value <= 0.04045:
        return value / 12.92
    return ((value + 0.055) / 1.055) ** 2.4


def _color3(values, default=(0.9, 0.9, 0.9)) -> tuple[float, float, float]:
    if not values or len(values) < 3:
        values = default
    return (_srgb_to_linear(values[0]), _srgb_to_linear(values[1]), _srgb_to_linear(values[2]))


def _make_material(name: str, color, roughness: float = 0.6):
    mat = bpy.data.materials.new(name)
    mat.use_nodes = True
    bsdf = mat.node_tree.nodes.get("Principled BSDF")
    if bsdf:
        bsdf.inputs["Base Color"].default_value = (color[0], color[1], color[2], 1.0)
        if "Roughness" in bsdf.inputs:
            bsdf.inputs["Roughness"].default_value = roughness
    mat.diffuse_color = (color[0], color[1], color[2], 1.0)
    return mat


def setup_staging(recipe: dict, center: Vector, radius: float, seed: int = 1) -> dict:
    scene = bpy.context.scene
    # Remove imported cameras/lights so the staging recipe is authoritative.
    for obj in list(scene.objects):
        if obj.type in {"CAMERA", "LIGHT"}:
            bpy.data.objects.remove(obj, do_unlink=True)

    camera_cfg = recipe.get("camera", {})
    direction = Vector(camera_cfg.get("direction", [1.25, -1.75, 1.05]))
    if direction.length == 0:
        direction = Vector((1, -1, 1))
    direction.normalize()
    focal = float(camera_cfg.get("focal_length_mm", 50))
    sensor = float(camera_cfg.get("sensor_width_mm", 36))
    margin = float(camera_cfg.get("framing_margin", 1.2))
    fov = 2.0 * math.atan(sensor / (2.0 * focal))
    distance = (radius / max(0.15, math.sin(fov / 2.0))) * margin
    cam_data = bpy.data.cameras.new("StagingCamera")
    cam_data.lens = focal
    cam_data.sensor_width = sensor
    cam_data.clip_start = max(radius / 200.0, 0.0001)
    cam_data.clip_end = max(radius * 2000.0, 100.0)
    cam = bpy.data.objects.new("StagingCamera", cam_data)
    scene.collection.objects.link(cam)
    cam.location = center + direction * distance
    cam.rotation_euler = (center - cam.location).to_track_quat("-Z", "Y").to_euler()
    scene.camera = cam

    world_cfg = recipe.get("world", {})
    world = bpy.data.worlds.get("StagingWorld") or bpy.data.worlds.new("StagingWorld")
    world.use_nodes = True
    background = world.node_tree.nodes.get("Background")
    if background:
        color = _color3(world_cfg.get("color"), (0.62, 0.59, 0.55))
        background.inputs[0].default_value = (color[0], color[1], color[2], 1.0)
        background.inputs[1].default_value = float(world_cfg.get("strength", 0.8))
    scene.world = world

    ground_cfg = recipe.get("ground", {})
    if ground_cfg.get("enabled", True):
        size = max(radius * float(ground_cfg.get("size_multiplier", 40.0)), 1.0)
        bpy.ops.mesh.primitive_plane_add(size=size, location=(center.x, center.y, 0.0))
        plane = bpy.context.active_object
        plane.name = "StagingGround"
        ground_color = _color3(ground_cfg.get("color"), (0.76, 0.72, 0.66))
        plane.data.materials.append(_make_material("StagingGroundMat", ground_color, float(ground_cfg.get("roughness", 0.7))))

    for spec in recipe.get("lights", []):
        ltype = spec.get("type", "AREA").upper()
        ldata = bpy.data.lights.new(spec.get("name", "Light"), ltype)
        ldir = Vector(spec.get("direction", [1.5, -1.8, 2.4]))
        if ldir.length == 0:
            ldir = Vector((1, -1, 2))
        ldir.normalize()
        lobj = bpy.data.objects.new(spec.get("name", "Light"), ldata)
        scene.collection.objects.link(lobj)
        color = _color3(spec.get("color"), (1.0, 1.0, 1.0))
        ldata.color = (color[0], color[1], color[2])
        if ltype == "SUN":
            ldata.energy = float(spec.get("energy", 3.0))
            lobj.location = center + ldir * max(radius * 6.0, 2.0)
            lobj.rotation_euler = (-ldir).to_track_quat("-Z", "Y").to_euler()
        else:
            if hasattr(ldata, "shape"):
                ldata.shape = "DISK"
            scale = max(radius / 0.25, 0.15) ** 2
            ldata.energy = float(spec.get("energy", 300.0)) * scale
            if hasattr(ldata, "size"):
                ldata.size = max(radius * float(spec.get("size_multiplier", 2.5)), 0.02)
            lobj.location = center + ldir * max(radius * float(spec.get("distance_multiplier", 2.6)), 0.05)
            lobj.rotation_euler = (center - lobj.location).to_track_quat("-Z", "Y").to_euler()

    render_cfg = recipe.get("render", {})
    scene.render.engine = render_cfg.get("engine", "CYCLES") or "CYCLES"
    if scene.render.engine == "CYCLES":
        scene.cycles.device = "CPU"
        scene.cycles.samples = int(render_cfg.get("samples", 16))
        scene.cycles.use_denoising = False
    scene.render.resolution_x = int(render_cfg.get("resolution", 768))
    scene.render.resolution_y = int(render_cfg.get("resolution", 768))
    scene.render.resolution_percentage = 100
    scene.render.film_transparent = bool(render_cfg.get("transparent", False))
    scene.render.image_settings.file_format = "PNG"
    scene.render.image_settings.color_mode = "RGB"
    scene.cycles.seed = int(seed)
    return {
        "recipe_id": recipe.get("id", ""),
        "camera": {"focal_length_mm": focal, "direction": list(direction), "distance": distance},
        "center": list(center),
        "radius": radius,
        "lights": [l.get("name") for l in recipe.get("lights", [])],
        "world_color": world_cfg.get("color", []),
        "ground_enabled": bool(ground_cfg.get("enabled", True)),
        "render": scene.render.engine,
    }


def render_still(path: str | Path, recipe: dict) -> None:
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    scene = bpy.context.scene
    scene.render.filepath = str(path)
    bpy.ops.render.render(write_still=True)
    if not path.is_file():
        raise RuntimeError("Blender render did not write preview PNG")


# ---------------------------------------------------------------------------
# Target preparation
# ---------------------------------------------------------------------------


def export_interchange(path: str | Path, fmt: str) -> None:
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    if fmt == "obj":
        try:
            result = bpy.ops.wm.obj_export(filepath=str(path), export_selected_objects=False, export_materials=True)
        except Exception:
            result = bpy.ops.wm.obj_export(filepath=str(path))
        if result != {"FINISHED"}:
            raise RuntimeError("OBJ export failed")
    elif fmt == "fbx":
        result = bpy.ops.export_scene.fbx(filepath=str(path), use_selection=False, apply_scale_options="FBX_SCALE_ALL", path_mode="AUTO")
        if result != {"FINISHED"}:
            raise RuntimeError("FBX export failed")
    elif fmt == "stl":
        try:
            result = bpy.ops.export_mesh.stl(filepath=str(path), use_selection=False)
        except Exception:
            result = bpy.ops.wm.stl_export(filepath=str(path))
        if result != {"FINISHED"}:
            raise RuntimeError("STL export failed")
    else:
        raise ValueError(f"unknown interchange format {fmt}")


def _material_color(obj, material_index: int) -> tuple[float, float, float]:
    if obj.material_slots and material_index < len(obj.material_slots):
        mat = obj.material_slots[material_index].material
        if mat:
            if mat.use_nodes and mat.node_tree:
                for node in mat.node_tree.nodes:
                    if node.type == "BSDF_PRINCIPLED":
                        base = node.inputs.get("Base Color")
                        if base is not None:
                            c = base.default_value
                            return (_linear_to_srgb(c[0]), _linear_to_srgb(c[1]), _linear_to_srgb(c[2]))
            c = mat.diffuse_color
            return (_linear_to_srgb(c[0]), _linear_to_srgb(c[1]), _linear_to_srgb(c[2]))
    return (0.72, 0.72, 0.72)


def _copy_objects_for_decimation(ratio: float) -> list:
    copies = []
    for obj in list(mesh_objects()):
        copy = obj.copy()
        copy.data = obj.data.copy()
        copy.parent = None
        bpy.context.collection.objects.link(copy)
        copy.matrix_world = obj.matrix_world.copy()
        copies.append(copy)
    for copy in copies:
        mod = copy.modifiers.new(name="target_decimate", type="DECIMATE")
        mod.ratio = max(0.02, min(1.0, ratio))
        bpy.ops.object.select_all(action="DESELECT")
        bpy.context.view_layer.objects.active = copy
        copy.select_set(True)
        bpy.ops.object.modifier_apply(modifier=mod.name)
    return copies


def _mesh_triangle_data(objects, include_colors: bool = True):
    """Yield triangles as (vertex dicts, face normal) in world coordinates.

    Vertices are deduplicated per object/vertex index. Vertex normals come from
    the evaluated mesh; colors come from the active color attribute (converted
    to sRGB) or the material's base colour.
    """
    depsgraph = bpy.context.evaluated_depsgraph_get()
    vertices: list[list[float]] = []
    normals: list[list[float]] = []
    colors: list[list[float]] = []
    indices: list[int] = []
    cache: dict[tuple[str, int], int] = {}
    triangles: list[tuple[list[float], list[float], list[float], list[tuple[float, float, float]]]] = []
    source_vertices = 0
    source_triangles = 0
    for obj in objects:
        eval_obj = obj.evaluated_get(depsgraph)
        mesh = eval_obj.to_mesh()
        try:
            mesh.calc_loop_triangles()
            matrix = eval_obj.matrix_world
            rot = matrix.to_3x3()
            source_vertices += len(mesh.vertices)
            source_triangles += len(mesh.loop_triangles)
            color_attr = None
            try:
                color_attr = mesh.color_attributes.active_color if len(mesh.color_attributes) else None
            except Exception:
                color_attr = mesh.color_attributes[0] if len(mesh.color_attributes) else None
            if color_attr is None and len(getattr(mesh, "color_attributes", [])):
                color_attr = mesh.color_attributes[0]
            for tri in mesh.loop_triangles:
                poly = mesh.polygons[tri.polygon_index] if tri.polygon_index < len(mesh.polygons) else None
                mat_index = poly.material_index if poly is not None else 0
                face_normal = (rot @ tri.normal).normalized() if (rot @ tri.normal).length > 0 else Vector((0, 0, 1))
                tri_idx = []
                tri_colors = []
                for corner in range(3):
                    vi = int(tri.vertices[corner])
                    li = int(tri.loops[corner])
                    key = (obj.name, vi)
                    if key not in cache:
                        p = matrix @ mesh.vertices[vi].co
                        n = rot @ mesh.vertices[vi].normal
                        if n.length == 0:
                            n = face_normal
                        n = n.normalized()
                        color = _material_color(obj, mat_index)
                        if include_colors and color_attr is not None:
                            try:
                                if color_attr.domain == "CORNER":
                                    c = color_attr.data[li].color
                                else:
                                    c = color_attr.data[vi].color
                                color = (_linear_to_srgb(c[0]), _linear_to_srgb(c[1]), _linear_to_srgb(c[2]))
                            except Exception:
                                pass
                        cache[key] = len(vertices)
                        vertices.append([p.x, p.y, p.z])
                        normals.append([n.x, n.y, n.z])
                        colors.append([color[0], color[1], color[2]])
                    idx = cache[key]
                    tri_idx.append(idx)
                    tri_colors.append(tuple(colors[idx]))
                indices.extend(tri_idx)
                triangles.append((
                    list(vertices[tri_idx[0]]),
                    list(vertices[tri_idx[1]]),
                    list(vertices[tri_idx[2]]),
                    tri_colors,
                ))
        finally:
            eval_obj.to_mesh_clear()
    return vertices, normals, colors, indices, triangles, source_vertices, source_triangles


def extract_cpp_mesh(spec: dict) -> dict:
    max_vertices = int(spec.get("max_vertices", 24000))
    objects = list(mesh_objects())
    vertices, normals, colors, indices, _, source_vertices, source_triangles = _mesh_triangle_data(objects, include_colors=True)
    decimated = False
    ratio = None
    if len(vertices) > max_vertices:
        ratio = max(0.03, min(0.95, max_vertices / max(1, len(vertices))))
        copies = []
        try:
            copies = _copy_objects_for_decimation(ratio)
            bpy.context.view_layer.update()
            vertices, normals, colors, indices, _, _, _ = _mesh_triangle_data(copies, include_colors=True)
            decimated = True
        finally:
            for copy in copies:
                data = copy.data
                bpy.data.objects.remove(copy, do_unlink=True)
                if data.users == 0:
                    bpy.data.meshes.remove(data)
            bpy.context.view_layer.update()
    if not vertices or not indices:
        raise ValueError("mesh extraction produced no geometry")
    xs = [v[0] for v in vertices]
    ys = [v[1] for v in vertices]
    zs = [v[2] for v in vertices]
    bounds = [[min(xs), min(ys), min(zs)], [max(xs), max(ys), max(zs)]]
    return {
        "schema": "vrooli.asset-3d.cpp-mesh/v1",
        "units": "metres",
        "positions": [c for v in vertices for c in v],
        "normals": [c for n in normals for c in n],
        "colors": [c for col in colors for c in col],
        "indices": indices,
        "bounds": bounds,
        "vertex_count": len(vertices),
        "triangle_count": len(indices) // 3,
        "source_vertex_count": source_vertices,
        "source_triangle_count": source_triangles,
        "decimated": decimated,
        "decimation_ratio": ratio,
    }


def voxelize(spec: dict) -> dict:
    resolution = int(spec.get("resolution", 24))
    resolution = max(8, min(64, resolution))
    vertices, _, _, _, triangles, _, _ = _mesh_triangle_data(list(mesh_objects()), include_colors=True)
    if not triangles:
        raise ValueError("voxelization needs mesh triangles")
    xs = [v[0] for v in vertices]
    ys = [v[1] for v in vertices]
    zs = [v[2] for v in vertices]
    lo = (min(xs), min(ys), min(zs))
    hi = (max(xs), max(ys), max(zs))
    dims_m = [hi[i] - lo[i] for i in range(3)]
    max_dim = max(dims_m)
    if not (max_dim > 0):
        raise ValueError("voxelization mesh has zero extent")
    cell = max_dim / resolution
    nx = max(1, int(round(dims_m[0] / cell)))
    ny = max(1, int(round(dims_m[1] / cell)))
    nz = max(1, int(round(dims_m[2] / cell)))
    if nx * ny * nz > 300_000:
        raise ValueError(f"voxel grid too dense: {nx}x{ny}x{nz}")

    def cell_index(p):
        return (
            min(nx - 1, max(0, int((p[0] - lo[0]) / cell))),
            min(ny - 1, max(0, int((p[1] - lo[1]) / cell))),
            min(nz - 1, max(0, int((p[2] - lo[2]) / cell))),
        )

    surface_sums: dict[tuple[int, int, int], list] = {}
    for p0, p1, p2, cols in triangles:
        c0, c1, c2 = cols
        e0 = math.dist(p0, p1)
        e1 = math.dist(p1, p2)
        e2 = math.dist(p2, p0)
        steps = max(1, min(40, int(math.ceil(max(e0, e1, e2) / max(cell * 0.55, 1e-6)))))
        for i in range(steps + 1):
            u = i / steps
            for j in range(steps + 1 - i):
                v = j / steps
                w = 1.0 - u - v
                point = (
                    p0[0] * u + p1[0] * v + p2[0] * w,
                    p0[1] * u + p1[1] * v + p2[1] * w,
                    p0[2] * u + p1[2] * v + p2[2] * w,
                )
                color = (
                    c0[0] * u + c1[0] * v + c2[0] * w,
                    c0[1] * u + c1[1] * v + c2[1] * w,
                    c0[2] * u + c1[2] * v + c2[2] * w,
                )
                key = cell_index(point)
                entry = surface_sums.get(key)
                if entry is None:
                    surface_sums[key] = [color[0], color[1], color[2], 1]
                else:
                    entry[0] += color[0]
                    entry[1] += color[1]
                    entry[2] += color[2]
                    entry[3] += 1
    surface_colors = {key: (val[0] / val[3], val[1] / val[3], val[2] / val[3]) for key, val in surface_sums.items()}

    # Flood-fill exterior on a padded grid; remaining cells inside the surface become solid.
    padded = (nx + 2, ny + 2, nz + 2)
    blocked = {(x + 1, y + 1, z + 1) for (x, y, z) in surface_colors}
    exterior = set()
    queue = deque([(0, 0, 0)])
    exterior.add((0, 0, 0))
    neighbours = ((1, 0, 0), (-1, 0, 0), (0, 1, 0), (0, -1, 0), (0, 0, 1), (0, 0, -1))
    while queue:
        x, y, z = queue.popleft()
        for dx, dy, dz in neighbours:
            nx2, ny2, nz2 = x + dx, y + dy, z + dz
            if 0 <= nx2 < padded[0] and 0 <= ny2 < padded[1] and 0 <= nz2 < padded[2]:
                if (nx2, ny2, nz2) in blocked or (nx2, ny2, nz2) in exterior:
                    continue
                exterior.add((nx2, ny2, nz2))
                queue.append((nx2, ny2, nz2))

    interior = set()
    for x in range(1, nx + 1):
        for y in range(1, ny + 1):
            for z in range(1, nz + 1):
                cell3 = (x, y, z)
                if cell3 not in blocked and cell3 not in exterior:
                    interior.add(cell3)
    colors: dict[tuple[int, int, int], tuple[float, float, float]] = {
        (x, y, z): color for (x, y, z), color in surface_colors.items()
    }
    color_queue = deque()
    for key, color in colors.items():
        color_queue.append(key)
    while color_queue:
        x, y, z = color_queue.popleft()
        color = colors[(x, y, z)]
        for dx, dy, dz in neighbours:
            nkey = (x + dx, y + dy, z + dz)
            pkey = (nkey[0] + 1, nkey[1] + 1, nkey[2] + 1)
            if pkey in interior and nkey not in colors:
                colors[nkey] = (color[0] * 0.86, color[1] * 0.86, color[2] * 0.86)
                color_queue.append(nkey)

    voxels = []
    for (x, y, z), color in sorted(colors.items()):
        voxels.append({
            "x": x,
            "y": y,
            "z": z,
            "color": [round(color[0], 5), round(color[1], 5), round(color[2], 5)],
            "surface": (x, y, z) in surface_colors,
        })
    return {
        "schema": "vrooli.asset-3d.voxels/v1",
        "resolution": resolution,
        "dims": [nx, ny, nz],
        "cell_size_m": cell,
        "origin_m": list(lo),
        "bounds_m": [list(lo), list(hi)],
        "surface_voxels": len(surface_colors),
        "interior_voxels": len(interior),
        "voxels": voxels,
    }


def prepare_targets(spec: dict) -> dict:
    reset_scene()
    import_mesh(spec["input"])
    bpy.context.view_layer.update()
    result: dict = {"status": "ok", "formats": []}
    for fmt, path in (spec.get("exports") or {}).items():
        export_interchange(path, fmt)
        result["formats"].append({"format": fmt, "path": path})
    if spec.get("cpp"):
        cpp = extract_cpp_mesh(spec["cpp"])
        write_json(spec["cpp"]["out"], cpp)
        result["cpp"] = {"path": spec["cpp"]["out"], "vertices": cpp["vertex_count"], "triangles": cpp["triangle_count"], "decimated": cpp["decimated"]}
    if spec.get("voxels"):
        vox = voxelize(spec["voxels"])
        write_json(spec["voxels"]["out"], vox)
        result["voxels"] = {"path": spec["voxels"]["out"], "resolution": vox["resolution"], "dims": vox["dims"], "count": len(vox["voxels"])}
    if spec.get("scene"):
        scene_spec = spec["scene"]
        lo, hi = world_bounds()
        center = (lo + hi) / 2.0
        radius = max((hi - lo).x, (hi - lo).y, (hi - lo).z) / 2.0
        recipe = scene_spec["recipe"]
        staging = setup_staging(recipe, center, radius, spec.get("seed", 1))
        blend_path = Path(scene_spec["blend"])
        blend_path.parent.mkdir(parents=True, exist_ok=True)
        bpy.ops.wm.save_as_mainfile(filepath=str(blend_path), compress=True)
        if scene_spec.get("preview"):
            render_still(scene_spec["preview"], recipe)
        manifest = {
            "schema": "vrooli.asset-3d.blender-scene/v1",
            "asset_id": spec.get("asset_id", ""),
            "title": scene_spec.get("title", ""),
            "source_glb": scene_spec.get("source_glb", ""),
            "staging": staging,
            "bounds_m": [list(lo), list(hi)],
            "dimensions_m": [hi.x - lo.x, hi.y - lo.y, hi.z - lo.z],
            "objects": [obj.name for obj in mesh_objects()],
            "recipe_source": "templates/video/craft/3d/staging.json",
        }
        write_json(scene_spec["manifest"], manifest)
        result["scene"] = {"blend": str(blend_path), "manifest": scene_spec["manifest"]}
    return result


def make_fixture(spec: dict) -> dict:
    reset_scene()
    size = float(spec.get("size", 0.3))
    bpy.ops.mesh.primitive_cube_add(size=size, location=(0, 0, 0))
    cube = bpy.context.active_object
    cube.name = spec.get("name", "FixtureCube")
    cube.data.materials.append(_make_material("FixtureMat", (0.75, 0.32, 0.18), 0.55))
    bevel = cube.modifiers.new("FixtureBevel", "BEVEL")
    bevel.width = size * 0.06
    bevel.segments = 2
    bpy.context.view_layer.objects.active = cube
    cube.select_set(True)
    bpy.ops.object.modifier_apply(modifier=bevel.name)
    # Add a small cylinder on top so voxel/transfer tests see non-cubic geometry too.
    bpy.ops.mesh.primitive_cylinder_add(radius=size * 0.18, depth=size * 0.35, location=(0, 0, size * 0.66))
    cap = bpy.context.active_object
    cap.name = "FixtureCap"
    cap.data.materials.append(_make_material("FixtureCapMat", (0.16, 0.46, 0.72), 0.5))
    path = Path(spec["out"])
    path.parent.mkdir(parents=True, exist_ok=True)
    export_glb(path)
    return {"status": "ok", "out": str(path)}


def main() -> None:
    spec = load_spec()
    mode = spec.get("mode")
    if mode == "normalize":
        result = normalize_scene(spec)
    elif mode == "prepare_targets":
        result = prepare_targets(spec)
    elif mode == "make_fixture":
        result = make_fixture(spec)
    else:
        raise ValueError(f"unknown blender worker mode: {mode}")
    if spec.get("result_out"):
        write_json(spec["result_out"], result)
    print("ASSET3D_BLENDER_RESULT", json.dumps(result, sort_keys=True), flush=True)


if __name__ == "__main__":
    main()
