package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/services"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TailorHandler manages HTTP REST requests for AI resume and cover letter tailoring.
type TailorHandler struct {
	TailorService *services.ResumeTailorService
	DB            *pgxpool.Pool
	AESKey        []byte
	MCPSecret     string
	FCMService    *services.FCMService
}

/*
TailorRequestPayload defines incoming JSON parameters for tailoring operations.
*/
type TailorRequestPayload struct {
	JobID                   string `json:"job_id" binding:"required"`
	TargetPages             int    `json:"target_pages"`
	TargetResumePages       int    `json:"target_resume_pages"`
	TargetCoverLetterPages  int    `json:"target_cover_letter_pages"`
	ResumeTemplatePath      string `json:"resume_template_path"`
	CoverLetterTemplatePath string `json:"cover_letter_template_path"`
}

// NewTailorHandler initializes a TailorHandler with all required dependencies.
func NewTailorHandler(
	tailorService *services.ResumeTailorService,
	db *pgxpool.Pool,
	aesKey []byte,
	mcpSecret string,
	fcmService *services.FCMService,
) *TailorHandler {
	return &TailorHandler{
		TailorService: tailorService,
		DB:            db,
		AESKey:        aesKey,
		MCPSecret:     mcpSecret,
		FCMService:    fcmService,
	}
}

type jobTailoringRecord struct {
	Title     string
	Company   string
	Seniority string
	TechStack []string
	RawDesc   string
}

func (handler *TailorHandler) fetchJobTailoringRecord(ctx *gin.Context, jobID string) (*jobTailoringRecord, error) {
	var title, company, seniority, rawDesc string
	var techStackJSON []byte

	queryError := handler.DB.QueryRow(
		ctx.Request.Context(),
		`SELECT j.title, COALESCE(c.name, ''), COALESCE(j.seniority, ''), COALESCE(j.raw_desc, ''), COALESCE(j.tags, '[]'::jsonb)
		 FROM jobs j
		 LEFT JOIN companies c ON c.id = j.company_id
		 WHERE j.id = $1`,
		jobID,
	).Scan(&title, &company, &seniority, &rawDesc, &techStackJSON)

	if queryError != nil {
		return nil, fmt.Errorf("job not found: %w", queryError)
	}

	var techStack []string
	if unmarshalError := json.Unmarshal(techStackJSON, &techStack); unmarshalError != nil {
		techStack = []string{}
	}

	return &jobTailoringRecord{
		Title:     title,
		Company:   company,
		Seniority: seniority,
		TechStack: techStack,
		RawDesc:   rawDesc,
	}, nil
}

