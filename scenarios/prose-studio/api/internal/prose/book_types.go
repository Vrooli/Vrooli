package prose

// Generated from packages/book-interiors/catalog/templates.json by the book
// type system. Add or change a template in that package and regenerate this
// file so Prose Studio and Book Studio accept the same book type ids.
var bookTypeTemplates = map[string]bool{
	"activity-workbook":      true,
	"board-book":             true,
	"chapter-book":           true,
	"comic-graphic-novel":    true,
	"early-reader":           true,
	"exercise-workbook":      true,
	"illustrated-nonfiction": true,
	"interactive-lesson":     true,
	"manga":                  true,
	"novel":                  true,
	"picture-book":           true,
	"prompt-journal":         true,
	"webtoon":                true,
}

func validBookType(value string) bool { return bookTypeTemplates[value] }
