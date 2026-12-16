package utils_test

import (
	"strings"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/utils"
)

/*
TestBuildSearchTSQuery verifies that user search queries are safely converted into PostgreSQL tsquery expressions with tech synonym expansion.
*/
func TestBuildSearchTSQuery(t *testing.T) {
	testCases := []struct {
		name              string
		input             string
		expectedEmpty     bool
		expectedSubstrings []string
	}{
		{
			name:              "empty input returns empty",
			input:             "   ",
			expectedEmpty:     true,
			expectedSubstrings: nil,
		},
		{
			name:              "single keyword go expands to golang",
			input:             "go",
			expectedEmpty:     false,
			expectedSubstrings: []string{"go", "golang"},
		},
		{
			name:              "golang does not expand to common verb go",
			input:             "golang",
			expectedEmpty:     false,
			expectedSubstrings: []string{"golang"},
		},
		{
			name:              "k8s expands to kubernetes",
			input:             "k8s",
			expectedEmpty:     false,
			expectedSubstrings: []string{"k8s", "kubernetes"},
		},
		{
			name:              "multi-word query joins groups with AND",
			input:             "backend python",
			expectedEmpty:     false,
			expectedSubstrings: []string{"backend", "python", "&"},
		},
		{
			name:              "special characters like c++ do not break tsquery syntax",
			input:             "c++ backend: engineer!",
			expectedEmpty:     false,
			expectedSubstrings: []string{"backend", "engineer"},
		},
		{
			name:              "punctuation only returns empty",
			input:             "!!! ??? ---",
			expectedEmpty:     true,
			expectedSubstrings: nil,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := utils.BuildSearchTSQuery(testCase.input)
			if testCase.expectedEmpty {
				if result != "" {
					t.Errorf("expected empty tsquery for %q, got %q", testCase.input, result)
				}
				return
			}
			if result == "" {
				t.Fatalf("expected non-empty tsquery for %q, got empty", testCase.input)
			}
			for _, sub := range testCase.expectedSubstrings {
				if !strings.Contains(result, sub) {
					t.Errorf("expected tsquery %q to contain %q", result, sub)
				}
			}
		})
	}
}

/*
TestComputeURLHashConsistency verifies deterministic 32-byte SHA-256 hashing of normalized URLs.
*/
func TestComputeURLHashConsistency(t *testing.T) {
	hashOne := utils.ComputeURLHash("https://example.com/jobs/123")
	hashTwo := utils.ComputeURLHash("  https://example.com/jobs/123  ")
	hashThree := utils.ComputeURLHash("https://example.com/jobs/456")

	if len(hashOne) != 32 {
		t.Fatalf("expected 32-byte SHA-256 hash, got %d bytes", len(hashOne))
	}
	if string(hashOne) != string(hashTwo) {
		t.Errorf("expected trimmed URLs to yield identical hashes")
	}
	if string(hashOne) == string(hashThree) {
		t.Errorf("expected distinct URLs to yield distinct hashes")
	}
}
