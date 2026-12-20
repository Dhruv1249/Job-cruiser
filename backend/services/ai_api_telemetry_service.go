package services

import (
	"context"
	"errors"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/genai"
)

const (
	defaultTelemetryTimezone   = "Asia/Kolkata"
	defaultTelemetryLookback   = 30
	maxTelemetryErrorMessage   = 300
	telemetryWriteTimeout      = 5 * time.Second
)

var telemetryHTTPStatusRegex = regexp.MustCompile(`\b(400|401|403|404|408|409|422|429|500|502|503|504)\b`)

/*
AIAPIDailyMetricRow represents one daily aggregated call count record for a single provider and model.
*/
type AIAPIDailyMetricRow struct {
	MetricDate   string `json:"metric_date"`
	Provider     string `json:"provider"`
	ModelName    string `json:"model_name"`
	TotalCalls   int64  `json:"total_calls"`
	SuccessCalls int64  `json:"success_calls"`
	FailedCalls  int64  `json:"failed_calls"`
}

/*
AIAPIDailyErrorRow represents one daily aggregated error-code record for a single provider and model.
*/
type AIAPIDailyErrorRow struct {
	MetricDate       string `json:"metric_date"`
	Provider         string `json:"provider"`
	ModelName        string `json:"model_name"`
	ErrorCode        string `json:"error_code"`
	ErrorCount       int64  `json:"error_count"`
	LastErrorMessage string `json:"last_error_message"`
}

/*
AIAPIErrorCodeStat summarizes occurrences of a single error code for a model.
*/
type AIAPIErrorCodeStat struct {
	ErrorCode        string `json:"error_code"`
	Count            int64  `json:"count"`
	LastErrorMessage string `json:"last_error_message"`
}

/*
AIModelDailyUsage summarizes a single model's call volume and errors on a given date.
*/
type AIModelDailyUsage struct {
	Provider     string               `json:"provider"`
	ModelName    string               `json:"model_name"`
	TotalCalls   int64                `json:"total_calls"`
	SuccessCalls int64                `json:"success_calls"`
	FailedCalls  int64                `json:"failed_calls"`
	ErrorCodes   []AIAPIErrorCodeStat `json:"error_codes"`
}

/*
AIDailyAPIUsage groups all model call stats for a single calendar day.
*/
type AIDailyAPIUsage struct {
	Date         string              `json:"date"`
	TotalCalls   int64               `json:"total_calls"`
	SuccessCalls int64               `json:"success_calls"`
	FailedCalls  int64               `json:"failed_calls"`
	Models       []AIModelDailyUsage `json:"models"`
}

/*
AIAPITelemetrySummary encapsulates daily and 30-day per-model AI API call and error metrics.
*/
type AIAPITelemetrySummary struct {
	TotalCallsToday  int64               `json:"total_calls_today"`
	TotalErrorsToday int64               `json:"total_errors_today"`
	TotalCalls7d     int64               `json:"total_calls_7d"`
	TotalCalls30d    int64               `json:"total_calls_30d"`
	DailySummary     []AIDailyAPIUsage   `json:"daily_summary"`
	ModelTotals      []AIModelDailyUsage `json:"model_totals"`
}

func resolveTelemetryTimezone() string {
	configured := strings.TrimSpace(os.Getenv("APP_TIMEZONE"))
	if configured == "" {
		return defaultTelemetryTimezone
	}
	return configured
}

/*
ClassifyAIErrorCode normalizes an HTTP status code or Go error into a concise error-code label for telemetry aggregation.
*/
func ClassifyAIErrorCode(statusCode int, callErr error) string {
	if callErr == nil && (statusCode == 0 || (statusCode >= 200 && statusCode < 300)) {
		return ""
	}
	if statusCode >= 400 {
		return strconv.Itoa(statusCode)
	}
	if callErr == nil {
		return "UNKNOWN_ERROR"
	}

	var apiErr genai.APIError
	if errors.As(callErr, &apiErr) && apiErr.Code > 0 {
		return strconv.Itoa(apiErr.Code)
	}

	if errors.Is(callErr, context.DeadlineExceeded) {
		return "TIMEOUT"
	}

	lowered := strings.ToLower(callErr.Error())
	if strings.Contains(lowered, "deadline exceeded") ||
		strings.Contains(lowered, "timed out") ||
		strings.Contains(lowered, "timeout") {
		return "TIMEOUT"
	}

	if match := telemetryHTTPStatusRegex.FindStringSubmatch(lowered); len(match) >= 2 {
		return match[1]
	}

	if strings.Contains(lowered, "resource_exhausted") ||
		strings.Contains(lowered, "resource exhausted") ||
		strings.Contains(lowered, "too many requests") ||
		strings.Contains(lowered, "rate limit") {
		return "429"
	}
	if strings.Contains(lowered, "service unavailable") || strings.Contains(lowered, "unavailable") {
		return "503"
	}
	if strings.Contains(lowered, "bad gateway") {
		return "502"
	}
	if strings.Contains(lowered, "unmarshal") || strings.Contains(lowered, "json") {
		return "PARSE_ERROR"
	}
	if strings.Contains(lowered, "dial ") ||
		strings.Contains(lowered, "connection") ||
		strings.Contains(lowered, "eof") ||
		strings.Contains(lowered, "reset by peer") ||
		strings.Contains(lowered, "no such host") ||
		strings.Contains(lowered, "http request failed") {
		return "NETWORK_ERROR"
	}

	return "UNKNOWN_ERROR"
}

