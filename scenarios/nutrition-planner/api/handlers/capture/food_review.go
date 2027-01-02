package capture

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/providers"
)

const (
	reviewLifetime   = 20 * time.Minute
	reviewTokenLimit = 32000
)

type nutrientMapping struct{ id, unit string }

// FDC nutrient numbers, mapped to the units used by Nooch's nutrient totals.
// Energy by general factors is preferred over the specific-factor alternative
// when the regular Energy value is absent.
var nutrientMappings = map[string]nutrientMapping{
	"208": {"energy_kcal", "kcal"}, "957": {"energy_kcal", "kcal"}, "958": {"energy_kcal", "kcal"},
	"203": {"protein", "g"}, "204": {"fat", "g"}, "205": {"carbohydrate", "g"}, "291": {"fiber", "g"},
	"269": {"sugars", "g"}, "539": {"added_sugars", "g"}, "606": {"saturated_fat", "g"},
	"601": {"cholesterol", "mg"}, "301": {"calcium", "mg"}, "303": {"iron", "mg"},
	"304": {"magnesium", "mg"}, "305": {"phosphorus", "mg"}, "306": {"potassium", "mg"},
	"307": {"sodium", "mg"}, "309": {"zinc", "mg"}, "312": {"copper", "mg"},
	"315": {"manganese", "mg"}, "317": {"selenium", "ug"},
	"320": {"vitamin_a", "ug"}, "328": {"vitamin_d", "ug"}, "401": {"vitamin_c", "mg"},
	"323": {"vitamin_e", "mg"}, "430": {"vitamin_k", "ug"}, "404": {"thiamin", "mg"},
	"405": {"riboflavin", "mg"}, "406": {"niacin", "mg"}, "410": {"pantothenic_acid", "mg"},
	"415": {"vitamin_b6", "mg"}, "418": {"vitamin_b12", "ug"},
	"421": {"choline", "mg"}, "435": {"folate_equivalents", "ug"},
}