func (handler *TailorHandler) fetchUserBio(ctx *gin.Context, userID interface{}) string {
	var fullName, professionalHeadline, primaryEmail, contactEmail, phone, location, linkedInURL, gitHubURL, portfolioURL string
	var bioExperienceText, masterCVText, latexCV, parsedExperienceJSON string
	var customLinksJSON, skillsJSON, projectsJSON, experiencesJSON, educationJSON []byte
	var achievementsJSON, certificationsJSON, researchPatentsJSON, openSourceJSON []byte
	var targetLocationsJSON, targetIndustriesJSON []byte

	queryError := handler.DB.QueryRow(
		ctx.Request.Context(),
		`SELECT
			COALESCE(p.full_name, ''),
			COALESCE(p.professional_headline, ''),
			COALESCE(u.primary_email, ''),
			COALESCE(p.email, ''),
			COALESCE(p.phone, u.phone, ''),
			COALESCE(p.location, u.location, ''),
			COALESCE(p.linkedin_url, u.links->>'linkedin', ''),
			COALESCE(p.github_url, u.links->>'github', ''),
			COALESCE(p.portfolio_url, u.links->>'portfolio', ''),
			COALESCE(p.custom_links, '[]'::jsonb),
			COALESCE(p.target_locations, '[]'::jsonb),
			COALESCE(p.target_industries, '[]'::jsonb),
			COALESCE(p.bio_experience_text, ''),
			COALESCE(p.master_cv_text, ''),
			COALESCE(u.latex_cv, ''),
			COALESCE(u.parsed_experience::text, '[]'),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.skills, '[]'::jsonb)) > 0 THEN p.skills ELSE u.parsed_experience->'skills' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.projects, '[]'::jsonb)) > 0 THEN p.projects ELSE u.parsed_experience->'projects' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.experiences, '[]'::jsonb)) > 0 THEN p.experiences ELSE u.parsed_experience->'experience' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.education, '[]'::jsonb)) > 0 THEN p.education ELSE u.parsed_experience->'education' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.achievements, '[]'::jsonb)) > 0 THEN p.achievements ELSE u.parsed_experience->'achievements' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.certifications, '[]'::jsonb)) > 0 THEN p.certifications ELSE u.parsed_experience->'certifications' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.research_patents, '[]'::jsonb)) > 0 THEN p.research_patents ELSE u.parsed_experience->'research_patents' END, '[]'::jsonb),
			COALESCE(CASE WHEN jsonb_array_length(COALESCE(p.open_source_contributions, '[]'::jsonb)) > 0 THEN p.open_source_contributions ELSE u.parsed_experience->'open_source_contributions' END, '[]'::jsonb)
		 FROM users u
		 LEFT JOIN user_preferences p ON u.id = p.user_id
		 WHERE u.id = $1`,
		userID,
	).Scan(
		&fullName,
		&professionalHeadline,
		&primaryEmail,
		&contactEmail,
		&phone,
		&location,
		&linkedInURL,
		&gitHubURL,
		&portfolioURL,
		&customLinksJSON,
		&targetLocationsJSON,
		&targetIndustriesJSON,
		&bioExperienceText,
		&masterCVText,
		&latexCV,
		&parsedExperienceJSON,
		&skillsJSON,
		&projectsJSON,
		&experiencesJSON,
		&educationJSON,
		&achievementsJSON,
		&certificationsJSON,
		&researchPatentsJSON,
		&openSourceJSON,
	)
	if queryError != nil {
		return "Experienced software engineer with strong backend and cloud infrastructure skills."
	}

	var profile strings.Builder

	profile.WriteString("CANDIDATE CONTACT INFORMATION & LINKS (USE AS-IS, DO NOT MODIFY OR INVENT)\n")
	if fullName != "" {
		profile.WriteString(fmt.Sprintf("  Full Name: %s\n", fullName))
	}
	if professionalHeadline != "" {
		profile.WriteString(fmt.Sprintf("  Professional Headline: %s\n", professionalHeadline))
	}
	effectiveEmail := contactEmail
	if effectiveEmail == "" {
		effectiveEmail = primaryEmail
	}
	if effectiveEmail != "" {
		profile.WriteString(fmt.Sprintf("  Email: %s\n", effectiveEmail))
	}
	if phone != "" {
		profile.WriteString(fmt.Sprintf("  Phone: %s\n", phone))
	}
	if location != "" {
		profile.WriteString(fmt.Sprintf("  Location: %s\n", location))
	}
	if linkedInURL != "" {
		profile.WriteString(fmt.Sprintf("  LinkedIn: %s\n", linkedInURL))
	}
	if gitHubURL != "" {
		profile.WriteString(fmt.Sprintf("  GitHub: %s\n", gitHubURL))
	}
	if portfolioURL != "" {
		profile.WriteString(fmt.Sprintf("  Portfolio: %s\n", portfolioURL))
	}

	var customLinks []struct {
		Label string `json:"label"`
		URL   string `json:"url"`
	}
	if len(customLinksJSON) > 0 {
		_ = json.Unmarshal(customLinksJSON, &customLinks)
		for _, customLinkItem := range customLinks {
			trimmedURL := strings.TrimSpace(customLinkItem.URL)
			if trimmedURL != "" {
				label := strings.TrimSpace(customLinkItem.Label)
				if label == "" {
					label = "Link"
				}
				profile.WriteString(fmt.Sprintf("  %s: %s\n", label, trimmedURL))
			}
		}
	}
	profile.WriteString("\n")

	type parsedSummaryRecord struct {
		BioSummary string `json:"bio_summary"`
	}
	var parsedSummary parsedSummaryRecord
	if parsedExperienceJSON != "" && parsedExperienceJSON != "[]" {
		_ = json.Unmarshal([]byte(parsedExperienceJSON), &parsedSummary)
	}

	effectiveBio := bioExperienceText
	if effectiveBio == "" {
		effectiveBio = parsedSummary.BioSummary
	}
	if effectiveBio != "" {
		profile.WriteString("PROFESSIONAL SUMMARY\n")
		profile.WriteString(effectiveBio)
		profile.WriteString("\n\n")
	}

	var rawSkills []string
	if len(skillsJSON) > 0 {
		_ = json.Unmarshal(skillsJSON, &rawSkills)
	}
	if len(rawSkills) > 0 {
		profile.WriteString("TECHNICAL SKILLS\n")
		profile.WriteString(strings.Join(rawSkills, ", "))
		profile.WriteString("\n\n")
	}

	type experienceRecord struct {
		Company    string   `json:"company"`
		Role       string   `json:"role"`
		Duration   string   `json:"duration"`
		Highlights string   `json:"highlights"`
		TechStack  []string `json:"tech_stack"`
	}
	var rawExperiences []experienceRecord
	if len(experiencesJSON) > 0 {
		_ = json.Unmarshal(experiencesJSON, &rawExperiences)
	}
	if len(rawExperiences) > 0 {
		profile.WriteString("WORK EXPERIENCE\n")
		for _, experienceItem := range rawExperiences {
			durationText := ""
			if experienceItem.Duration != "" {
				durationText = fmt.Sprintf(" (%s)", experienceItem.Duration)
			}
			profile.WriteString(fmt.Sprintf("  %s at %s%s\n", experienceItem.Role, experienceItem.Company, durationText))
			if len(experienceItem.TechStack) > 0 {
				profile.WriteString(fmt.Sprintf("    Technologies Used: %s\n", strings.Join(experienceItem.TechStack, ", ")))
			}
			if experienceItem.Highlights != "" {
				profile.WriteString(fmt.Sprintf("    %s\n", experienceItem.Highlights))
			}
		}
		profile.WriteString("\n")
	}

	type educationRecord struct {
		Institution string `json:"institution"`
		Degree      string `json:"degree"`
		Year        string `json:"year"`
		Grade       string `json:"grade"`
	}
	var rawEducation []educationRecord
	if len(educationJSON) > 0 {
		_ = json.Unmarshal(educationJSON, &rawEducation)
	}
	if len(rawEducation) > 0 {
		profile.WriteString("EDUCATION\n")
		for _, educationItem := range rawEducation {
			profile.WriteString(fmt.Sprintf("  %s — %s", educationItem.Degree, educationItem.Institution))
			if educationItem.Year != "" {
				profile.WriteString(fmt.Sprintf(" (%s)", educationItem.Year))
			}
			if educationItem.Grade != "" {
				profile.WriteString(fmt.Sprintf(" [%s]", educationItem.Grade))
			}
			profile.WriteString("\n")
		}
		profile.WriteString("\n")
	}

	type projectRecord struct {
		Title         string   `json:"title"`
		TechStack     []string `json:"tech_stack"`
		Description   string   `json:"description"`
		Link          string   `json:"link"`
		GithubURL     string   `json:"github_url"`
		DeploymentURL string   `json:"deployment_url"`
		Duration      string   `json:"duration"`
	}
	var rawProjects []projectRecord
	if len(projectsJSON) > 0 {
		_ = json.Unmarshal(projectsJSON, &rawProjects)
	}
	if len(rawProjects) > 0 {
		profile.WriteString("PROJECTS\n")
		for _, projectItem := range rawProjects {
			durationText := ""
			if projectItem.Duration != "" {
				durationText = fmt.Sprintf(" (%s)", projectItem.Duration)
			}
			profile.WriteString(fmt.Sprintf("  %s%s", projectItem.Title, durationText))
			if len(projectItem.TechStack) > 0 {
				profile.WriteString(fmt.Sprintf(" [%s]", strings.Join(projectItem.TechStack, ", ")))
			}
			profile.WriteString("\n")
			if projectItem.Description != "" {
				profile.WriteString(fmt.Sprintf("    %s\n", projectItem.Description))
			}
			if projectItem.GithubURL != "" {
				profile.WriteString(fmt.Sprintf("    GitHub: %s\n", projectItem.GithubURL))
			}
			if projectItem.DeploymentURL != "" {
				profile.WriteString(fmt.Sprintf("    Deployment: %s\n", projectItem.DeploymentURL))
			}
			if projectItem.Link != "" && projectItem.GithubURL == "" && projectItem.DeploymentURL == "" {
				profile.WriteString(fmt.Sprintf("    Link: %s\n", projectItem.Link))
			}
		}
		profile.WriteString("\n")
	}

	type achievementRecord struct {
		Title   string `json:"title"`
		Details string `json:"details"`
		Date    string `json:"date"`
		Link    string `json:"link"`
	}
	var rawAchievements []achievementRecord
	if len(achievementsJSON) > 0 {
		_ = json.Unmarshal(achievementsJSON, &rawAchievements)
	}
	if len(rawAchievements) > 0 {
		profile.WriteString("ACHIEVEMENTS\n")
		for _, achievementItem := range rawAchievements {
			dateText := ""
			if achievementItem.Date != "" {
				dateText = fmt.Sprintf(" (%s)", achievementItem.Date)
			}
			profile.WriteString(fmt.Sprintf("  %s%s", achievementItem.Title, dateText))
			if achievementItem.Details != "" {
				profile.WriteString(fmt.Sprintf(": %s", achievementItem.Details))
			}
			if achievementItem.Link != "" {
				profile.WriteString(fmt.Sprintf(" (Link: %s)", achievementItem.Link))
			}
			profile.WriteString("\n")
		}
		profile.WriteString("\n")
	}

	type certificationRecord struct {
		Name   string `json:"name"`
		Issuer string `json:"issuer"`
		Date   string `json:"date"`
		Link   string `json:"link"`
	}
	var rawCertifications []certificationRecord
	if len(certificationsJSON) > 0 {
		_ = json.Unmarshal(certificationsJSON, &rawCertifications)
	}
	if len(rawCertifications) > 0 {
		profile.WriteString("CERTIFICATIONS\n")
		for _, certItem := range rawCertifications {
			dateText := ""
			if certItem.Date != "" {
				dateText = fmt.Sprintf(" (%s)", certItem.Date)
			}
			profile.WriteString(fmt.Sprintf("  %s", certItem.Name))
			if certItem.Issuer != "" {
				profile.WriteString(fmt.Sprintf(" — %s", certItem.Issuer))
			}
			profile.WriteString(dateText)
			if certItem.Link != "" {
				profile.WriteString(fmt.Sprintf(" (Link: %s)", certItem.Link))
			}
			profile.WriteString("\n")
		}
		profile.WriteString("\n")
	}

	type researchPatentRecord struct {
		Title                     string `json:"title"`
		Authors                   string `json:"authors"`
		PublicationOrPatentNumber string `json:"publication_or_patent_number"`
		Date                      string `json:"date"`
		Link                      string `json:"link"`
		Description               string `json:"description"`
	}
	var rawResearchPatents []researchPatentRecord
	if len(researchPatentsJSON) > 0 {
		_ = json.Unmarshal(researchPatentsJSON, &rawResearchPatents)
	}
	if len(rawResearchPatents) > 0 {
		profile.WriteString("RESEARCH & PATENTS\n")
		for _, rp := range rawResearchPatents {
			var metaParts []string
			if rp.Authors != "" {
				metaParts = append(metaParts, rp.Authors)
			}
			if rp.PublicationOrPatentNumber != "" {
				metaParts = append(metaParts, rp.PublicationOrPatentNumber)
			}
			if rp.Date != "" {
				metaParts = append(metaParts, rp.Date)
			}
			metaText := ""
			if len(metaParts) > 0 {
				metaText = fmt.Sprintf(" (%s)", strings.Join(metaParts, ", "))
			}
			profile.WriteString(fmt.Sprintf("  %s%s\n", rp.Title, metaText))
			if rp.Description != "" {
				profile.WriteString(fmt.Sprintf("    %s\n", rp.Description))
			}
			if rp.Link != "" {
				profile.WriteString(fmt.Sprintf("    Link: %s\n", rp.Link))
			}
		}
		profile.WriteString("\n")
	}

	type openSourceRecord struct {
		ProjectName      string   `json:"project_name"`
		ContributionRole string   `json:"contribution_role"`
		TechStack        []string `json:"tech_stack"`
		Link             string   `json:"link"`
		Duration         string   `json:"duration"`
		Description      string   `json:"description"`
	}
	var rawOpenSource []openSourceRecord
	if len(openSourceJSON) > 0 {
		_ = json.Unmarshal(openSourceJSON, &rawOpenSource)
	}
	if len(rawOpenSource) > 0 {
		profile.WriteString("OPEN SOURCE CONTRIBUTIONS\n")
		for _, osItem := range rawOpenSource {
			roleText := ""
			if osItem.ContributionRole != "" {
				roleText = fmt.Sprintf(" [%s]", osItem.ContributionRole)
			}
			durationText := ""
			if osItem.Duration != "" {
				durationText = fmt.Sprintf(" (%s)", osItem.Duration)
			}
			techText := ""
			if len(osItem.TechStack) > 0 {
				techText = fmt.Sprintf(" [%s]", strings.Join(osItem.TechStack, ", "))
			}
			profile.WriteString(fmt.Sprintf("  %s%s%s%s\n", osItem.ProjectName, roleText, durationText, techText))
			if osItem.Description != "" {
				profile.WriteString(fmt.Sprintf("    %s\n", osItem.Description))
			}
			if osItem.Link != "" {
				profile.WriteString(fmt.Sprintf("    Link: %s\n", osItem.Link))
			}
		}
		profile.WriteString("\n")
	}

	if masterCVText != "" && masterCVText != bioExperienceText {
		profile.WriteString("MASTER CV / FULL WORK EXPERIENCE TEXT\n")
		profile.WriteString(masterCVText)
		profile.WriteString("\n\n")
	}

	if latexCV != "" && len(rawExperiences) == 0 && len(rawProjects) == 0 {
		profile.WriteString("RAW LATEX CV SOURCE\n")
		profile.WriteString(latexCV)
		profile.WriteString("\n\n")
	}

	var targetLocations []string
	if len(targetLocationsJSON) > 0 {
		_ = json.Unmarshal(targetLocationsJSON, &targetLocations)
	}
	var targetIndustries []string
	if len(targetIndustriesJSON) > 0 {
		_ = json.Unmarshal(targetIndustriesJSON, &targetIndustries)
	}
	if len(targetLocations) > 0 || len(targetIndustries) > 0 {
		profile.WriteString("CANDIDATE JOB TARGETING PREFERENCES\n")
		if len(targetLocations) > 0 {
			profile.WriteString(fmt.Sprintf("  Preferred Locations: %s\n", strings.Join(targetLocations, ", ")))
		}
		if len(targetIndustries) > 0 {
			profile.WriteString(fmt.Sprintf("  Target Industries: %s\n", strings.Join(targetIndustries, ", ")))
		}
		profile.WriteString("\n")
	}

	result := profile.String()
	if strings.TrimSpace(result) == "" {
		return "Experienced software engineer with strong backend and cloud infrastructure skills."
	}
	return result
}

