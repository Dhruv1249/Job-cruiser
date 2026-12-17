package services

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultFXAPIEndpoint = "https://open.er-api.com/v6/latest/USD"
	fxRefreshInterval    = 12 * time.Hour
	fxHTTPTimeout        = 10 * time.Second
)

/*
CurrencyService maintains live USD-based foreign exchange rates backed by PostgreSQL and an external FX feed.
*/
type CurrencyService struct {
	DB          *pgxpool.Pool
	APIEndpoint string
	HTTPClient  *http.Client
	mu          sync.RWMutex
	rates       map[string]float64
	lastUpdated time.Time
}

func defaultFallbackFXRates() map[string]float64 {
	return map[string]float64{
		"USD": 1.0,
		"INR": 85.0,
		"EUR": 0.92,
		"GBP": 0.79,
		"CAD": 1.38,
		"SGD": 1.34,
		"AUD": 1.53,
		"JPY": 152.0,
		"AED": 3.67,
		"CHF": 0.88,
		"SEK": 10.6,
		"PLN": 4.0,
	}
}

/*
NewCurrencyService constructs a CurrencyService with fallback rates and configurable FX API URL.
*/
func NewCurrencyService(databasePool *pgxpool.Pool, apiEndpoint string) *CurrencyService {
	resolvedEndpoint := strings.TrimSpace(apiEndpoint)
	if resolvedEndpoint == "" {
		resolvedEndpoint = strings.TrimSpace(os.Getenv("FX_RATES_API_URL"))
	}
	if resolvedEndpoint == "" {
		resolvedEndpoint = defaultFXAPIEndpoint
	}

	return &CurrencyService{
		DB:          databasePool,
		APIEndpoint: resolvedEndpoint,
		HTTPClient:  &http.Client{Timeout: fxHTTPTimeout},
		rates:       defaultFallbackFXRates(),
	}
}

/*
RefreshRates fetches live FX rates relative to USD, caches them in memory, and persists them to PostgreSQL.
*/
func (service *CurrencyService) RefreshRates(ctx context.Context) error {
	if service.APIEndpoint == "" {
		return fmt.Errorf("FX API endpoint is not configured")
	}

	request, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, service.APIEndpoint, nil)
	if reqErr != nil {
		return reqErr
	}

	response, doErr := service.HTTPClient.Do(request)
	if doErr != nil {
		return doErr
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("FX API returned status %d", response.StatusCode)
	}

	var decoded struct {
		Rates map[string]float64 `json:"rates"`
	}
	if decodeErr := json.NewDecoder(response.Body).Decode(&decoded); decodeErr != nil {
		return decodeErr
	}
	if len(decoded.Rates) == 0 {
		return fmt.Errorf("FX API returned empty rates map")
	}

	normalizedRates := defaultFallbackFXRates()
	for currencyCode, rate := range decoded.Rates {
		upperCode := strings.ToUpper(strings.TrimSpace(currencyCode))
		if upperCode != "" && rate > 0 {
			normalizedRates[upperCode] = rate
		}
	}
	normalizedRates["USD"] = 1.0

	service.mu.Lock()
	service.rates = normalizedRates
	service.lastUpdated = time.Now().UTC()
	service.mu.Unlock()

	if service.DB != nil {
		for currencyCode, rate := range normalizedRates {
			_, _ = service.DB.Exec(
				ctx,
				`INSERT INTO currency_exchange_rates (currency_code, rate_from_usd, updated_at)
				 VALUES ($1, $2, CURRENT_TIMESTAMP)
				 ON CONFLICT (currency_code) DO UPDATE SET rate_from_usd = EXCLUDED.rate_from_usd, updated_at = CURRENT_TIMESTAMP`,
				currencyCode,
				rate,
			)
		}
	}

	return nil
}

/*
LoadFromDatabase hydrates cached FX rates from currency_exchange_rates when available.
*/
func (service *CurrencyService) LoadFromDatabase(ctx context.Context) {
	if service.DB == nil {
		return
	}
	rows, err := service.DB.Query(ctx, `SELECT currency_code, rate_from_usd, updated_at FROM currency_exchange_rates`)
	if err != nil {
		return
	}
	defer rows.Close()

	loaded := defaultFallbackFXRates()
	var newest time.Time
	hasRows := false
	for rows.Next() {
		var code string
		var rate float64
		var updatedAt time.Time
		if scanErr := rows.Scan(&code, &rate, &updatedAt); scanErr == nil && code != "" && rate > 0 {
			loaded[strings.ToUpper(strings.TrimSpace(code))] = rate
			hasRows = true
			if updatedAt.After(newest) {
				newest = updatedAt
			}
		}
	}
	if hasRows {
		service.mu.Lock()
		service.rates = loaded
		service.lastUpdated = newest
		service.mu.Unlock()
	}
}

/*
GetRates returns a safe copy of active USD-based FX rates, refreshing from DB if uninitialized.
*/
func (service *CurrencyService) GetRates(ctx context.Context) map[string]float64 {
	service.mu.RLock()
	if service.lastUpdated.IsZero() && service.DB != nil {
		service.mu.RUnlock()
		service.LoadFromDatabase(ctx)
		service.mu.RLock()
	}
	copied := make(map[string]float64, len(service.rates))
	for code, rate := range service.rates {
		copied[code] = rate
	}
	service.mu.RUnlock()
	return copied
}