func foodRevision(workspaceID string, source providers.NutritionResult) (catalog.Revision, error) {
	sourceID, err := strconv.ParseInt(source.SourceID, 10, 64)
	if err != nil || sourceID < 1 || (source.BasisUnit != "g" && source.BasisUnit != "mL") {
		return catalog.Revision{}, errors.New("unsupported FDC record identity or basis")
	}
	ref := fmt.Sprintf("https://fdc.nal.usda.gov/food-details/%d/nutrients", sourceID)
	kind := catalog.EvidenceSource
	if strings.EqualFold(source.DataType, "Branded") {
		kind = catalog.EvidenceLabel
	}
	basis := decimalx.KnownInt(100)
	item := catalog.Revision{
		WorkspaceID: workspaceID, Revision: 1, Name: strings.TrimSpace(source.Name), ProductName: strings.TrimSpace(source.ProductName),
		ConceptID:       "fdc-" + stableFoodDigest(workspaceID, strconv.FormatInt(sourceID, 10)),
		ServingQuantity: basis, ServingUnit: source.BasisUnit, SourceType: "usda_fdc", SourceRef: ref,
	}
	codes := make([]string, 0, len(nutrientMappings))
	for code := range nutrientMappings {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	added := make(map[string]bool)
	for _, code := range codes {
		mapping := nutrientMappings[code]
		value, unit, present := strings.Cut(source.Values[code], " ")
		unit = strings.ToLower(strings.TrimSpace(unit))
		if !present || added[mapping.id] || unit != mapping.unit {
			continue
		}
		amount, err := parseProviderAmount(value)
		if err != nil || amount.IsUnknown() {
			continue
		}
		added[mapping.id] = true
		item.Nutrients = append(item.Nutrients, catalog.NutrientValue{
			NutrientID: mapping.id, Unit: mapping.unit, Amount: amount, Basis: basis, BasisUnit: source.BasisUnit, Evidence: kind, SourceRef: ref,
		})
	}
	if len(item.Nutrients) == 0 {
		return catalog.Revision{}, errors.New("no mapped nutrients")
	}
	if err := catalog.Validate(item); err != nil {
		return catalog.Revision{}, err
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return catalog.Revision{}, err
	}
	item.ID = "fdc-" + stableFoodDigest(string(raw), source.SourceVersion, source.DataType)
	return item, nil
}

func parseProviderAmount(value string) (decimalx.Decimal, error) {
	if len(value) > 40 || strings.HasPrefix(value, "-") {
		return decimalx.Unknown, errors.New("unsupported nutrient amount")
	}
	if strings.ContainsAny(value, "eE") {
		number, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || (number != 0 && (number < 1e-20 || number > 1e12)) {
			return decimalx.Unknown, errors.New("unsupported nutrient exponent")
		}
		value = strconv.FormatFloat(number, 'f', -1, 64)
	}
	return decimalx.Parse(value)
}

func stableFoodDigest(parts ...string) string {
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("%x", digest[:16])
}

type reviewSnapshot struct {
	Revision catalog.Revision
	Expires  int64
	TestMode bool
}

func newReviewKey() [32]byte {
	var key [32]byte
	// crypto/rand.Read fills the buffer or terminates on failure.
	rand.Read(key[:])
	return key
}

func (h *handler) signReview(ctx context.Context, revision catalog.Revision) (string, error) {
	snapshot := reviewSnapshot{
		Revision: revision, Expires: h.clock.Now().Add(reviewLifetime).Unix(), TestMode: database.IsTestMode(ctx),
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	body := revision.ID + "." + base64.RawURLEncoding.EncodeToString(raw)
	token := body + "." + base64.RawURLEncoding.EncodeToString(h.sign(body))
	if len(token) > reviewTokenLimit {
		return "", errors.New("food review is too large")
	}
	return token, nil
}

func (h *handler) sign(body string) []byte {
	mac := hmac.New(sha256.New, h.reviewKey[:])
	mac.Write([]byte(body))
	return mac.Sum(nil)
}

func (h *handler) saveReview(ctx context.Context, workspaceID, token string) (catalog.Revision, error) {
	id, rest, ok := strings.Cut(token, ".")
	payload, signature, hasID := strings.Cut(rest, ".")
	body := id + "." + payload
	if !ok || !hasID || len(token) > reviewTokenLimit || !strings.HasPrefix(id, "fdc-") || len(id) != 36 {
		return catalog.Revision{}, rpcError(connect.CodeInvalidArgument, "Select a food to review before saving.")
	}
	// A completed save is recoverable even after a restart. The lookup is
	// workspace-scoped and can only return an existing FDC revision.
	saved, err := h.catalog.Get(ctx, id, workspaceID, 1)
	if err == nil && saved.SourceType == "usda_fdc" {
		return saved, nil
	}
	var missing catalog.ErrNotFound
	if err != nil && !errors.As(err, &missing) {
		return catalog.Revision{}, rpcError(connect.CodeInternal, "The catalog could not be read.")
	}
	got, sigErr := base64.RawURLEncoding.DecodeString(signature)
	raw, dataErr := base64.RawURLEncoding.DecodeString(payload)
	var review reviewSnapshot
	if sigErr != nil || dataErr != nil || !hmac.Equal(got, h.sign(body)) ||
		json.Unmarshal(raw, &review) != nil || review.Revision.ID != id || review.Revision.WorkspaceID != workspaceID ||
		review.Expires <= h.clock.Now().Unix() || review.TestMode != database.IsTestMode(ctx) {
		return catalog.Revision{}, rpcError(connect.CodeFailedPrecondition, "This food review has expired or is invalid. Review it again before saving.")
	}
	saved, err = h.catalog.Create(ctx, review.Revision)
	if err == nil {
		return saved, nil
	}
	// Concurrent confirmations converge on the same immutable revision.
	if saved, err := h.catalog.Get(ctx, id, workspaceID, 1); err == nil && saved.SourceType == "usda_fdc" {
		return saved, nil
	}
	return catalog.Revision{}, rpcError(connect.CodeInternal, "The food was not saved. You can retry the review.")
}
