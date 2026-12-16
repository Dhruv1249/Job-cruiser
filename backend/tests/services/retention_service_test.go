package services_test

import (
	"os"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
)

/*
TestResolveJobRetentionDays verifies environment parsing and safe bounds for job retention window.
*/
func TestResolveJobRetentionDays(t *testing.T) {
	originalValue := os.Getenv("JOB_RETENTION_DAYS")
	defer os.Setenv("JOB_RETENTION_DAYS", originalValue)

	os.Setenv("JOB_RETENTION_DAYS", "")
	if days := services.ResolveJobRetentionDays(); days != services.DefaultJobRetentionDays {
		t.Errorf("expected default %d days, got %d", services.DefaultJobRetentionDays, days)
	}

	os.Setenv("JOB_RETENTION_DAYS", "45")
	if days := services.ResolveJobRetentionDays(); days != 45 {
		t.Errorf("expected 45 days, got %d", days)
	}

	os.Setenv("JOB_RETENTION_DAYS", "-5")
	if days := services.ResolveJobRetentionDays(); days != services.DefaultJobRetentionDays {
		t.Errorf("expected fallback to default %d for negative value, got %d", services.DefaultJobRetentionDays, days)
	}

	os.Setenv("JOB_RETENTION_DAYS", "not-a-number")
	if days := services.ResolveJobRetentionDays(); days != services.DefaultJobRetentionDays {
		t.Errorf("expected fallback to default %d for invalid string, got %d", services.DefaultJobRetentionDays, days)
	}
}