func (handler *TailorHandler) fetchUserTargetPages(ctx *gin.Context, userID interface{}) (int, int) {
	var targetResumePages, targetCoverLetterPages int
	queryError := handler.DB.QueryRow(
		ctx.Request.Context(),
		`SELECT COALESCE(target_resume_pages, 1), COALESCE(target_cover_letter_pages, 1) FROM user_preferences WHERE user_id = $1`,
		userID,
	).Scan(&targetResumePages, &targetCoverLetterPages)
	if queryError != nil {
		return 1, 1
	}
	if targetResumePages <= 0 {
		targetResumePages = 1
	}
	if targetCoverLetterPages <= 0 {
		targetCoverLetterPages = 1
	}
	return targetResumePages, targetCoverLetterPages
}

func (handler *TailorHandler) buildPDFWebURL(credentials *services.UserOverleafCredentials) string {
	projectName := credentials.ProjectName
	if projectName == "" {
		projectName = "job_applications"
	}
	return fmt.Sprintf("%s/?project=%s", strings.TrimRight(credentials.DeploymentURL, "/"), projectName)
}

// TailorResume generates a tailored resume using the job context and user bio via Gemini,
// compiles it in the user's open-overleaf instance, saves a reference to resume_versions, and returns
// the compiled PDF as base64 along with the open-overleaf IDE URL for human review.
func (handler *TailorHandler) TailorResume(ginContext *gin.Context) {
	var payload TailorRequestPayload
	if bindError := ginContext.ShouldBindJSON(&payload); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request payload: " + bindError.Error()})
		return
	}

	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	jobRecord, jobError := handler.fetchJobTailoringRecord(ginContext, payload.JobID)
	if jobError != nil {
		ginContext.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	var existingResumeCount int
	existingResumeError := handler.DB.QueryRow(
		ginContext.Request.Context(),
		`SELECT COUNT(1) FROM resume_versions WHERE user_id = $1 AND job_id = $2 AND status != 'failed'`,
		userID, payload.JobID,
	).Scan(&existingResumeCount)
	if existingResumeError == nil && existingResumeCount > 0 {
		ginContext.JSON(http.StatusConflict, gin.H{
			"error":            "Resume has already been tailored for this job application.",
			"already_tailored": true,
		})
		return
	}

	userBio := handler.fetchUserBio(ginContext, userIDValue)

	mcpClient, credentials, mcpError := services.LoadUserMCPClient(
		ginContext.Request.Context(),
		handler.DB,
		userID,
		handler.AESKey,
		handler.MCPSecret,
	)
	if mcpError != nil {
		ginContext.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":        "Open-Overleaf is not configured. Please set your Open-Overleaf Server URL in Preferences.",
			"unconfigured": true,
		})
		return
	}

	targetPages := payload.TargetPages
	if targetPages <= 0 {
		targetPages = payload.TargetResumePages
	}
	if targetPages <= 0 {
		prefResumePages, _ := handler.fetchUserTargetPages(ginContext, userIDValue)
		targetPages = prefResumePages
	}

	projectName := credentials.ProjectName
	if projectName == "" {
		projectName = "job_applications"
	}

	resumeTemplatePath := strings.TrimSpace(payload.ResumeTemplatePath)
	if resumeTemplatePath == "" && credentials != nil {
		resumeTemplatePath = credentials.ResumeTemplatePath
	}
	if resumeTemplatePath == "" {
		resumeTemplatePath = "templates/resume.tex"
	}

	folderPath := services.BuildJobFolderPath(jobRecord.Company, jobRecord.Title)
	jobContext := services.JobTailoringContext{
		Title:     jobRecord.Title,
		Company:   jobRecord.Company,
		Seniority: jobRecord.Seniority,
		TechStack: jobRecord.TechStack,
		RawDesc:   jobRecord.RawDesc,
	}

	result, tailorError := handler.TailorService.TailorResumeToFolderWithTemplate(
		ginContext.Request.Context(),
		mcpClient,
		userBio,
		jobContext,
		folderPath,
		projectName,
		targetPages,
		resumeTemplatePath,
	)
	if tailorError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": tailorError.Error()})
		return
	}

	result.PDFWebURL = handler.buildPDFWebURL(credentials)

	versionLabel := fmt.Sprintf("%s — %s (%s)", jobRecord.Company, jobRecord.Title, time.Now().UTC().Format("2006-01-02"))
	var savedVersionID string
	insertError := handler.DB.QueryRow(
		ginContext.Request.Context(),
		`INSERT INTO resume_versions (user_id, job_id, label, overleaf_project_name, overleaf_folder_path, pdf_url, page_count)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id`,
		userID, payload.JobID, versionLabel, projectName, folderPath, result.PDFWebURL, result.CompileResult.PageCount,
	).Scan(&savedVersionID)

	if insertError != nil {
		savedVersionID = ""
	}

	pdfBase64 := ""
	if result.PDFResult != nil {
		pdfBase64 = result.PDFResult.Base64Data
	}

	ginContext.JSON(http.StatusOK, gin.H{
		"message":        "Resume tailored and compiled successfully",
		"version_id":     savedVersionID,
		"folder_path":    result.FolderPath,
		"file_path":      result.FilePath,
		"pdf_web_url":    result.PDFWebURL,
		"compile_result": result.CompileResult,
		"pdf_base64":     pdfBase64,
		"page_count":     result.CompileResult.PageCount,
	})
}

