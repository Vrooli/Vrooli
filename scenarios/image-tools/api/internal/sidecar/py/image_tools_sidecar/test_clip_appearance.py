"""Appearance transfer contracts with explicit semantic masks."""

import unittest
from unittest.mock import patch

import numpy as np
from PIL import Image
from scipy import ndimage

from .clip_appearance import region_masks, transform
from .clip_vace import edit_clip


class ClipAppearanceTest(unittest.TestCase):
    @staticmethod
    def masks(offset=0):
        masks = np.zeros((32, 40), dtype=np.uint8)
        masks[3:10, 14 + offset:24 + offset] = 1
        masks[10:18, 14 + offset:24 + offset] = 3
        masks[18:32, 10 + offset:28 + offset] = 2
        return masks

    def test_keeps_non_region_pixels_and_tracks_motion(self):
        reference_labels = self.masks()
        pixels = np.zeros((32, 40, 3), dtype=np.uint8)
        pixels[reference_labels == 1] = (200, 20, 40)
        pixels[reference_labels == 2] = (25, 80, 210)
        reference = Image.fromarray(pixels)
        target = Image.new("RGB", (40, 32), (110, 120, 130))
        target_labels = [self.masks(1), self.masks(2)]
        labels = iter([reference_labels, *target_labels])
        result = list(transform(
            np, Image, ndimage, lambda _: next(labels), reference, [target, target],
            {"hair": [1], "upper-clothes": [2]}, [3], 0.5,
        ))
        self.assertEqual(len(result), 2)
        for image, mask in zip(result, target_labels):
            output = np.asarray(image)
            keep = (mask == 0) | (mask == 3)
            self.assertTrue(np.array_equal(output[keep], np.asarray(target)[keep]))
            self.assertEqual(tuple(output[6, 19]), (200, 20, 40))
            self.assertEqual(tuple(output[24, 19]), (25, 80, 210))

    def test_color_preserves_target_texture_and_pixels_outside_mask(self):
        labels = self.masks()
        reference = Image.new("RGB", (40, 32), (150, 80, 50))
        pixels = np.full((32, 40, 3), 80, dtype=np.uint8)
        pixels[6, 19] = 90
        pixels[6, 20] = 100
        target = Image.fromarray(pixels)
        result, = transform(
            np, Image, ndimage, lambda _: labels, reference, [target],
            {"hair": [1]}, [3], 0.5, "color",
        )
        output = np.asarray(result).astype(int)
        self.assertTrue(np.array_equal(output[labels != 1], pixels[labels != 1]))
        self.assertTrue(np.all(output[6, 20] > output[6, 19]))

    def test_face_guard_preserves_nearby_semantic_edges(self):
        labels = self.masks()
        selected = {"hair": [1], "upper-clothes": [2]}
        masks = region_masks(np, ndimage, labels, selected, [3])
        self.assertFalse(masks["hair"][9, 17])
        self.assertFalse(masks["upper-clothes"][18, 17])
        self.assertTrue(masks["hair"][5, 17])
        self.assertTrue(masks["upper-clothes"][24, 17])

    def test_keeps_background_holes_and_small_face_guards(self):
        labels = np.zeros((128, 128), dtype=np.uint8)
        labels[12:55, 20:96] = 1
        labels[20:23, 30:33] = 0
        labels[30, 42] = 3
        labels[56:80, 40:75] = 3
        hair = region_masks(np, ndimage, labels, {"hair": [1]}, [3])["hair"]
        self.assertFalse(hair[20:23, 30:33].any())
        self.assertFalse(hair[30, 43])
        self.assertTrue(hair[25, 40])

    def test_generative_growth_keeps_untargeted_garment_and_face(self):
        labels = np.zeros((128, 128), dtype=np.uint8)
        labels[20:50, 30:85] = 1
        labels[32:62, 85:97] = 2
        labels[50:85, 45:70] = 3
        source = Image.new("RGB", (128, 128), (44, 80, 100))
        parsed = []

        def parse(image, output_size):
            parsed.append((image, output_size))
            return labels

        candidate = Image.new("RGB", (128, 128), (210, 180, 119))
        with patch("image_tools_sidecar.clip_vace.generate", return_value=[candidate]):
            result, = edit_clip(
                np, Image, ndimage, None, parse, [source], source,
                {"hair": [1]}, [3], [0], 0.5, "/unused", "", 7,
            )
        self.assertEqual(parsed, [(source, (128, 128))])
        self.assertIs(parsed[0][0], source)
        pixels = np.asarray(result)
        original = np.asarray(source)
        self.assertTrue(np.array_equal(pixels[np.isin(labels, [2, 3])], original[np.isin(labels, [2, 3])]))
        self.assertFalse(np.array_equal(pixels[30, 28], original[30, 28]))
        self.assertFalse(np.array_equal(pixels[35, 50], original[35, 50]))

    def test_generative_labels_are_projected_to_edit_resolution(self):
        source = Image.new("RGB", (384, 640), (44, 80, 100))
        observed = []

        def parse(image, output_size):
            observed.append((image.size, output_size))
            width, height = output_size
            labels = np.zeros((height, width), dtype=np.uint8)
            labels[40:100, 30:110] = 1
            labels[100:180, 40:90] = 3
            return labels

        candidate = Image.new("RGB", (288, 480), (210, 180, 119))
        with patch("image_tools_sidecar.clip_vace.generate", return_value=[candidate]):
            result, = edit_clip(np, Image, ndimage, None, parse, [source], source,
                                {"hair": [1]}, [3], [0], 0.5, "/unused", "", 7)
        self.assertEqual(observed, [((384, 640), (288, 480))])
        self.assertEqual(result.size, source.size)

    def test_rejects_second_face(self):
        labels = self.masks()
        crowded = labels.copy()
        crowded[8:16, 30:39] = 3
        sequence = iter([labels, crowded])
        image = Image.new("RGB", (40, 32), "red")
        with self.assertRaisesRegex(ValueError, "frame 1: .*single visible face"):
            list(transform(np, Image, ndimage, lambda _: next(sequence), image, [image],
                           {"hair": [1]}, [3], 0.5))
