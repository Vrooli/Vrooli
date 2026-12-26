package library

import "image-tools/internal/photocategories"

// CategoriesFromLabels maps model tags to the controlled photo-library taxonomy.
func CategoriesFromLabels(labels []string) []string {
	return photocategories.FromLabels(labels)
}