// GenerateCoverLetter generates a personalized cover letter using the job context and user bio via Gemini,
// compiles it in the user's open-overleaf instance, saves a reference to cover_letter_versions,
// and returns the compiled PDF as base64 along with the open-overleaf IDE URL.
func (handler *TailorHandler) GenerateCoverLetter(ginContext *gin.Context) {
	var payload TailorRequestPayload
	if bindError := ginContext.ShouldBindJSON(&payload); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request payload: " + bindError.Error()})
		return
	}

	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	jobRecord, jobError := handler.fetchJobTailoringRecord(ginContext, payload.JobID)
	if jobError != nil {
		ginContext.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	var existingCoverLetterCount int
	existingCoverError := handler.DB.QueryRow(
		ginContext.Request.Context(),
		`SELECT COUNT(1) FROM cover_letter_versions WHERE user_id = $1 AND job_id = $2 AND status != 'failed'`,
		userID, payload.JobID,
	).Scan(&existingCoverLetterCount)
	if existingCoverError == nil && existingCoverLetterCount > 0 {
		ginContext.JSON(http.StatusConflict, gin.H{
			"error":            "Cover letter has already been generated for this job application.",
			"already_tailored": true,
		})
		return
	}

	userBio := handler.fetchUserBio(ginContext, userIDValue)

	mcpClient, credentials, mcpError := services.LoadUserMCPClient(
		ginContext.Request.Context(),
		handler.DB,
		userID,
		handler.AESKey,
		handler.MCPSecret,
	)
	if mcpError != nil {
		ginContext.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":        "Open-Overleaf is not configured. Please set your Open-Overleaf Server URL in Preferences.",
			"unconfigured": true,
		})
		return
	}

	targetPages := payload.TargetPages
	if targetPages <= 0 {
		targetPages = payload.TargetCoverLetterPages
	}
	if targetPages <= 0 {
		_, prefCoverPages := handler.fetchUserTargetPages(ginContext, userIDValue)
		targetPages = prefCoverPages
	}

	projectName := credentials.ProjectName
	if projectName == "" {
		projectName = "job_applications"
	}

	coverLetterTemplatePath := strings.TrimSpace(payload.CoverLetterTemplatePath)
	if coverLetterTemplatePath == "" && credentials != nil {
		coverLetterTemplatePath = credentials.CoverLetterTemplatePath
	}
	if coverLetterTemplatePath == "" {
		coverLetterTemplatePath = "templates/cover_letter.tex"
	}

	folderPath := services.BuildJobFolderPath(jobRecord.Company, jobRecord.Title)
	jobContext := services.JobTailoringContext{
		Title:     jobRecord.Title,
		Company:   jobRecord.Company,
		Seniority: jobRecord.Seniority,
		TechStack: jobRecord.TechStack,
		RawDesc:   jobRecord.RawDesc,
	}

	result, generateError := handler.TailorService.GenerateCoverLetterToFolderWithTemplate(
		ginContext.Request.Context(),
		mcpClient,
		userBio,
		jobContext,
		folderPath,
		projectName,
		targetPages,
		coverLetterTemplatePath,
	)
	if generateError != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": generateError.Error()})
		return
	}

	result.PDFWebURL = handler.buildPDFWebURL(credentials)

	versionLabel := fmt.Sprintf("%s — %s (Cover Letter %s)", jobRecord.Company, jobRecord.Title, time.Now().UTC().Format("2006-01-02"))
	var savedCoverLetterID string
	insertError := handler.DB.QueryRow(
		ginContext.Request.Context(),
		`INSERT INTO cover_letter_versions (user_id, job_id, label, overleaf_project_name, overleaf_folder_path, pdf_url, page_count)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id`,
		userID, payload.JobID, versionLabel, projectName, folderPath, result.PDFWebURL, result.CompileResult.PageCount,
	).Scan(&savedCoverLetterID)

	if insertError != nil {
		savedCoverLetterID = ""
	}

	pdfBase64 := ""
	if result.PDFResult != nil {
		pdfBase64 = result.PDFResult.Base64Data
	}

	ginContext.JSON(http.StatusOK, gin.H{
		"message":         "Cover letter generated and compiled successfully",
		"cover_letter_id": savedCoverLetterID,
		"folder_path":     result.FolderPath,
		"file_path":       result.FilePath,
		"pdf_web_url":     result.PDFWebURL,
		"compile_result":  result.CompileResult,
		"pdf_base64":      pdfBase64,
		"page_count":      result.CompileResult.PageCount,
	})
}

