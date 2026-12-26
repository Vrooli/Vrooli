package listing

import (
	"maps"
	"slices"
	"strings"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// StorePage contains saved text for manual entry. It carries no submission
// authority and deliberately excludes account data and unrelated answers.
type StorePage struct {
	Revision int64       `json:"revision"`
	Fields   []PageField `json:"fields"`
	Answers  []PageField `json:"answers"`
}

type PageField struct {
	Label string `json:"label"`
	Value string `json:"value,omitempty"`
}

// PlayPage uses the same destination edits and checks as the opening
// checklist. Keep incomplete rows visible without offering rejected text.
func PlayPage(d *ramp.Listing, shop ramp.Shop, completed []string) *StorePage {
	if d == nil || shop.ID != "play" {
		return nil
	}
	page := &StorePage{Revision: d.Revision, Answers: []PageField{}}
	fields := shopFields(d, shop)
	row := func(key, label, value string) PageField {
		if !slices.Contains(completed, key) {
			value = ""
		}
		return PageField{Label: label, Value: strings.TrimSpace(value)}
	}
	for _, f := range []struct{ key, label string }{{"name", "Name"}, {"short", "Short description"}, {"description", "Full description"}, {"category", "Category"}, {"privacy", "Privacy policy"}, {"help", "Help"}} {
		if slices.Contains(shop.Required, f.key) {
			page.Fields = append(page.Fields, row(f.key, f.label, fields[f.key]))
		}
	}
	keys := []string{"collect", "sharing", "deletion", "age"}
	for _, key := range slices.Sorted(maps.Keys(shop.Questions)) {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		if label, ok := shop.Questions[key]; ok {
			page.Answers = append(page.Answers, row("question:"+key, label, d.Facts[key].Value))
		}
	}
	return page
}
