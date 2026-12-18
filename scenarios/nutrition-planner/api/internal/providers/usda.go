package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nutrition-planner/internal/httpc"
)

var (
	ErrAccessDenied = errors.New("provider access denied")
	ErrRateLimited  = errors.New("provider rate limited")
	ErrUnavailable  = errors.New("provider unavailable")
)

// USDAFoodDataCentral returns source data for review without writing catalog records.
type USDAFoodDataCentral struct {
	APIKey  string
	BaseURL string
	Client  httpc.Doer
	Now     func() time.Time
}

type usdaSearchResponse struct {
	Foods []struct {
		FDCID       int64  `json:"fdcId"`
		Description string `json:"description"`
		DataType    string `json:"dataType"`
		BrandOwner  string `json:"brandOwner"`
	} `json:"foods"`
}

type nutrientIdentity struct {
	Number string `json:"number"`
	Name   string `json:"name"`
	Unit   string `json:"unitName"`
}

type usdaFood struct {
	FDCID           int64  `json:"fdcId"`
	Description     string `json:"description"`
	DataType        string `json:"dataType"`
	BrandOwner      string `json:"brandOwner"`
	PublicationDate string `json:"publicationDate"`
	ServingSizeUnit string `json:"servingSizeUnit"`
	Nutrients       []struct {
		Nutrient nutrientIdentity `json:"nutrient"`
		Amount   *json.Number     `json:"amount"`
		Number   string           `json:"nutrientNumber"`
		Name     string           `json:"nutrientName"`
		Value    *json.Number     `json:"value"`
		Unit     string           `json:"unitName"`
	} `json:"foodNutrients"`
}

func (u USDAFoodDataCentral) endpoint() string {
	base := strings.TrimRight(strings.TrimSpace(u.BaseURL), "/")
	if base == "" {
		base = "https://api.nal.usda.gov/fdc/v1"
	}
	return base
}

func (u USDAFoodDataCentral) now() time.Time {
	if u.Now != nil {
		return u.Now().UTC()
	}
	return time.Now().UTC()
}

func (u USDAFoodDataCentral) request(ctx context.Context, path string, query url.Values, target any) error {
	if strings.TrimSpace(u.APIKey) == "" {
		return ErrNotConfigured
	}
	client := u.Client
	if client == nil {
		client = &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("api_key", u.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.endpoint()+path+"?"+query.Encode(), nil)
	if err != nil {
		return ErrUnavailable
	}
	resp, err := client.Do(req)
	if err != nil {
		// net/http request errors can contain the query string and credential.
		return ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrSourceNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w (status %d)", ErrAccessDenied, resp.StatusCode)
	case http.StatusTooManyRequests:
		return ErrRateLimited
	default:
		return ErrUnavailable
	}
	const maxBytes = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(data) > maxBytes || json.Unmarshal(data, target) != nil {
		return ErrUnavailable
	}
	return nil
}

func (u USDAFoodDataCentral) Search(ctx context.Context, query NutritionSearchQuery) ([]NutritionSearchResult, error) {
	var response usdaSearchResponse
	params := url.Values{"query": {query.Query}, "pageSize": {"25"}}
	if query.DataType != "" {
		params.Set("dataType", query.DataType)
	}
	if err := u.request(ctx, "/foods/search", params, &response); err != nil {
		return nil, err
	}
	observed := u.now().Format(time.DateOnly)
	out := make([]NutritionSearchResult, 0, len(response.Foods))
	for _, food := range response.Foods {
		if food.FDCID < 1 || strings.TrimSpace(food.Description) == "" {
			continue
		}
		out = append(out, NutritionSearchResult{
			SourceID: strconv.FormatInt(food.FDCID, 10), SourceVersion: "fdc-v1", ObservedAt: observed,
			ConceptID: strconv.FormatInt(food.FDCID, 10), Name: food.Description, ProductName: food.BrandOwner,
			DataType: food.DataType,
		})
		if len(out) == 25 {
			break
		}
	}
	return out, nil
}

func (u USDAFoodDataCentral) Detail(ctx context.Context, query NutritionQuery) (NutritionResult, error) {
	id, err := strconv.ParseInt(query.FoodID, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != query.FoodID {
		return NutritionResult{}, ErrSourceNotFound
	}
	var food usdaFood
	if err := u.request(ctx, "/food/"+strconv.FormatInt(id, 10), nil, &food); err != nil {
		return NutritionResult{}, err
	}
	if food.FDCID != id || strings.TrimSpace(food.Description) == "" || strings.TrimSpace(food.DataType) == "" {
		return NutritionResult{}, ErrUnavailable
	}
	values := make(map[string]string, len(food.Nutrients))
	conflicts := make(map[string]bool)
	for _, nutrient := range food.Nutrients {
		key, unit, amount := nutrient.Nutrient.Number, nutrient.Nutrient.Unit, nutrient.Amount
		if key == "" {
			key, unit, amount = nutrient.Number, nutrient.Unit, nutrient.Value
		}
		unit = strings.TrimSpace(unit)
		if key == "" || unit == "" || amount == nil || conflicts[key] {
			continue
		}
		value := amount.String() + " " + unit
		if previous, exists := values[key]; exists && !strings.EqualFold(previous, value) {
			delete(values, key)
			conflicts[key] = true
			continue
		}
		values[key] = value
	}
	version := food.PublicationDate
	if version == "" {
		version = "fdc-v1"
	}
	basis := "g"
	if strings.EqualFold(food.DataType, "Branded") {
		switch strings.ToLower(strings.TrimSpace(food.ServingSizeUnit)) {
		case "g":
		case "ml":
			basis = "mL"
		default:
			basis = ""
		}
	}
	return NutritionResult{
		SourceID: query.FoodID, SourceVersion: version, ObservedAt: u.now().Format(time.DateOnly),
		Name: food.Description, ProductName: food.BrandOwner, DataType: food.DataType, BasisUnit: basis,
		Values: values, Evidence: []string{"https://fdc.nal.usda.gov/food-details/" + query.FoodID + "/nutrients"},
	}, nil
}

var _ NutritionCatalog = USDAFoodDataCentral{}