/*
ConvertAmount converts a numeric compensation figure between two ISO currency codes using active USD-based rates.
*/
func (service *CurrencyService) ConvertAmount(ctx context.Context, amount float64, fromCurrency string, toCurrency string) float64 {
	rates := service.GetRates(ctx)
	return ConvertCurrencyAmount(amount, fromCurrency, toCurrency, rates)
}

/*
ConvertCurrencyAmount converts an amount from fromCurrency to toCurrency given a USD-based FX table.
*/
func ConvertCurrencyAmount(amount float64, fromCurrency string, toCurrency string, rates map[string]float64) float64 {
	if amount <= 0 {
		return 0
	}
	sourceCode := strings.ToUpper(strings.TrimSpace(fromCurrency))
	targetCode := strings.ToUpper(strings.TrimSpace(toCurrency))
	if sourceCode == "" {
		sourceCode = "USD"
	}
	if targetCode == "" {
		targetCode = "USD"
	}
	if sourceCode == targetCode {
		return amount
	}

	sourceRate, okSource := rates[sourceCode]
	if !okSource || sourceRate <= 0 {
		sourceRate = 1.0
	}
	targetRate, okTarget := rates[targetCode]
	if !okTarget || targetRate <= 0 {
		targetRate = 1.0
	}

	usdAmount := amount / sourceRate
	return math.Round(usdAmount*targetRate*100) / 100
}

/*
AnnualizeSalaryFloat converts daily, hourly, weekly, monthly, or stipend compensation into an annual figure in the same currency.
*/
func AnnualizeSalaryFloat(amount float64, salaryPeriod string) float64 {
	if amount <= 0 {
		return 0
	}
	normalizedPeriod := strings.ToLower(strings.TrimSpace(salaryPeriod))
	switch normalizedPeriod {
	case "hourly", "hour", "hr":
		return amount * 2080.0
	case "daily", "day", "per_day", "per day":
		return amount * 260.0
	case "weekly", "week", "wk":
		return amount * 52.0
	case "monthly", "month", "mo", "stipend":
		return amount * 12.0
	default:
		return amount
	}
}

/*
AnnualizeSalaryAmount converts daily, hourly, weekly, monthly, or stipend integer compensation into an annual figure in the same currency.
*/
func AnnualizeSalaryAmount(amount int, salaryPeriod string) float64 {
	return AnnualizeSalaryFloat(float64(amount), salaryPeriod)
}

/*
NormalizeAnnualSalaryFromFloatToUSD converts decimal or whole compensation with any currency and period into an annualized USD integer.
*/
func NormalizeAnnualSalaryFromFloatToUSD(amount float64, currency string, salaryPeriod string, rates map[string]float64) int {
	if amount <= 0 {
		return 0
	}
	annualInCurrency := AnnualizeSalaryFloat(amount, salaryPeriod)
	if len(rates) == 0 {
		rates = defaultFallbackFXRates()
	}
	usdFloat := ConvertCurrencyAmount(annualInCurrency, currency, "USD", rates)
	return int(math.Round(usdFloat))
}

/*
NormalizeAnnualSalaryToUSD converts compensation with any currency and period into an annualized USD integer.
*/
func NormalizeAnnualSalaryToUSD(amount int, currency string, salaryPeriod string, rates map[string]float64) int {
	return NormalizeAnnualSalaryFromFloatToUSD(float64(amount), currency, salaryPeriod, rates)
}

/*
FormatFXSummaryForPrompt builds a compact FX reference table and USD equivalent for AI salary matching.
*/
func (service *CurrencyService) FormatFXSummaryForPrompt(ctx context.Context, candidateMinSalary int, candidateCurrency string, candidatePeriod string) string {
	rates := service.GetRates(ctx)
	keyCurrencies := []string{"INR", "EUR", "GBP", "CAD", "SGD", "AUD", "JPY", "AED"}
	rateParts := make([]string, 0, len(keyCurrencies))
	for _, code := range keyCurrencies {
		if rate, ok := rates[code]; ok && rate > 0 {
			rateParts = append(rateParts, fmt.Sprintf("1 USD = %.2f %s", rate, code))
		}
	}
	sort.Strings(rateParts)

	normalizedCurrency := strings.ToUpper(strings.TrimSpace(candidateCurrency))
	if normalizedCurrency == "" {
		normalizedCurrency = "USD"
	}
	normalizedPeriod := strings.ToLower(strings.TrimSpace(candidatePeriod))
	if normalizedPeriod == "" {
		normalizedPeriod = "yearly"
	}

	var builder strings.Builder
	builder.WriteString("Reference FX Rates (use for cross-currency salary comparisons): ")
	builder.WriteString(strings.Join(rateParts, " | "))
	if candidateMinSalary > 0 {
		annualUSD := NormalizeAnnualSalaryToUSD(candidateMinSalary, normalizedCurrency, normalizedPeriod, rates)
		builder.WriteString(fmt.Sprintf("\nCandidate Minimum Compensation Target: %d %s (%s) [~%d USD/year]", candidateMinSalary, normalizedCurrency, normalizedPeriod, annualUSD))
	}
	return builder.String()
}

/*
StartBackgroundRefresh hydrates cached rates from DB, performs an immediate FX refresh, and updates every 12 hours.
*/
func (service *CurrencyService) StartBackgroundRefresh(ctx context.Context) {
	go func() {
		service.LoadFromDatabase(ctx)
		_ = service.RefreshRates(ctx)

		ticker := time.NewTicker(fxRefreshInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = service.RefreshRates(ctx)
			}
		}
	}()
}
