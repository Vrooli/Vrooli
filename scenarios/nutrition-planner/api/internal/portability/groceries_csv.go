package portability

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"nutrition-planner/internal/shopping"
)

// GroceriesCSV retains the original display columns and supplies separate
// numeric evidence for spreadsheet calculations. Unknown values never become
// zero. Workbook import and re-save behavior depends on the spreadsheet app.
func GroceriesCSV(lines []shopping.Line) ([]byte, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write([]string{
		"key", "label", "need", "stock", "missing", "package_count", "price", "checked",
		"planned_need", "unit", "stock_considered", "amount_to_buy", "package_size", "package_unit",
		"estimated_checkout_price", "currency", "price_date", "notes",
	}); err != nil {
		return nil, err
	}
	for _, line := range lines {
		packageSize, packageUnit, currency, priceDate := "unknown", "unknown", "unknown", "unknown"
		if selected := line.SelectedPackage; selected != nil {
			packageSize, packageUnit, currency = selected.Amount.String(), selected.Unit, selected.Price.Currency
			if observed, err := time.Parse(time.RFC3339Nano, selected.Observed); err == nil {
				priceDate = observed.Format(time.DateOnly)
			}
		}
		notes := ""
		if line.Manual {
			notes = "Manually added"
		}
		if err := writer.Write([]string{
			safeCell(line.Key), safeCell(line.Label), safeCell(unknownIfEmpty(line.Need)),
			safeCell(unknownIfEmpty(line.Stock)), safeCell(unknownIfEmpty(line.Missing)),
			unknownIfEmpty(line.PackageCount), safeCell(unknownIfEmpty(line.Price)), strconv.FormatBool(line.Checked),
			line.Amount.String(), safeCell(unknownIfEmpty(line.Unit)), line.StockConsidered.String(),
			unknownIfEmpty(line.PickupAmount), packageSize, safeCell(unknownIfEmpty(packageUnit)),
			line.CheckoutEstimate().String(), safeCell(unknownIfEmpty(currency)), priceDate, notes,
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func safeCell(value string) string {
	if strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") || strings.HasPrefix(value, "\n") {
		return "'" + value
	}
	// Some importers trim leading whitespace or recognize full-width symbols.
	marker, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(value, unicode.IsSpace))
	if strings.ContainsRune("=+-@＝＋－＠", marker) {
		return "'" + value
	}
	return value
}