/*
TailorApplicationAsync starts a non-blocking background job to tailor both Resume and Cover Letter for a job,
saving the compiled versions to open-overleaf and PostgreSQL and creating a user notification upon completion.
*/
func (handler *TailorHandler) TailorApplicationAsync(ginContext *gin.Context) {
	var payload TailorRequestPayload
	if bindError := ginContext.ShouldBindJSON(&payload); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request payload: " + bindError.Error()})
		return
	}

	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	if handler.DB == nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Database unavailable"})
		return
	}

	jobRecord, jobError := handler.fetchJobTailoringRecord(ginContext, payload.JobID)
	if jobError != nil {
		ginContext.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	var existingApplicationDocsCount int
	existingDocsError := handler.DB.QueryRow(
		ginContext.Request.Context(),
		`SELECT COUNT(1) FROM (
			SELECT id FROM resume_versions WHERE user_id = $1 AND job_id = $2 AND status != 'failed'
			UNION ALL
			SELECT id FROM cover_letter_versions WHERE user_id = $1 AND job_id = $2 AND status != 'failed'
		) existing_documents`,
		userID, payload.JobID,
	).Scan(&existingApplicationDocsCount)
	if existingDocsError == nil && existingApplicationDocsCount > 0 {
		ginContext.JSON(http.StatusConflict, gin.H{
			"error":            "Tailored documents have already been generated for this job application.",
			"already_tailored": true,
		})
		return
	}

	_, credentials, mcpError := services.LoadUserMCPClient(
		ginContext.Request.Context(),
		handler.DB,
		userID,
		handler.AESKey,
		handler.MCPSecret,
	)
	if mcpError != nil {
		ginContext.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":        "Open-Overleaf is not configured. Please set your Open-Overleaf Server URL in Preferences.",
			"unconfigured": true,
		})
		return
	}

	userBio := handler.fetchUserBio(ginContext, userIDValue)
	prefResumePages, prefCoverPages := handler.fetchUserTargetPages(ginContext, userIDValue)

	targetResumePages := payload.TargetResumePages
	if targetResumePages <= 0 {
		targetResumePages = payload.TargetPages
	}
	if targetResumePages <= 0 {
		targetResumePages = prefResumePages
	}

	targetCoverLetterPages := payload.TargetCoverLetterPages
	if targetCoverLetterPages <= 0 {
		targetCoverLetterPages = prefCoverPages
	}

	resumeTemplatePath := strings.TrimSpace(payload.ResumeTemplatePath)
	if resumeTemplatePath == "" && credentials != nil {
		resumeTemplatePath = credentials.ResumeTemplatePath
	}
	if resumeTemplatePath == "" {
		resumeTemplatePath = "templates/resume.tex"
	}

	coverLetterTemplatePath := strings.TrimSpace(payload.CoverLetterTemplatePath)
	if coverLetterTemplatePath == "" && credentials != nil {
		coverLetterTemplatePath = credentials.CoverLetterTemplatePath
	}
	if coverLetterTemplatePath == "" {
		coverLetterTemplatePath = "templates/cover_letter.tex"
	}

	folderPath := services.BuildJobFolderPath(jobRecord.Company, jobRecord.Title)
	resumeLabel := fmt.Sprintf("%s — %s (%s)", jobRecord.Company, jobRecord.Title, time.Now().UTC().Format("2006-01-02"))
	coverLabel := fmt.Sprintf("%s — %s (Cover Letter %s)", jobRecord.Company, jobRecord.Title, time.Now().UTC().Format("2006-01-02"))

	var resumeVersionID, coverVersionID string
	_ = handler.DB.QueryRow(
		ginContext.Request.Context(),
		`INSERT INTO resume_versions (user_id, job_id, label, overleaf_project_name, overleaf_folder_path, page_count, status)
		 VALUES ($1, $2, $3, 'job_applications', $4, $5, 'generating')
		 RETURNING id`,
		userID, payload.JobID, resumeLabel, folderPath, targetResumePages,
	).Scan(&resumeVersionID)

	_ = handler.DB.QueryRow(
		ginContext.Request.Context(),
		`INSERT INTO cover_letter_versions (user_id, job_id, label, overleaf_project_name, overleaf_folder_path, page_count, status)
		 VALUES ($1, $2, $3, 'job_applications', $4, $5, 'generating')
		 RETURNING id`,
		userID, payload.JobID, coverLabel, folderPath, targetCoverLetterPages,
	).Scan(&coverVersionID)

	go func(backgroundCtx context.Context, uID string, jID string, jRecord *jobTailoringRecord, bio string, resPages int, covPages int, resVerID string, covVerID string, targetFolder string, resTpl string, covTpl string) {
		log.Printf("[TailorAsync] Starting generation for %s at %s (userID: %s)...", jRecord.Title, jRecord.Company, uID)

		client, credentials, clientError := services.LoadUserMCPClient(
			backgroundCtx,
			handler.DB,
			uID,
			handler.AESKey,
			handler.MCPSecret,
		)
		if clientError != nil {
			log.Printf("[TailorAsync] Open-Overleaf client error for %s: %v", jRecord.Company, clientError)
			if resVerID != "" {
				_, _ = handler.DB.Exec(backgroundCtx, `UPDATE resume_versions SET status = 'failed', error_message = $1 WHERE id = $2`, clientError.Error(), resVerID)
			}
			if covVerID != "" {
				_, _ = handler.DB.Exec(backgroundCtx, `UPDATE cover_letter_versions SET status = 'failed', error_message = $1 WHERE id = $2`, clientError.Error(), covVerID)
			}
			failTitle := fmt.Sprintf("Tailoring Failed: %s", jRecord.Company)
			failMessage := fmt.Sprintf("Failed connecting to Open-Overleaf for %s: %s", jRecord.Title, clientError.Error())
			var failNotificationID string
			_ = handler.DB.QueryRow(backgroundCtx, `INSERT INTO notifications (user_id, job_id, title, message, is_read) VALUES ($1, $2, $3, $4, false) RETURNING id`, uID, jID, failTitle, failMessage).Scan(&failNotificationID)
			handler.sendTailorFCMNotification(backgroundCtx, uID, jID, failNotificationID, failTitle, failMessage)
			return
		}

		projectName := credentials.ProjectName
		if projectName == "" {
			projectName = "job_applications"
		}
		jobContext := services.JobTailoringContext{
			Title:     jRecord.Title,
			Company:   jRecord.Company,
			Seniority: jRecord.Seniority,
			TechStack: jRecord.TechStack,
			RawDesc:   jRecord.RawDesc,
		}

		resumeResult, resumeError := handler.TailorService.TailorResumeToFolderWithTemplate(
			backgroundCtx,
			client,
			bio,
			jobContext,
			targetFolder,
			projectName,
			resPages,
			resTpl,
		)
		if resumeError != nil {
			log.Printf("[TailorAsync] Resume generation error for %s: %v", jRecord.Company, resumeError)
			if resVerID != "" {
				_, _ = handler.DB.Exec(backgroundCtx, `UPDATE resume_versions SET status = 'failed', error_message = $1 WHERE id = $2`, resumeError.Error(), resVerID)
			}
			failTitle := fmt.Sprintf("Tailoring Failed: %s", jRecord.Company)
			failMessage := fmt.Sprintf("Failed generating resume for %s: %s", jRecord.Title, resumeError.Error())
			var failNotificationID string
			_ = handler.DB.QueryRow(backgroundCtx, `INSERT INTO notifications (user_id, job_id, title, message, is_read) VALUES ($1, $2, $3, $4, false) RETURNING id`, uID, jID, failTitle, failMessage).Scan(&failNotificationID)
			handler.sendTailorFCMNotification(backgroundCtx, uID, jID, failNotificationID, failTitle, failMessage)
			return
		}

		resumeWebURL := handler.buildPDFWebURL(credentials)
		if resVerID != "" {
			_, _ = handler.DB.Exec(
				backgroundCtx,
				`UPDATE resume_versions
				 SET status = 'ready', overleaf_project_name = $1, pdf_url = $2, page_count = $3
				 WHERE id = $4`,
				projectName, resumeWebURL, resumeResult.CompileResult.PageCount, resVerID,
			)
		}

		coverResult, coverError := handler.TailorService.GenerateCoverLetterToFolderWithTemplate(
			backgroundCtx,
			client,
			bio,
			jobContext,
			targetFolder,
			projectName,
			covPages,
			covTpl,
		)
		if coverError != nil {
			log.Printf("[TailorAsync] Cover letter generation error for %s: %v", jRecord.Company, coverError)
			if covVerID != "" {
				_, _ = handler.DB.Exec(backgroundCtx, `UPDATE cover_letter_versions SET status = 'failed', error_message = $1 WHERE id = $2`, coverError.Error(), covVerID)
			}
			failTitle := fmt.Sprintf("Cover Letter Failed: %s", jRecord.Company)
			failMessage := fmt.Sprintf("Resume succeeded but cover letter failed for %s: %s", jRecord.Title, coverError.Error())
			var failNotificationID string
			_ = handler.DB.QueryRow(backgroundCtx, `INSERT INTO notifications (user_id, job_id, title, message, is_read) VALUES ($1, $2, $3, $4, false) RETURNING id`, uID, jID, failTitle, failMessage).Scan(&failNotificationID)
			handler.sendTailorFCMNotification(backgroundCtx, uID, jID, failNotificationID, failTitle, failMessage)
			return
		}

		if covVerID != "" {
			_, _ = handler.DB.Exec(
				backgroundCtx,
				`UPDATE cover_letter_versions
				 SET status = 'ready', overleaf_project_name = $1, pdf_url = $2, page_count = $3
				 WHERE id = $4`,
				projectName, resumeWebURL, coverResult.CompileResult.PageCount, covVerID,
			)
		}

		log.Printf("[TailorAsync] Tailoring completed successfully for %s at %s (resume=%dp, cover=%dp)", jRecord.Title, jRecord.Company, resumeResult.CompileResult.PageCount, coverResult.CompileResult.PageCount)

		successTitle := fmt.Sprintf("Application Ready: %s", jRecord.Company)
		successMessage := fmt.Sprintf("Your tailored resume (%d p) and cover letter (%d p) for %s at %s are ready in Open-Overleaf.", resumeResult.CompileResult.PageCount, coverResult.CompileResult.PageCount, jRecord.Title, jRecord.Company)
		var successNotificationID string
		_ = handler.DB.QueryRow(
			backgroundCtx,
			`INSERT INTO notifications (user_id, job_id, title, message, is_read) VALUES ($1, $2, $3, $4, false) RETURNING id`,
			uID, jID, successTitle, successMessage,
		).Scan(&successNotificationID)
		handler.sendTailorFCMNotification(backgroundCtx, uID, jID, successNotificationID, successTitle, successMessage)
	}(context.Background(), userID, payload.JobID, jobRecord, userBio, targetResumePages, targetCoverLetterPages, resumeVersionID, coverVersionID, folderPath, resumeTemplatePath, coverLetterTemplatePath)

	ginContext.JSON(http.StatusAccepted, gin.H{
		"status":                    "processing",
		"message":                   "Application tailoring started in background. Resume and cover letter are being generated.",
		"job_id":                    payload.JobID,
		"target_resume_pages":       targetResumePages,
		"target_cover_letter_pages": targetCoverLetterPages,
		"resume_version_id":         resumeVersionID,
		"cover_letter_version_id":   coverVersionID,
	})
}

