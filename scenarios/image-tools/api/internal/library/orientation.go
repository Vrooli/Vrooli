package library

func orientedDimensions(width, height, orientation int) (int, int) {
	if orientation >= 5 && orientation <= 8 {
		return height, width
	}
	return width, height
}

// orientNormalizedRect maps an axis-aligned rectangle from encoded-image
// coordinates into the EXIF-oriented display raster.
func orientNormalizedRect(x, y, width, height float64, orientation int) (float64, float64, float64, float64) {
	switch orientation {
	case 2:
		return 1 - x - width, y, width, height
	case 3:
		return 1 - x - width, 1 - y - height, width, height
	case 4:
		return x, 1 - y - height, width, height
	case 5:
		return y, x, height, width
	case 6:
		return 1 - y - height, x, height, width
	case 7:
		return 1 - y - height, 1 - x - width, height, width
	case 8:
		return y, 1 - x - width, height, width
	default:
		return x, y, width, height
	}
}
