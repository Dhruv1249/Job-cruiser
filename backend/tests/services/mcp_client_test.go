package services_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
)

func TestMCPClientListProjectsSuccess(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer test-mcp-token" {
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		if request.Method != http.MethodPost || request.URL.Path != "/api/mcp/tool" {
			http.Error(writer, "not found", http.StatusNotFound)
			return
		}

		responsePayload := map[string]interface{}{
			"success": true,
			"result": map[string]interface{}{
				"projects": []string{"resume_master", "cover_letter_google"},
			},
		}
		writer.Header().Set("Content-Type", "application/json")
		json.NewEncoder(writer).Encode(responsePayload)
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "test-mcp-token")
	projects, err := client.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(projects) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(projects))
	}
	if projects[0] != "resume_master" || projects[1] != "cover_letter_google" {
		t.Fatalf("unexpected project names: %v", projects)
	}
}

func TestMCPClientReadProjectFileSuccess(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var requestBody map[string]interface{}
		json.NewDecoder(request.Body).Decode(&requestBody)

		if requestBody["tool"] != "read_project_file" {
			http.Error(writer, "invalid tool", http.StatusBadRequest)
			return
		}

		args := requestBody["arguments"].(map[string]interface{})
		if args["projectName"] != "resume_master" || args["filePath"] != "main.tex" {
			http.Error(writer, "invalid args", http.StatusBadRequest)
			return
		}

		responsePayload := map[string]interface{}{
			"success": true,
			"result": map[string]interface{}{
				"content": "\\documentclass{article}\n\\begin{document}\nHello World\n\\end{document}",
			},
		}
		writer.Header().Set("Content-Type", "application/json")
		json.NewEncoder(writer).Encode(responsePayload)
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "test-token")
	content, err := client.ReadProjectFile(context.Background(), "resume_master", "main.tex")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if content != "\\documentclass{article}\n\\begin{document}\nHello World\n\\end{document}" {
		t.Fatalf("unexpected file content: %s", content)
	}
}

func TestMCPClientWriteProjectFileSuccess(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var requestBody map[string]interface{}
		json.NewDecoder(request.Body).Decode(&requestBody)

		if requestBody["tool"] != "write_project_file" {
			http.Error(writer, "invalid tool", http.StatusBadRequest)
			return
		}

		responsePayload := map[string]interface{}{
			"success": true,
			"result": map[string]interface{}{
				"message": "Successfully wrote main.tex",
			},
		}
		writer.Header().Set("Content-Type", "application/json")
		json.NewEncoder(writer).Encode(responsePayload)
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "test-token")
	err := client.WriteProjectFile(context.Background(), "resume_master", "main.tex", "\\documentclass{article}")
	if err != nil {
		t.Fatalf("expected no error writing file, got: %v", err)
	}
}

func TestMCPClientCompileProjectSuccess(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		responsePayload := map[string]interface{}{
			"success": true,
			"result": map[string]interface{}{
				"status":    "compiled",
				"engine":    "xelatex",
				"outputLog": "Output written on main.pdf (1 page).",
				"errors":    "",
				"pdfPath":   "/projects/resume_master/main.pdf",
			},
		}
		writer.Header().Set("Content-Type", "application/json")
		json.NewEncoder(writer).Encode(responsePayload)
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "test-token")
	result, err := client.CompileProject(context.Background(), "resume_master", "xelatex", "main.tex")
	if err != nil {
		t.Fatalf("expected no compilation error, got: %v", err)
	}
	if result.Status != "compiled" || result.Engine != "xelatex" {
		t.Fatalf("unexpected compilation result: %+v", result)
	}
}

func TestMCPClientGetProjectPDFSuccess(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		responsePayload := map[string]interface{}{
			"success": true,
			"result": map[string]interface{}{
				"fileName":   "main.pdf",
				"mimeType":   "application/pdf",
				"base64Data": "JVBERi0xLjQK...",
				"sizeBytes":  1024,
			},
		}
		writer.Header().Set("Content-Type", "application/json")
		json.NewEncoder(writer).Encode(responsePayload)
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "test-token")
	pdfResult, err := client.GetProjectPDF(context.Background(), "resume_master", "main.pdf")
	if err != nil {
		t.Fatalf("expected no pdf error, got: %v", err)
	}
	if pdfResult.FileName != "main.pdf" || pdfResult.MimeType != "application/pdf" {
		t.Fatalf("unexpected pdf metadata: %+v", pdfResult)
	}
}