/*
RecordAIAPICall asynchronously increments daily per-model call counters and error-code tallies in Postgres.
*/
func RecordAIAPICall(
	_ context.Context,
	databasePool *pgxpool.Pool,
	provider string,
	modelName string,
	statusCode int,
	callErr error,
) {
	if databasePool == nil {
		return
	}

	normalizedProvider := strings.ToLower(strings.TrimSpace(provider))
	if normalizedProvider == "" {
		normalizedProvider = "unknown"
	}
	normalizedModel := strings.TrimSpace(modelName)
	if normalizedModel == "" {
		normalizedModel = "unknown"
	}

	errorCode := ClassifyAIErrorCode(statusCode, callErr)
	isSuccess := errorCode == ""
	var errMessage string
	if callErr != nil {
		errMessage = strings.TrimSpace(callErr.Error())
	} else if !isSuccess {
		errMessage = http.StatusText(statusCode)
	}
	if len(errMessage) > maxTelemetryErrorMessage {
		errMessage = errMessage[:maxTelemetryErrorMessage]
	}

	timezoneName := resolveTelemetryTimezone()

	go func() {
		writeCtx, cancel := context.WithTimeout(context.Background(), telemetryWriteTimeout)
		defer cancel()

		var successDelta, failedDelta int64
		if isSuccess {
			successDelta = 1
		} else {
			failedDelta = 1
		}

		metricQuery := `
			INSERT INTO ai_api_daily_metrics (
				metric_date, provider, model_name, total_calls, success_calls, failed_calls, updated_at
			)
			VALUES (
				(CURRENT_TIMESTAMP AT TIME ZONE $1)::date,
				$2, $3, 1, $4, $5, CURRENT_TIMESTAMP
			)
			ON CONFLICT (metric_date, provider, model_name)
			DO UPDATE SET
				total_calls = ai_api_daily_metrics.total_calls + 1,
				success_calls = ai_api_daily_metrics.success_calls + EXCLUDED.success_calls,
				failed_calls = ai_api_daily_metrics.failed_calls + EXCLUDED.failed_calls,
				updated_at = CURRENT_TIMESTAMP;
		`
		_, _ = databasePool.Exec(writeCtx, metricQuery, timezoneName, normalizedProvider, normalizedModel, successDelta, failedDelta)

		if !isSuccess {
			errorQuery := `
				INSERT INTO ai_api_daily_errors (
					metric_date, provider, model_name, error_code, error_count, last_error_message, last_occurred_at
				)
				VALUES (
					(CURRENT_TIMESTAMP AT TIME ZONE $1)::date,
					$2, $3, $4, 1, $5, CURRENT_TIMESTAMP
				)
				ON CONFLICT (metric_date, provider, model_name, error_code)
				DO UPDATE SET
					error_count = ai_api_daily_errors.error_count + 1,
					last_error_message = CASE WHEN EXCLUDED.last_error_message <> '' THEN EXCLUDED.last_error_message ELSE ai_api_daily_errors.last_error_message END,
					last_occurred_at = CURRENT_TIMESTAMP;
			`
			_, _ = databasePool.Exec(writeCtx, errorQuery, timezoneName, normalizedProvider, normalizedModel, errorCode, errMessage)
		}
	}()
}