/*
ListTemplates retrieves available LaTeX template files from the user's Open-Overleaf instance.
*/
func (handler *TailorHandler) ListTemplates(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	mcpClient, credentials, mcpError := services.LoadUserMCPClient(
		ginContext.Request.Context(),
		handler.DB,
		userID,
		handler.AESKey,
		handler.MCPSecret,
	)
	if mcpError != nil {
		ginContext.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":        "Open-Overleaf is not configured. Please set your Open-Overleaf Server URL in Preferences.",
			"unconfigured": true,
		})
		return
	}

	projectName := credentials.ProjectName
	if projectName == "" {
		projectName = "job_applications"
	}

	_ = services.EnsureDefaultTemplatesExist(ginContext.Request.Context(), mcpClient, projectName)

	filesList, listError := mcpClient.ListFiles(ginContext.Request.Context(), projectName, "templates")
	if listError != nil {
		ginContext.JSON(http.StatusOK, gin.H{
			"project_name":                 projectName,
			"active_resume_template":       credentials.ResumeTemplatePath,
			"active_cover_letter_template": credentials.CoverLetterTemplatePath,
			"templates":                    []interface{}{},
		})
		return
	}

	var templateEntries []map[string]interface{}
	for _, fileEntry := range filesList {
		if fileEntry.IsDirectory {
			continue
		}
		if strings.HasSuffix(strings.ToLower(fileEntry.Name), ".tex") {
			templateEntries = append(templateEntries, map[string]interface{}{
				"name":      fileEntry.Name,
				"path":      fileEntry.Path,
				"sizeBytes": fileEntry.SizeBytes,
			})
		}
	}

	ginContext.JSON(http.StatusOK, gin.H{
		"project_name":                 projectName,
		"active_resume_template":       credentials.ResumeTemplatePath,
		"active_cover_letter_template": credentials.CoverLetterTemplatePath,
		"templates":                    templateEntries,
	})
}

