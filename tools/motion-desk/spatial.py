"""Project and light small animated mathematical constructions."""

import math

from PIL import Image, ImageDraw
import numpy as np


class Stage:
    def __init__(self, picture, eye, target, focal=890):
        self.picture = picture
        self.draw = ImageDraw.Draw(picture)
        self.eye = np.asarray(eye, dtype=float)
        forward = np.asarray(target, dtype=float) - self.eye
        forward /= np.linalg.norm(forward)
        side = np.cross(forward, (0, 0, 1))
        side /= np.linalg.norm(side)
        self.camera = np.stack((side, np.cross(side, forward), forward), axis=1)
        self.focal = focal
        self.center = np.array((picture.width*.52, picture.height*.53))
        self.faces = []

    def projected(self, points):
        transform = (np.asarray(points) - self.eye) @ self.camera
        if np.any(transform[:, 2] <= .12):
            return None, 0
        coordinates = transform[:, :2] * [1, -1] / transform[:, 2:] * self.focal + self.center
        return [tuple(point) for point in coordinates], float(np.mean(transform[:, 2]))

    def poly(self, points, color, outline=None):
        pixels, depth = self.projected(points)
        if pixels:
            self.faces.append((depth, pixels, color, outline))

    def line(self, points, color, width=2):
        pixels, _ = self.projected(points)
        if pixels:
            self.draw.line(pixels, fill=color, width=width, joint='curve')

    def marker(self, point, color, radius=5):
        xy, _ = self.projected([point])
        if xy:
            x, y = xy[0]
            self.draw.ellipse((x-radius,y-radius,x+radius,y+radius), fill=color)
        return xy[0] if xy else None

    def cube(self, location, size, color):
        x,y,z = location
        w,d,h = size
        points = [(x+i*w,y+j*d,z+k*h) for k in (0,1) for j in (0,1) for i in (0,1)]
        for shade, indices in ((.55,(0,2,3,1)), (.63,(0,1,5,4)), (.76,(1,3,7,5)),
                               (.56,(0,2,6,4)), (.70,(2,3,7,6)), (1,(4,5,7,6))):
            self.poly([points[i] for i in indices], tuple(round(channel*shade) for channel in color))

    def paint(self):
        for _, pixels, color, outline in sorted(self.faces, key=lambda face: face[0], reverse=True):
            self.draw.polygon(pixels, fill=color, outline=outline)
        self.faces.clear()


def orbit(picture, radians, distance=9, height=4, aim=(0,0,0), focal=890):
    eye=(math.cos(radians)*distance,math.sin(radians)*distance,height)
    return Stage(picture, eye, aim, focal)