/*
FetchAIAPITelemetrySummary queries recent daily AI model metrics and error counts from Postgres and builds a structured summary.
*/
func FetchAIAPITelemetrySummary(ctx context.Context, databasePool *pgxpool.Pool, lookbackDays int) (AIAPITelemetrySummary, error) {
	if lookbackDays <= 0 {
		lookbackDays = defaultTelemetryLookback
	}
	location, errLoc := time.LoadLocation(resolveTelemetryTimezone())
	if errLoc != nil {
		location = time.FixedZone("IST", 5*3600+30*60)
	}
	referenceTime := time.Now().In(location)

	if databasePool == nil {
		return BuildAIAPITelemetrySummary(nil, nil, referenceTime), nil
	}

	cutoffDate := referenceTime.AddDate(0, 0, -(lookbackDays - 1)).Format("2006-01-02")

	var dailyRows []AIAPIDailyMetricRow
	metricRows, errMetrics := databasePool.Query(ctx, `
		SELECT TO_CHAR(metric_date, 'YYYY-MM-DD'), provider, model_name,
		       total_calls, success_calls, failed_calls
		FROM ai_api_daily_metrics
		WHERE metric_date >= $1::date
		ORDER BY metric_date DESC, total_calls DESC, model_name ASC;
	`, cutoffDate)
	if errMetrics != nil {
		return BuildAIAPITelemetrySummary(nil, nil, referenceTime), errMetrics
	}
	defer metricRows.Close()
	for metricRows.Next() {
		var row AIAPIDailyMetricRow
		if scanErr := metricRows.Scan(&row.MetricDate, &row.Provider, &row.ModelName, &row.TotalCalls, &row.SuccessCalls, &row.FailedCalls); scanErr == nil {
			dailyRows = append(dailyRows, row)
		}
	}

	var errorRows []AIAPIDailyErrorRow
	errQueryRows, errErrors := databasePool.Query(ctx, `
		SELECT TO_CHAR(metric_date, 'YYYY-MM-DD'), provider, model_name,
		       error_code, error_count, COALESCE(last_error_message, '')
		FROM ai_api_daily_errors
		WHERE metric_date >= $1::date
		ORDER BY metric_date DESC, error_count DESC, error_code ASC;
	`, cutoffDate)
	if errErrors == nil {
		defer errQueryRows.Close()
		for errQueryRows.Next() {
			var row AIAPIDailyErrorRow
			if scanErr := errQueryRows.Scan(&row.MetricDate, &row.Provider, &row.ModelName, &row.ErrorCode, &row.ErrorCount, &row.LastErrorMessage); scanErr == nil {
				errorRows = append(errorRows, row)
			}
		}
	}

	return BuildAIAPITelemetrySummary(dailyRows, errorRows, referenceTime), nil
}