/*
SeedDefaultTemplates re-seeds the default industry-standard resume and cover letter templates in Open-Overleaf.
*/
func (handler *TailorHandler) SeedDefaultTemplates(ginContext *gin.Context) {
	userIDValue, exists := ginContext.Get("user_id")
	if !exists {
		ginContext.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userID := fmt.Sprintf("%v", userIDValue)

	mcpClient, credentials, mcpError := services.LoadUserMCPClient(
		ginContext.Request.Context(),
		handler.DB,
		userID,
		handler.AESKey,
		handler.MCPSecret,
	)
	if mcpError != nil {
		ginContext.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":        "Open-Overleaf is not configured. Please set your Open-Overleaf Server URL in Preferences.",
			"unconfigured": true,
		})
		return
	}

	projectName := credentials.ProjectName
	if projectName == "" {
		projectName = "job_applications"
	}

	resumeErr := mcpClient.WriteProjectFile(ginContext.Request.Context(), projectName, "templates/resume.tex", services.GetDefaultResumeTemplate())
	if resumeErr != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed seeding resume template: " + resumeErr.Error()})
		return
	}

	coverErr := mcpClient.WriteProjectFile(ginContext.Request.Context(), projectName, "templates/cover_letter.tex", services.GetDefaultCoverLetterTemplate())
	if coverErr != nil {
		ginContext.JSON(http.StatusInternalServerError, gin.H{"error": "Failed seeding cover letter template: " + coverErr.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, gin.H{
		"message": "Default resume and cover letter templates successfully initialized in Open-Overleaf.",
	})
}

func (handler *TailorHandler) sendTailorFCMNotification(ctx context.Context, userID string, jobID string, notificationID string, title string, body string) {
	if handler.FCMService == nil || handler.DB == nil {
		return
	}
	var fcmToken string
	queryError := handler.DB.QueryRow(ctx, `SELECT COALESCE(fcm_token, '') FROM users WHERE id = $1`, userID).Scan(&fcmToken)
	if queryError == nil && fcmToken != "" {
		fcmData := map[string]string{
			"job_id": jobID,
			"type":   "tailor_completed",
		}
		if notificationID != "" {
			fcmData["notification_id"] = notificationID
		}
		go func(pushData map[string]string) {
			pushError := handler.FCMService.SendPushNotification(
				context.Background(),
				fcmToken,
				title,
				body,
				pushData,
			)
			if pushError != nil {
				log.Printf("[FCM] Tailoring push delivery failed for user %s: %v", userID, pushError)
			}
		}(fcmData)
	}
}
