"""Build the practical-looking sealed prop and save a reusable Blender scene."""

import math
from pathlib import Path
import sys

import bpy
from mathutils import Vector


def material(name, color, metallic, roughness):
    mat = bpy.data.materials.new(name)
    mat.use_nodes = True
    coat = mat.node_tree.nodes.get("Principled BSDF")
    coat.inputs["Base Color"].default_value = (*color, 1)
    coat.inputs["Metallic"].default_value = metallic
    coat.inputs["Roughness"].default_value = roughness
    return mat


def box(name, location, dimensions, mat, bevel):
    bpy.ops.mesh.primitive_cube_add(size=1, location=location)
    obj = bpy.context.object
    obj.name = name
    obj.dimensions = dimensions
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    obj.data.materials.append(mat)
    edge = obj.modifiers.new("Machined edges", "BEVEL")
    edge.width = bevel
    edge.segments = 5
    obj.modifiers.new("Face normals", "WEIGHTED_NORMAL")
    return obj


def look(obj, target):
    obj.rotation_euler = (Vector(target)-obj.location).to_track_quat("-Z", "Y").to_euler()


def light(name, location, target, energy, color, size, shape="DISK"):
    data = bpy.data.lights.new(name, "AREA")
    data.energy, data.color, data.shape, data.size = energy, color, shape, size
    obj = bpy.data.objects.new(name, data)
    bpy.context.collection.objects.link(obj)
    obj.location = location
    look(obj, target)


def main(output):
    bpy.ops.wm.read_factory_settings(use_empty=True)
    steel = material("Blue-black enamel", (.035,.11,.14), .61, .34)
    edge = material("Brushed gunmetal", (.09,.18,.20), .66, .32)
    brass = material("Worn bronze", (.47,.24,.072), .72, .25)
    black = material("Blackened screws", (.018,.027,.032), .61, .42)
    floor = material("Slate", (.018,.026,.045), .13, .42)
    box("Base", (0,0,.54), (2.59,1.84,1.08), steel, .09)
    box("Lid", (0,0,1.11), (2.68,1.93,.23), edge, .065)
    box("Bronze plate", (0,-.958,.78), (.62,.084,.43), brass, .045)
    box("Catch", (0,-1.017,.91), (.17,.11,.38), brass, .03)
    box("Keyway", (0,-1.083,.789), (.055,.014,.066), black, .012)
    for x in (-1.11,1.11):
        for z in (.24,.94):
            box("Recessed hardware", (x,-.92,z), (.093,.026,.093), black, .021)
    box("Table", (0,0,-.127), (200,200,.25), floor, .002)
    light("Cool grazing key", (-3,-3,5), (0,0,.5), 780, (.58,.87,1), 4)
    light("Warm edge", (3,2,3.4), (0,0,.68), 540, (1,.60,.31), 2.8)
    light("Soft top", (0,-.25,5), (0,0,0), 220, (.48,.65,1), 4)
    bpy.ops.object.camera_add(location=(4.25,-7.6,3.2))
    camera=bpy.context.object
    camera.data.lens=48
    camera.data.shift_x=-.20
    look(camera, (0,0,.57))
    scene=bpy.context.scene
    scene.camera=camera
    scene.render.engine="CYCLES"
    scene.cycles.samples=32
    scene.cycles.use_denoising=False
    scene.render.threads_mode="FIXED"
    scene.render.threads=5
    scene.world=bpy.data.worlds.new("Night")
    scene.world.color=(.09,.10,.14)
    scene.render.resolution_x, scene.render.resolution_y=1440,810
    scene.render.resolution_percentage=100
    scene.render.image_settings.file_format="PNG"
    scene.render.filepath=str(output/"sealed-prop.png")
    bpy.ops.wm.save_as_mainfile(filepath=str(output/"sealed-prop.blend"))
    bpy.ops.render.render(write_still=True)
    camera.location=(2.6,-6.6,2.45)
    camera.data.lens=57
    camera.data.shift_x=-.23
    look(camera,(0,-.18,.62))
    scene.render.filepath=str(output/"sealed-detail.png")
    bpy.ops.render.render(write_still=True)


if __name__=="__main__":
    main(Path(sys.argv[sys.argv.index("--")+1]).resolve(strict=True))
