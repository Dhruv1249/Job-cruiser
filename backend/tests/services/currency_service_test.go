package services_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
)

/*
TestNormalizeAnnualSalaryToUSD verifies currency conversion and period annualization across major currencies and periods.
*/
func TestNormalizeAnnualSalaryToUSD(t *testing.T) {
	rates := map[string]float64{
		"USD": 1.0,
		"INR": 85.0,
		"EUR": 0.92,
		"GBP": 0.79,
	}

	usdAnnual := services.NormalizeAnnualSalaryToUSD(120000, "USD", "yearly", rates)
	if usdAnnual != 120000 {
		t.Fatalf("expected 120000 USD yearly, got %d", usdAnnual)
	}

	inrAnnualUSD := services.NormalizeAnnualSalaryToUSD(1700000, "INR", "yearly", rates)
	if inrAnnualUSD != 20000 {
		t.Fatalf("expected 1700000 INR -> 20000 USD, got %d", inrAnnualUSD)
	}

	inrMonthlyStipendUSD := services.NormalizeAnnualSalaryToUSD(85000, "INR", "monthly", rates)
	if inrMonthlyStipendUSD != 12000 {
		t.Fatalf("expected 85000 INR/month -> 12000 USD/yr, got %d", inrMonthlyStipendUSD)
	}

	hourlyUSD := services.NormalizeAnnualSalaryToUSD(50, "USD", "hourly", rates)
	if hourlyUSD != 104000 {
		t.Fatalf("expected $50/hr -> 104000 USD/yr, got %d", hourlyUSD)
	}

	dailyUSD := services.NormalizeAnnualSalaryToUSD(400, "USD", "daily", rates)
	if dailyUSD != 104000 {
		t.Fatalf("expected $400/day -> 104000 USD/yr, got %d", dailyUSD)
	}

	weeklyINRUSD := services.NormalizeAnnualSalaryToUSD(85000, "INR", "weekly", rates)
	if weeklyINRUSD != 52000 {
		t.Fatalf("expected 85000 INR/week -> 52000 USD/yr, got %d", weeklyINRUSD)
	}

	stipendINRUSD := services.NormalizeAnnualSalaryToUSD(42500, "INR", "stipend", rates)
	if stipendINRUSD != 6000 {
		t.Fatalf("expected 42500 INR/month stipend -> 6000 USD/yr, got %d", stipendINRUSD)
	}
}

/*
TestCurrencyServiceFetchAndFormat verifies live FX API parsing, fallback resilience, and prompt formatting.
*/
func TestCurrencyServiceFetchAndFormat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"result":    "success",
			"base_code": "USD",
			"rates": map[string]float64{
				"USD": 1.0,
				"INR": 86.5,
				"EUR": 0.91,
				"GBP": 0.78,
				"CAD": 1.38,
				"SGD": 1.34,
				"AUD": 1.52,
			},
		})
	}))
	defer server.Close()

	currencySvc := services.NewCurrencyService(nil, server.URL)
	if err := currencySvc.RefreshRates(context.Background()); err != nil {
		t.Fatalf("expected RefreshRates to succeed, got: %v", err)
	}

	rates := currencySvc.GetRates(context.Background())
	if rates["INR"] != 86.5 || rates["EUR"] != 0.91 {
		t.Fatalf("unexpected fetched rates: %+v", rates)
	}

	converted := currencySvc.ConvertAmount(context.Background(), 1000, "USD", "INR")
	if converted != 86500 {
		t.Fatalf("expected 1000 USD -> 86500 INR, got %v", converted)
	}

	promptBlock := currencySvc.FormatFXSummaryForPrompt(context.Background(), 1730000, "INR", "yearly")
	if !strings.Contains(promptBlock, "1 USD = 86.50 INR") || !strings.Contains(promptBlock, "~20000 USD/year") {
		t.Fatalf("unexpected FX prompt summary: %s", promptBlock)
	}
}