func TestGenerateMCPToken(testingContext *testing.T) {
	token1 := services.GenerateMCPToken("my_secret", "hash123", "my_repo")
	token2 := services.GenerateMCPToken("my_secret", "hash123", "my_repo")
	if token1 == "" || len(token1) != 64 {
		testingContext.Fatalf("expected 64-char hex token, got %s", token1)
	}
	if token1 != token2 {
		testingContext.Fatalf("expected deterministic token derivation, got %s vs %s", token1, token2)
	}

	diffToken := services.GenerateMCPToken("other_secret", "hash123", "my_repo")
	if token1 == diffToken {
		testingContext.Fatalf("different secret should yield different token")
	}

	if services.GenerateMCPToken("", "hash123", "my_repo") != "" {
		testingContext.Fatal("expected empty string when secret is empty")
	}
	if services.GenerateMCPToken("my_secret", "", "my_repo") != "" {
		testingContext.Fatal("expected empty string when ghTokenHash is empty")
	}
	if services.GenerateMCPToken("my_secret", "hash123", "") != "" {
		testingContext.Fatal("expected empty string when repoName is empty")
	}
}

func TestMCPClientUnauthorizedError(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Error(writer, `{"error":"Unauthorized MCP access"}`, http.StatusUnauthorized)
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "invalid-token")
	_, err := client.ListProjects(context.Background())
	if err == nil {
		t.Fatalf("expected authorization error, got nil")
	}
}

func TestMCPClientGetUserProfileSuccess(testingContext *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var requestBody map[string]interface{}
		json.NewDecoder(request.Body).Decode(&requestBody)

		if requestBody["tool"] != "get_user_profile" {
			http.Error(writer, "invalid tool", http.StatusBadRequest)
			return
		}

		args := requestBody["arguments"].(map[string]interface{})
		if args["projectName"] != "job_applications" || args["format"] != "markdown" || args["section"] != "skills" {
			http.Error(writer, "invalid args", http.StatusBadRequest)
			return
		}

		responsePayload := map[string]interface{}{
			"success": true,
			"result": map[string]interface{}{
				"projectName": "job_applications",
				"format":      "markdown",
				"section":     "skills",
				"content":     "Go, TypeScript, PostgreSQL",
			},
		}
		writer.Header().Set("Content-Type", "application/json")
		json.NewEncoder(writer).Encode(responsePayload)
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "test-token")
	profileResult, err := client.GetUserProfile(context.Background(), "job_applications", "markdown", "skills")
	if err != nil {
		testingContext.Fatalf("expected no error, got: %v", err)
	}
	if profileResult["format"] != "markdown" || profileResult["content"] != "Go, TypeScript, PostgreSQL" {
		testingContext.Fatalf("unexpected profile result: %+v", profileResult)
	}
}

/*
TestMCPClientBatchWriteFilesAndGetFileHistory verifies MCP batch_write_files and get_file_history RPC invocations.
*/
func TestMCPClientBatchWriteFilesAndGetFileHistory(testingContext *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var requestBody map[string]interface{}
		json.NewDecoder(request.Body).Decode(&requestBody)
		toolName, _ := requestBody["tool"].(string)
		args := requestBody["arguments"].(map[string]interface{})

		writer.Header().Set("Content-Type", "application/json")
		switch toolName {
		case "batch_write_files":
			filesArg := args["files"].([]interface{})
			if len(filesArg) != 2 {
				http.Error(writer, "expected 2 files", http.StatusBadRequest)
				return
			}
			json.NewEncoder(writer).Encode(map[string]interface{}{
				"success": true,
				"result": map[string]interface{}{
					"filesWritten": 2,
				},
			})
		case "get_file_history":
			if args["filePath"] != "profile/profile.json" {
				http.Error(writer, "unexpected path", http.StatusBadRequest)
				return
			}
			json.NewEncoder(writer).Encode(map[string]interface{}{
				"success": true,
				"result": map[string]interface{}{
					"commits": []map[string]interface{}{
						{
							"sha":      "abc123456",
							"shortSha": "abc1234",
							"author":   "User",
							"date":     "2026-12-17 15:00:00 +0530",
							"message":  "edit: profile/profile.json",
						},
					},
				},
			})
		default:
			http.Error(writer, "unknown tool", http.StatusBadRequest)
		}
	}))
	defer mockServer.Close()

	client := services.NewMCPClient(mockServer.URL, "test-token")
	batchErr := client.BatchWriteFiles(
		context.Background(),
		"job_applications",
		[]services.MCPBatchFileItem{
			{Path: "profile/profile.json", Content: "{}"},
			{Path: "profile/quick_fill.json", Content: "{}"},
		},
		"chore: sync profile",
	)
	if batchErr != nil {
		testingContext.Fatalf("BatchWriteFiles failed: %v", batchErr)
	}

	commits, historyErr := client.GetFileHistory(context.Background(), "job_applications", "profile/profile.json", 5)
	if historyErr != nil {
		testingContext.Fatalf("GetFileHistory failed: %v", historyErr)
	}
	if len(commits) != 1 || commits[0].SHA != "abc123456" {
		testingContext.Fatalf("unexpected commits: %+v", commits)
	}
}

