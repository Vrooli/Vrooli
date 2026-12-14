package designfonts

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type TypographyTable struct {
	ID      string     `json:"id"`
	Section string     `json:"section"`
	Title   string     `json:"title"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

type TypographyCatalog struct {
	SchemaVersion int               `json:"schema_version"`
	Source        string            `json:"source"`
	Shortlists    []TypographyShortlist `json:"shortlists"`
	Tables        []TypographyTable `json:"tables"`
}

type TypographyShortlist struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Families      []string `json:"families"`
	LicenseStatus string   `json:"license_status"`
}

var (
	typographyEntryID = regexp.MustCompile(`^L04\.(?:[1-9][0-9]*|T[1-9][0-9]*)$`)
	typographyTableID = regexp.MustCompile(`^L04\.T[1-9][0-9]*$`)
)

// DefaultTypographyCatalog returns the curated typography tables without
// loading corpus files or consulting the network.
func DefaultTypographyCatalog() (TypographyCatalog, error) {
	data, err := files.ReadFile("catalog/typography.json")
	if err != nil {
		return TypographyCatalog{}, fmt.Errorf("design_fonts_catalog_read: %w", err)
	}
	var catalog TypographyCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		return TypographyCatalog{}, fmt.Errorf("design_fonts_catalog_invalid: %w", err)
	}
	if err := validateTypographyCatalog(catalog); err != nil {
		return TypographyCatalog{}, err
	}
	return catalog, nil
}

func (c TypographyCatalog) Table(id string) (TypographyTable, bool) {
	for _, table := range c.Tables {
		if table.ID == id {
			return table, true
		}
	}
	return TypographyTable{}, false
}

func validateTypographyCatalog(catalog TypographyCatalog) error {
	if catalog.SchemaVersion != 1 || catalog.Source != "design-intelligence:list-04" {
		return fmt.Errorf("design_fonts_catalog_version_unsupported: %d source=%q", catalog.SchemaVersion, catalog.Source)
	}
	shortlists := make(map[string]struct{}, len(catalog.Shortlists))
	for _, shortlist := range catalog.Shortlists {
		if !typographyEntryID.MatchString(shortlist.ID) {
			return fmt.Errorf("design_fonts_catalog_shortlist_invalid: %s", shortlist.ID)
		}
		if strings.TrimSpace(shortlist.Title) == "" || len(shortlist.Families) == 0 || strings.TrimSpace(shortlist.LicenseStatus) == "" {
			return fmt.Errorf("design_fonts_catalog_shortlist_incomplete: %s", shortlist.ID)
		}
		if _, ok := shortlists[shortlist.ID]; ok {
			return fmt.Errorf("design_fonts_catalog_duplicate_shortlist: %s", shortlist.ID)
		}
		shortlists[shortlist.ID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(catalog.Tables))
	for _, table := range catalog.Tables {
		if !typographyTableID.MatchString(table.ID) || strings.TrimSpace(table.Section) == "" || strings.TrimSpace(table.Title) == "" || len(table.Columns) == 0 {
			return fmt.Errorf("design_fonts_catalog_table_invalid: %s", table.ID)
		}
		if _, ok := seen[table.ID]; ok {
			return fmt.Errorf("design_fonts_catalog_duplicate_table: %s", table.ID)
		}
		seen[table.ID] = struct{}{}
		for _, row := range table.Rows {
			if len(row) != len(table.Columns) {
				return fmt.Errorf("design_fonts_catalog_row_width: %s expected=%d actual=%d", table.ID, len(table.Columns), len(row))
			}
		}
	}
	return nil
}
