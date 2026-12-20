package services_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
	"golang.org/x/oauth2"
)

/*
TestFCMServiceIncludesClickActionAndJobID verifies Android push payloads include FLUTTER_NOTIFICATION_CLICK and deep-link data fields.
*/
func TestFCMServiceIncludesClickActionAndJobID(t *testing.T) {
	var capturedPayload map[string]any

	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		bodyBytes, _ := io.ReadAll(request.Body)
		_ = json.Unmarshal(bodyBytes, &capturedPayload)
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(`{"name":"projects/test/messages/1"}`))
	}))
	defer mockServer.Close()

	staticTokenSource := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "mock-oauth-token"})
	fcmService := services.NewFCMServiceForTest("test-project", staticTokenSource, mockServer.Client(), mockServer.URL)

	err := fcmService.SendPushNotification(
		context.Background(),
		"device-token-123",
		"High Match Found (90%): Backend Engineer",
		"90% match for Backend Engineer at Acme",
		map[string]string{
			"job_id": "job-uuid-456",
			"type":   "high_match",
		},
	)
	if err != nil {
		t.Fatalf("expected SendPushNotification to succeed, got error: %v", err)
	}

	message, ok := capturedPayload["message"].(map[string]any)
	if !ok {
		t.Fatalf("expected message wrapper in FCM payload, got: %+v", capturedPayload)
	}
	dataMap, ok := message["data"].(map[string]any)
	if !ok || dataMap["job_id"] != "job-uuid-456" || dataMap["type"] != "high_match" {
		t.Fatalf("expected job_id and type in FCM data payload, got: %+v", dataMap)
	}
	androidCfg, ok := message["android"].(map[string]any)
	if !ok {
		t.Fatalf("expected android config in FCM payload, got: %+v", message)
	}
	androidNotif, ok := androidCfg["notification"].(map[string]any)
	if !ok || androidNotif["click_action"] != "FLUTTER_NOTIFICATION_CLICK" {
		t.Fatalf("expected click_action FLUTTER_NOTIFICATION_CLICK in android.notification, got: %+v", androidNotif)
	}
}
