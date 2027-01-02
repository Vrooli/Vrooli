package nutrition

import (
	"fmt"
	"strings"
	"time"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
)

type SupplementOverlap struct {
	ProductName       string                   `json:"productName"`
	MealEntries       []SupplementOverlapEntry `json:"mealEntries"`
	SupplementEntries []SupplementOverlapEntry `json:"supplementEntries"`
}

type SupplementOverlapEntry struct {
	Label              string `json:"label"`
	ProductRevisionID  string `json:"productRevisionId"`
	ProductLabel       string `json:"productLabel"`
	Quantity           string `json:"quantity"`
	Unit               string `json:"unit"`
	Scheduled          bool   `json:"scheduled,omitempty"`
	ScheduledLocalTime string `json:"scheduledLocalTime,omitempty"`
}

type productIdentity struct {
	pin, conceptID, productName string
}

type coverageProduct struct {
	identity productIdentity
	name     string
	entry    SupplementOverlapEntry
}

func newCoverageProduct(revision catalog.Revision, label string, quantity decimalx.Decimal, unit string) *coverageProduct {
	pin := fmt.Sprintf("catalog:%s:%d", revision.ID, revision.Revision)
	name := strings.TrimSpace(revision.ProductName)
	identity := productIdentity{pin: pin}
	// A concept can include generic data and several branded products. Use
	// the exact pin unless the concept and an explicit product name agree.
	if name == "" {
		name = revision.Name
	} else if revision.ConceptID != "" {
		identity = productIdentity{conceptID: revision.ConceptID, productName: strings.ToLower(name)}
	}
	return &coverageProduct{identity: identity, name: name, entry: SupplementOverlapEntry{
		Label: label, ProductRevisionID: pin, ProductLabel: revision.Name, Quantity: quantity.String(), Unit: unit,
	}}
}

func summarizeDay(meals, supplements []contributor, targets []Target, scope string, day time.Time) CoverageSlice {
	out := summarize(append(meals, supplements...), targets, scope, day)
	out.SupplementOverlaps = supplementOverlaps(meals, supplements)
	return out
}

func supplementOverlaps(meals, supplements []contributor) []SupplementOverlap {
	if len(supplements) == 0 {
		return nil
	}
	supplementsByProduct := map[productIdentity][]SupplementOverlapEntry{}
	for _, fact := range supplements {
		if product := fact.product; product != nil {
			supplementsByProduct[product.identity] = append(supplementsByProduct[product.identity], product.entry)
		}
	}
	var overlaps []SupplementOverlap
	byProduct := map[productIdentity]int{}
	for _, fact := range meals {
		product := fact.product
		if product == nil || len(supplementsByProduct[product.identity]) == 0 {
			continue
		}
		index, exists := byProduct[product.identity]
		if !exists {
			index = len(overlaps)
			byProduct[product.identity] = index
			overlaps = append(overlaps, SupplementOverlap{
				ProductName: product.name, SupplementEntries: supplementsByProduct[product.identity],
			})
		}
		overlaps[index].MealEntries = append(overlaps[index].MealEntries, product.entry)
	}
	return overlaps
}