/*
BuildAIAPITelemetrySummary aggregates daily AI API call and error rows into daily and 30-day per-model summaries.
*/
func BuildAIAPITelemetrySummary(
	dailyRows []AIAPIDailyMetricRow,
	errorRows []AIAPIDailyErrorRow,
	referenceTime time.Time,
) AIAPITelemetrySummary {
	todayStr := referenceTime.Format("2006-01-02")
	sevenDayCutoff := referenceTime.AddDate(0, 0, -6).Format("2006-01-02")

	type modelDayKey struct {
		date     string
		provider string
		model    string
	}
	type modelKey struct {
		provider string
		model    string
	}

	dailyErrorMap := make(map[modelDayKey][]AIAPIErrorCodeStat)
	totalErrorMap := make(map[modelKey]map[string]*AIAPIErrorCodeStat)

	for _, errRow := range errorRows {
		dayKey := modelDayKey{date: errRow.MetricDate, provider: errRow.Provider, model: errRow.ModelName}
		dailyErrorMap[dayKey] = append(dailyErrorMap[dayKey], AIAPIErrorCodeStat{
			ErrorCode:        errRow.ErrorCode,
			Count:            errRow.ErrorCount,
			LastErrorMessage: errRow.LastErrorMessage,
		})

		aggKey := modelKey{provider: errRow.Provider, model: errRow.ModelName}
		if totalErrorMap[aggKey] == nil {
			totalErrorMap[aggKey] = make(map[string]*AIAPIErrorCodeStat)
		}
		existing, exists := totalErrorMap[aggKey][errRow.ErrorCode]
		if !exists {
			totalErrorMap[aggKey][errRow.ErrorCode] = &AIAPIErrorCodeStat{
				ErrorCode:        errRow.ErrorCode,
				Count:            errRow.ErrorCount,
				LastErrorMessage: errRow.LastErrorMessage,
			}
		} else {
			existing.Count += errRow.ErrorCount
			if errRow.LastErrorMessage != "" && existing.LastErrorMessage == "" {
				existing.LastErrorMessage = errRow.LastErrorMessage
			}
		}
	}

	dayBuckets := make(map[string]*AIDailyAPIUsage)
	modelTotalsMap := make(map[modelKey]*AIModelDailyUsage)

	var totalCallsToday, totalErrorsToday, totalCalls7d, totalCalls30d int64

	for _, row := range dailyRows {
		totalCalls30d += row.TotalCalls
		if row.MetricDate == todayStr {
			totalCallsToday += row.TotalCalls
			totalErrorsToday += row.FailedCalls
		}
		if row.MetricDate >= sevenDayCutoff {
			totalCalls7d += row.TotalCalls
		}

		dayBucket, exists := dayBuckets[row.MetricDate]
		if !exists {
			dayBucket = &AIDailyAPIUsage{
				Date:   row.MetricDate,
				Models: []AIModelDailyUsage{},
			}
			dayBuckets[row.MetricDate] = dayBucket
		}
		dayBucket.TotalCalls += row.TotalCalls
		dayBucket.SuccessCalls += row.SuccessCalls
		dayBucket.FailedCalls += row.FailedCalls

		errStats := dailyErrorMap[modelDayKey{date: row.MetricDate, provider: row.Provider, model: row.ModelName}]
		if errStats == nil {
			errStats = []AIAPIErrorCodeStat{}
		}
		sort.Slice(errStats, func(i, j int) bool {
			if errStats[i].Count != errStats[j].Count {
				return errStats[i].Count > errStats[j].Count
			}
			return errStats[i].ErrorCode < errStats[j].ErrorCode
		})

		dayBucket.Models = append(dayBucket.Models, AIModelDailyUsage{
			Provider:     row.Provider,
			ModelName:    row.ModelName,
			TotalCalls:   row.TotalCalls,
			SuccessCalls: row.SuccessCalls,
			FailedCalls:  row.FailedCalls,
			ErrorCodes:   errStats,
		})

		aggKey := modelKey{provider: row.Provider, model: row.ModelName}
		aggItem, aggExists := modelTotalsMap[aggKey]
		if !aggExists {
			aggItem = &AIModelDailyUsage{
				Provider:   row.Provider,
				ModelName:  row.ModelName,
				ErrorCodes: []AIAPIErrorCodeStat{},
			}
			modelTotalsMap[aggKey] = aggItem
		}
		aggItem.TotalCalls += row.TotalCalls
		aggItem.SuccessCalls += row.SuccessCalls
		aggItem.FailedCalls += row.FailedCalls
	}

	dailyList := make([]AIDailyAPIUsage, 0, len(dayBuckets))
	for _, dayItem := range dayBuckets {
		sort.Slice(dayItem.Models, func(i, j int) bool {
			if dayItem.Models[i].TotalCalls != dayItem.Models[j].TotalCalls {
				return dayItem.Models[i].TotalCalls > dayItem.Models[j].TotalCalls
			}
			return dayItem.Models[i].ModelName < dayItem.Models[j].ModelName
		})
		dailyList = append(dailyList, *dayItem)
	}
	sort.Slice(dailyList, func(i, j int) bool {
		return dailyList[i].Date > dailyList[j].Date
	})

	modelTotalsList := make([]AIModelDailyUsage, 0, len(modelTotalsMap))
	for aggKey, aggItem := range modelTotalsMap {
		for _, errStat := range totalErrorMap[aggKey] {
			aggItem.ErrorCodes = append(aggItem.ErrorCodes, *errStat)
		}
		sort.Slice(aggItem.ErrorCodes, func(i, j int) bool {
			if aggItem.ErrorCodes[i].Count != aggItem.ErrorCodes[j].Count {
				return aggItem.ErrorCodes[i].Count > aggItem.ErrorCodes[j].Count
			}
			return aggItem.ErrorCodes[i].ErrorCode < aggItem.ErrorCodes[j].ErrorCode
		})
		modelTotalsList = append(modelTotalsList, *aggItem)
	}
	sort.Slice(modelTotalsList, func(i, j int) bool {
		if modelTotalsList[i].TotalCalls != modelTotalsList[j].TotalCalls {
			return modelTotalsList[i].TotalCalls > modelTotalsList[j].TotalCalls
		}
		return modelTotalsList[i].ModelName < modelTotalsList[j].ModelName
	})

	return AIAPITelemetrySummary{
		TotalCallsToday:  totalCallsToday,
		TotalErrorsToday: totalErrorsToday,
		TotalCalls7d:     totalCalls7d,
		TotalCalls30d:    totalCalls30d,
		DailySummary:     dailyList,
		ModelTotals:      modelTotalsList,
	}
}
