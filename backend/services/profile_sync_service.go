package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

/*
ProfileCustomLinkItem represents an arbitrary external portfolio, blog, or project hyperlink.
*/
type ProfileCustomLinkItem struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

/*
ProfileExperienceItem represents a past or current professional employment position.
*/
type ProfileExperienceItem struct {
	Company    string   `json:"company"`
	Role       string   `json:"role"`
	Duration   string   `json:"duration"`
	Highlights string   `json:"highlights"`
	TechStack  []string `json:"tech_stack"`
}

/*
ProfileProjectItem represents a technical software application, tool, or engineering project.
*/
type ProfileProjectItem struct {
	Title         string   `json:"title"`
	TechStack     []string `json:"tech_stack"`
	Description   string   `json:"description"`
	Link          string   `json:"link"`
	GithubURL     string   `json:"github_url"`
	DeploymentURL string   `json:"deployment_url"`
	Duration      string   `json:"duration"`
}

/*
ProfileAchievementItem represents an award, competitive accomplishment, or honor.
*/
type ProfileAchievementItem struct {
	Title   string `json:"title"`
	Details string `json:"details"`
	Date    string `json:"date"`
	Link    string `json:"link"`
}

/*
ProfileCertificationItem represents an industry credential or verified license.
*/
type ProfileCertificationItem struct {
	Name   string `json:"name"`
	Issuer string `json:"issuer"`
	Date   string `json:"date"`
	Link   string `json:"link"`
}

/*
ProfileEducationItem represents an academic degree or coursework program.
*/
type ProfileEducationItem struct {
	Institution string `json:"institution"`
	Degree      string `json:"degree"`
	Year        string `json:"year"`
	Grade       string `json:"grade"`
}

/*
ProfileResearchPatentItem represents a research publication, conference paper, or granted patent.
*/
type ProfileResearchPatentItem struct {
	Title                     string `json:"title"`
	Authors                   string `json:"authors"`
	PublicationOrPatentNumber string `json:"publication_or_patent_number"`
	Date                      string `json:"date"`
	Link                      string `json:"link"`
	Description               string `json:"description"`
}

/*
ProfileOpenSourceItem represents an open-source software project or community repository contribution.
*/
type ProfileOpenSourceItem struct {
	ProjectName      string   `json:"project_name"`
	ContributionRole string   `json:"contribution_role"`
	TechStack        []string `json:"tech_stack"`
	Link             string   `json:"link"`
	Duration         string   `json:"duration"`
	Description      string   `json:"description"`
}

/*
CandidateProfileSyncPayload encapsulates candidate biographical information, contact links,
and structured resume sections for Open-Overleaf synchronization.
*/
type CandidateProfileSyncPayload struct {
	FullName                 string                      `json:"name"`
	ProfessionalHeadline     string                      `json:"professional_headline"`
	Email                    string                      `json:"email"`
	Phone                    string                      `json:"phone"`
	Location                 string                      `json:"location"`
	Country                  string                      `json:"country"`
	LinkedInURL              string                      `json:"linkedin_url"`
	GithubURL                string                      `json:"github_url"`
	PortfolioURL             string                      `json:"portfolio_url"`
	CustomLinks              []ProfileCustomLinkItem     `json:"custom_links"`
	BioSummary               string                      `json:"bio_summary"`
	Skills                   []string                    `json:"skills"`
	Experiences              []ProfileExperienceItem     `json:"experiences"`
	Projects                 []ProfileProjectItem        `json:"projects"`
	Education                []ProfileEducationItem      `json:"education"`
	Achievements             []ProfileAchievementItem    `json:"achievements"`
	Certifications           []ProfileCertificationItem  `json:"certifications"`
	ResearchPatents          []ProfileResearchPatentItem `json:"research_patents"`
	OpenSourceContributions  []ProfileOpenSourceItem     `json:"open_source_contributions"`
	CustomFormAnswers        map[string]any              `json:"custom_form_answers"`
	SyncedAt                 string                      `json:"synced_at"`
	LastSyncedAt             string                      `json:"last_synced_at"`
	SyncedBy                 string                      `json:"synced_by"`
}

/*
BidirectionalSyncResult summarizes the outcome, direction, synced files, and hashes of a 2-way Overleaf sync.
*/
type BidirectionalSyncResult struct {
	Direction        string   `json:"direction"`
	Files            []string `json:"files"`
	ProfileUpdated   bool     `json:"profile_updated"`
	QuickFillUpdated bool     `json:"quick_fill_updated"`
	LastSyncedAt     string   `json:"last_synced_at"`
	ProfileHash      string   `json:"profile_hash"`
	QuickFillHash    string   `json:"quick_fill_hash"`
}

/*
ProfileSyncService handles formatting and syncing candidate profiles to Open-Overleaf projects.
*/
type ProfileSyncService struct {
	DatabasePool *pgxpool.Pool
	AESKey       []byte
	MCPSecret    string
}

/*
NewProfileSyncService creates an initialized ProfileSyncService instance.
*/
func NewProfileSyncService(databasePool *pgxpool.Pool, aesKey []byte, mcpSecret string) *ProfileSyncService {
	return &ProfileSyncService{
		DatabasePool: databasePool,
		AESKey:       aesKey,
		MCPSecret:    mcpSecret,
	}
}

/*
MergeProjectTechIntoSkills combines project technologies into candidate skills avoiding duplicates.
*/
func MergeProjectTechIntoSkills(existingSkills []string, projects []ProfileProjectItem) []string {
	skillSet := make(map[string]struct{})
	for _, skill := range existingSkills {
		normalizedSkill := strings.ToLower(strings.TrimSpace(skill))
		if normalizedSkill != "" {
			skillSet[normalizedSkill] = struct{}{}
		}
	}
	mergedSkills := append([]string{}, existingSkills...)
	for _, project := range projects {
		for _, tech := range project.TechStack {
			trimmedTech := strings.TrimSpace(tech)
			normalizedTech := strings.ToLower(trimmedTech)
			if normalizedTech != "" {
				if _, exists := skillSet[normalizedTech]; !exists {
					skillSet[normalizedTech] = struct{}{}
					mergedSkills = append(mergedSkills, trimmedTech)
				}
			}
		}
	}
	return mergedSkills
}

/*
EscapeLaTeXText escapes reserved LaTeX formatting characters within arbitrary strings.
*/
func EscapeLaTeXText(rawText string) string {
	replacer := strings.NewReplacer(
		"\\", `\textbackslash{}`,
		"&", `\&`,
		"%", `\%`,
		"$", `\$`,
		"#", `\#`,
		"_", `\_`,
		"{", `\{`,
		"}", `\}`,
		"~", `\textasciitilde{}`,
		"^", `\textasciicircum{}`,
	)
	return replacer.Replace(rawText)
}

/*
FormatProfileJSON serializes the candidate profile payload into formatted JSON bytes.
*/
func FormatProfileJSON(candidateProfile CandidateProfileSyncPayload) ([]byte, error) {
	if candidateProfile.SyncedAt == "" {
		candidateProfile.SyncedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if candidateProfile.LastSyncedAt == "" {
		candidateProfile.LastSyncedAt = candidateProfile.SyncedAt
	}
	if candidateProfile.SyncedBy == "" {
		candidateProfile.SyncedBy = "Job-cruiser"
	}
	if candidateProfile.CustomFormAnswers == nil {
		candidateProfile.CustomFormAnswers = map[string]any{}
	}
	return json.MarshalIndent(candidateProfile, "", "  ")
}

/*
FormatQuickFillJSON serializes the user's Quick Fill custom form answers into formatted JSON bytes.
*/
func FormatQuickFillJSON(quickFill map[string]any) ([]byte, error) {
	if quickFill == nil {
		quickFill = map[string]any{}
	}
	return json.MarshalIndent(quickFill, "", "  ")
}

/*
ComputeProfileContentHash returns a deterministic SHA-256 hex digest of candidate profile fields excluding volatile sync metadata.
*/
func ComputeProfileContentHash(candidateProfile CandidateProfileSyncPayload) string {
	normalized := candidateProfile
	normalized.SyncedAt = ""
	normalized.LastSyncedAt = ""
	normalized.SyncedBy = ""
	if normalized.CustomLinks == nil {
		normalized.CustomLinks = []ProfileCustomLinkItem{}
	}
	if normalized.Skills == nil {
		normalized.Skills = []string{}
	}
	if normalized.Experiences == nil {
		normalized.Experiences = []ProfileExperienceItem{}
	}
	if normalized.Projects == nil {
		normalized.Projects = []ProfileProjectItem{}
	}
	if normalized.Education == nil {
		normalized.Education = []ProfileEducationItem{}
	}
	if normalized.Achievements == nil {
		normalized.Achievements = []ProfileAchievementItem{}
	}
	if normalized.Certifications == nil {
		normalized.Certifications = []ProfileCertificationItem{}
	}
	if normalized.ResearchPatents == nil {
		normalized.ResearchPatents = []ProfileResearchPatentItem{}
	}
	if normalized.OpenSourceContributions == nil {
		normalized.OpenSourceContributions = []ProfileOpenSourceItem{}
	}
	if normalized.CustomFormAnswers == nil {
		normalized.CustomFormAnswers = map[string]any{}
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

/*
ComputeQuickFillContentHash returns a deterministic SHA-256 hex digest of Quick Fill custom form answers.
*/
func ComputeQuickFillContentHash(quickFill map[string]any) string {
	if quickFill == nil {
		quickFill = map[string]any{}
	}
	encoded, err := json.Marshal(quickFill)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

/*
ResolveBidirectionalSyncDirection determines whether a sync should push, pull, or report in_sync using content hashes and timestamps.
*/
func ResolveBidirectionalSyncDirection(
	requestedDirection string,
	localHash string,
	remoteHash string,
	lastSyncedHash string,
	remoteExists bool,
	localUpdatedAt time.Time,
	remoteUpdatedAt time.Time,
) string {
	normalizedDirection := strings.ToLower(strings.TrimSpace(requestedDirection))
	switch normalizedDirection {
	case "push":
		return "push"
	case "pull":
		if !remoteExists {
			return "in_sync"
		}
		return "pull"
	}

	if !remoteExists {
		return "push"
	}

	if localHash != "" && localHash == remoteHash {
		return "in_sync"
	}

	if lastSyncedHash != "" {
		localChanged := localHash != lastSyncedHash
		remoteChanged := remoteHash != lastSyncedHash
		if !localChanged && !remoteChanged {
			return "in_sync"
		}
		if localChanged && !remoteChanged {
			return "push"
		}
		if !localChanged && remoteChanged {
			return "pull"
		}
	}

	if !remoteUpdatedAt.IsZero() && remoteUpdatedAt.After(localUpdatedAt) {
		return "pull"
	}
	return "push"
}

/*
FormatProfileMarkdown generates a clean, structured Markdown experience bank suitable for AI reading.
*/
func FormatProfileMarkdown(candidateProfile CandidateProfileSyncPayload) string {
	var builder strings.Builder

	syncedTime := candidateProfile.SyncedAt
	if syncedTime == "" {
		syncedTime = time.Now().UTC().Format(time.RFC3339)
	}

	builder.WriteString("# Candidate Profile & Experience Bank\n\n")
	builder.WriteString(fmt.Sprintf("<!-- Last Synced: %s by Job-cruiser -->\n", syncedTime))
	builder.WriteString(fmt.Sprintf("> **Last Synced**: %s (via Job-cruiser)\n\n", syncedTime))

	builder.WriteString("## Personal Information\n")
	if candidateProfile.FullName != "" {
		builder.WriteString(fmt.Sprintf("- **Name**: %s\n", candidateProfile.FullName))
	}
	if candidateProfile.ProfessionalHeadline != "" {
		builder.WriteString(fmt.Sprintf("- **Professional Headline**: %s\n", candidateProfile.ProfessionalHeadline))
	}

	contactSegments := make([]string, 0, 3)
	if candidateProfile.Email != "" {
		contactSegments = append(contactSegments, fmt.Sprintf("**Email**: %s", candidateProfile.Email))
	}
	if candidateProfile.Phone != "" {
		contactSegments = append(contactSegments, fmt.Sprintf("**Phone**: %s", candidateProfile.Phone))
	}
	if candidateProfile.Location != "" {
		contactSegments = append(contactSegments, fmt.Sprintf("**Location**: %s", candidateProfile.Location))
	}
	if len(contactSegments) > 0 {
		builder.WriteString(fmt.Sprintf("- %s\n", strings.Join(contactSegments, " | ")))
	}

	linkSegments := make([]string, 0, 3+len(candidateProfile.CustomLinks))
	if candidateProfile.LinkedInURL != "" {
		linkSegments = append(linkSegments, fmt.Sprintf("[LinkedIn](%s)", candidateProfile.LinkedInURL))
	}
	if candidateProfile.GithubURL != "" {
		linkSegments = append(linkSegments, fmt.Sprintf("[GitHub](%s)", candidateProfile.GithubURL))
	}
	if candidateProfile.PortfolioURL != "" {
		linkSegments = append(linkSegments, fmt.Sprintf("[Portfolio](%s)", candidateProfile.PortfolioURL))
	}
	for _, customLink := range candidateProfile.CustomLinks {
		if customLink.URL != "" {
			label := customLink.Label
			if label == "" {
				label = "Link"
			}
			linkSegments = append(linkSegments, fmt.Sprintf("[%s](%s)", label, customLink.URL))
		}
	}
	if len(linkSegments) > 0 {
		builder.WriteString(fmt.Sprintf("- **Links**: %s\n", strings.Join(linkSegments, " | ")))
	}

	if strings.TrimSpace(candidateProfile.BioSummary) != "" {
		builder.WriteString("\n## Professional Summary\n")
		builder.WriteString(strings.TrimSpace(candidateProfile.BioSummary))
		builder.WriteString("\n")
	}

	if len(candidateProfile.Skills) > 0 {
		builder.WriteString("\n## Core Skills & Technologies\n")
		builder.WriteString(strings.Join(candidateProfile.Skills, ", "))
		builder.WriteString("\n")
	}

	if len(candidateProfile.Experiences) > 0 {
		builder.WriteString("\n## Work Experience\n")
		for _, experience := range candidateProfile.Experiences {
			builder.WriteString(fmt.Sprintf("\n### %s — %s\n", experience.Role, experience.Company))
			if experience.Duration != "" {
				builder.WriteString(fmt.Sprintf("- **Duration**: %s\n", experience.Duration))
			}
			if len(experience.TechStack) > 0 {
				builder.WriteString(fmt.Sprintf("- **Tech Stack**: %s\n", strings.Join(experience.TechStack, ", ")))
			}
			if experience.Highlights != "" {
				highlightLines := strings.Split(experience.Highlights, "\n")
				for _, line := range highlightLines {
					trimmedLine := strings.TrimSpace(line)
					if trimmedLine != "" {
						trimmedLine = strings.TrimPrefix(trimmedLine, "- ")
						trimmedLine = strings.TrimPrefix(trimmedLine, "* ")
						builder.WriteString(fmt.Sprintf("- %s\n", trimmedLine))
					}
				}
			}
		}
	}

	if len(candidateProfile.Projects) > 0 {
		builder.WriteString("\n## Technical Projects\n")
		for _, project := range candidateProfile.Projects {
			builder.WriteString(fmt.Sprintf("\n### %s\n", project.Title))
			if project.Duration != "" {
				builder.WriteString(fmt.Sprintf("- **Duration**: %s\n", project.Duration))
			}
			if len(project.TechStack) > 0 {
				builder.WriteString(fmt.Sprintf("- **Technologies**: %s\n", strings.Join(project.TechStack, ", ")))
			}
			projectLinkSegments := make([]string, 0, 2)
			if project.GithubURL != "" {
				projectLinkSegments = append(projectLinkSegments, fmt.Sprintf("[Source Code](%s)", project.GithubURL))
			}
			if project.DeploymentURL != "" {
				projectLinkSegments = append(projectLinkSegments, fmt.Sprintf("[Live Demo](%s)", project.DeploymentURL))
			} else if project.Link != "" && project.Link != project.GithubURL {
				projectLinkSegments = append(projectLinkSegments, fmt.Sprintf("[Link](%s)", project.Link))
			}
			if len(projectLinkSegments) > 0 {
				builder.WriteString(fmt.Sprintf("- **Project Links**: %s\n", strings.Join(projectLinkSegments, " | ")))
			}
			if strings.TrimSpace(project.Description) != "" {
				descLines := strings.Split(project.Description, "\n")
				for _, line := range descLines {
					trimmedLine := strings.TrimSpace(line)
					if trimmedLine != "" {
						builder.WriteString(fmt.Sprintf("- %s\n", trimmedLine))
					}
				}
			}
		}
	}

	if len(candidateProfile.Education) > 0 {
		builder.WriteString("\n## Education\n")
		for _, educationItem := range candidateProfile.Education {
			gradeSegment := ""
			if educationItem.Grade != "" {
				gradeSegment = fmt.Sprintf(" — Grade: %s", educationItem.Grade)
			}
			yearSegment := ""
			if educationItem.Year != "" {
				yearSegment = fmt.Sprintf(" (%s)", educationItem.Year)
			}
			builder.WriteString(fmt.Sprintf("- **%s**, %s%s%s\n", educationItem.Degree, educationItem.Institution, yearSegment, gradeSegment))
		}
	}

	if len(candidateProfile.Certifications) > 0 {
		builder.WriteString("\n## Certifications\n")
		for _, certificationItem := range candidateProfile.Certifications {
			issuerSegment := ""
			if certificationItem.Issuer != "" {
				issuerSegment = fmt.Sprintf(" (%s)", certificationItem.Issuer)
			}
			dateSegment := ""
			if certificationItem.Date != "" {
				dateSegment = fmt.Sprintf(" — %s", certificationItem.Date)
			}
			builder.WriteString(fmt.Sprintf("- **%s**%s%s\n", certificationItem.Name, issuerSegment, dateSegment))
		}
	}

	if len(candidateProfile.Achievements) > 0 {
		builder.WriteString("\n## Honors & Achievements\n")
		for _, achievementItem := range candidateProfile.Achievements {
			builder.WriteString(fmt.Sprintf("- **%s**: %s\n", achievementItem.Title, achievementItem.Details))
		}
	}

	if len(candidateProfile.ResearchPatents) > 0 {
		builder.WriteString("\n## Research & Patents\n")
		for _, researchItem := range candidateProfile.ResearchPatents {
			builder.WriteString(fmt.Sprintf("- **%s** (%s) - %s\n", researchItem.Title, researchItem.PublicationOrPatentNumber, researchItem.Description))
		}
	}

	if len(candidateProfile.OpenSourceContributions) > 0 {
		builder.WriteString("\n## Open Source Contributions\n")
		for _, openSourceItem := range candidateProfile.OpenSourceContributions {
			builder.WriteString(fmt.Sprintf("- **%s** (%s): %s\n", openSourceItem.ProjectName, openSourceItem.ContributionRole, openSourceItem.Description))
		}
	}

	if len(candidateProfile.CustomFormAnswers) > 0 {
		builder.WriteString("\n## Quick Fill & Application Answers\n")
		keys := make([]string, 0, len(candidateProfile.CustomFormAnswers))
		for key := range candidateProfile.CustomFormAnswers {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := candidateProfile.CustomFormAnswers[key]
			encodedValue, err := json.Marshal(value)
			if err != nil {
				builder.WriteString(fmt.Sprintf("- **%s**: %v\n", key, value))
				continue
			}
			builder.WriteString(fmt.Sprintf("- **%s**: %s\n", key, string(encodedValue)))
		}
	}

	return builder.String()
}

/*
FormatProfileLaTeXVariables produces standard LaTeX variable macros for document inclusion.
*/
func FormatProfileLaTeXVariables(candidateProfile CandidateProfileSyncPayload) string {
	var builder strings.Builder

	syncedTime := candidateProfile.SyncedAt
	if syncedTime == "" {
		syncedTime = time.Now().UTC().Format(time.RFC3339)
	}

	builder.WriteString("% Auto-generated candidate profile macros synced from Job-cruiser\n")
	builder.WriteString(fmt.Sprintf("%% Last Synced: %s\n", syncedTime))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateLastSyncedAt}{%s}\n", EscapeLaTeXText(syncedTime)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateName}{%s}\n", EscapeLaTeXText(candidateProfile.FullName)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateHeadline}{%s}\n", EscapeLaTeXText(candidateProfile.ProfessionalHeadline)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateEmail}{%s}\n", EscapeLaTeXText(candidateProfile.Email)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidatePhone}{%s}\n", EscapeLaTeXText(candidateProfile.Phone)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateLocation}{%s}\n", EscapeLaTeXText(candidateProfile.Location)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateCountry}{%s}\n", EscapeLaTeXText(candidateProfile.Country)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateLinkedIn}{%s}\n", EscapeLaTeXText(candidateProfile.LinkedInURL)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidateGitHub}{%s}\n", EscapeLaTeXText(candidateProfile.GithubURL)))
	builder.WriteString(fmt.Sprintf("\\newcommand{\\candidatePortfolio}{%s}\n", EscapeLaTeXText(candidateProfile.PortfolioURL)))

	return builder.String()
}

/*
FetchCandidateProfilePayload retrieves comprehensive candidate profile information from PostgreSQL.
*/
func (service *ProfileSyncService) FetchCandidateProfilePayload(
	ctx context.Context,
	userID string,
) (*CandidateProfileSyncPayload, error) {
	queryStatement := `
		SELECT
			COALESCE(u.phone, ''),
			COALESCE(u.location, ''),
			COALESCE(u.links, '{}'::jsonb),
			COALESCE(up.full_name, ''),
			COALESCE(up.professional_headline, ''),
			COALESCE(up.email, u.primary_email, ''),
			COALESCE(up.phone, u.phone, ''),
			COALESCE(up.location, u.location, ''),
			COALESCE(up.country, ''),
			COALESCE(up.linkedin_url, ''),
			COALESCE(up.github_url, ''),
			COALESCE(up.portfolio_url, ''),
			COALESCE(up.custom_links, '[]'::jsonb),
			COALESCE(up.bio_experience_text, ''),
			COALESCE(up.skills, '[]'::jsonb),
			COALESCE(up.projects, '[]'::jsonb),
			COALESCE(up.experiences, '[]'::jsonb),
			COALESCE(up.education, '[]'::jsonb),
			COALESCE(up.achievements, '[]'::jsonb),
			COALESCE(up.certifications, '[]'::jsonb),
			COALESCE(up.research_patents, '[]'::jsonb),
			COALESCE(up.open_source_contributions, '[]'::jsonb),
			COALESCE(up.custom_form_answers, '{}'::jsonb)
		FROM users u
		LEFT JOIN user_preferences up ON u.id = up.user_id
		WHERE u.id = $1`

	var userPhone, userLocation string
	var userLinksRaw []byte
	var fullName, professionalHeadline, email, phone, location, country string
	var linkedinURL, githubURL, portfolioURL, bioText string
	var customLinksRaw, skillsRaw, projectsRaw, experiencesRaw []byte
	var educationRaw, achievementsRaw, certificationsRaw, researchRaw, openSourceRaw, customFormAnswersRaw []byte

	queryError := service.DatabasePool.QueryRow(ctx, queryStatement, userID).Scan(
		&userPhone, &userLocation, &userLinksRaw,
		&fullName, &professionalHeadline, &email, &phone, &location, &country,
		&linkedinURL, &githubURL, &portfolioURL,
		&customLinksRaw, &bioText, &skillsRaw, &projectsRaw, &experiencesRaw,
		&educationRaw, &achievementsRaw, &certificationsRaw, &researchRaw, &openSourceRaw, &customFormAnswersRaw,
	)
	if queryError != nil {
		return nil, fmt.Errorf("failed querying user profile for sync: %w", queryError)
	}

	var customLinks []ProfileCustomLinkItem
	_ = json.Unmarshal(customLinksRaw, &customLinks)

	var skills []string
	_ = json.Unmarshal(skillsRaw, &skills)

	var experiences []ProfileExperienceItem
	_ = json.Unmarshal(experiencesRaw, &experiences)

	var projects []ProfileProjectItem
	_ = json.Unmarshal(projectsRaw, &projects)

	var education []ProfileEducationItem
	_ = json.Unmarshal(educationRaw, &education)

	var achievements []ProfileAchievementItem
	_ = json.Unmarshal(achievementsRaw, &achievements)

	var certifications []ProfileCertificationItem
	_ = json.Unmarshal(certificationsRaw, &certifications)

	var researchPatents []ProfileResearchPatentItem
	_ = json.Unmarshal(researchRaw, &researchPatents)

	var openSourceContributions []ProfileOpenSourceItem
	_ = json.Unmarshal(openSourceRaw, &openSourceContributions)

	customFormAnswers := map[string]any{}
	if len(customFormAnswersRaw) > 0 {
		_ = json.Unmarshal(customFormAnswersRaw, &customFormAnswers)
	}
	if customFormAnswers == nil {
		customFormAnswers = map[string]any{}
	}

	mergedSkills := MergeProjectTechIntoSkills(skills, projects)

	return &CandidateProfileSyncPayload{
		FullName:                fullName,
		ProfessionalHeadline:    professionalHeadline,
		Email:                   email,
		Phone:                   phone,
		Location:                location,
		Country:                 country,
		LinkedInURL:             linkedinURL,
		GithubURL:               githubURL,
		PortfolioURL:            portfolioURL,
		CustomLinks:             customLinks,
		BioSummary:              bioText,
		Skills:                  mergedSkills,
		Experiences:             experiences,
		Projects:                projects,
		Education:               education,
		Achievements:            achievements,
		Certifications:          certifications,
		ResearchPatents:         researchPatents,
		OpenSourceContributions: openSourceContributions,
		CustomFormAnswers:       customFormAnswers,
		SyncedAt:                time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func parseGitCommitTimestamp(rawDate string) time.Time {
	trimmed := strings.TrimSpace(rawDate)
	if trimmed == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05 -0700",
		time.RFC3339Nano,
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}

func (service *ProfileSyncService) fetchSyncMetadata(ctx context.Context, userID string) (time.Time, string, string) {
	if service.DatabasePool == nil {
		return time.Time{}, "", ""
	}
	var localUpdatedAt time.Time
	var lastProfileHash, lastQuickFillHash string
	query := `
		SELECT
			GREATEST(COALESCE(up.updated_at, to_timestamp(0)), COALESCE(u.updated_at, to_timestamp(0))),
			COALESCE(uoc.last_synced_profile_hash, ''),
			COALESCE(uoc.last_synced_quick_fill_hash, '')
		FROM users u
		LEFT JOIN user_preferences up ON up.user_id = u.id
		LEFT JOIN user_overleaf_config uoc ON uoc.user_id = u.id
		WHERE u.id = $1
	`
	if err := service.DatabasePool.QueryRow(ctx, query, userID).Scan(&localUpdatedAt, &lastProfileHash, &lastQuickFillHash); err != nil {
		return time.Time{}, "", ""
	}
	return localUpdatedAt.UTC(), lastProfileHash, lastQuickFillHash
}

func (service *ProfileSyncService) latestRemoteFileTimestamp(ctx context.Context, mcpClient *MCPClient, projectName string, paths []string) time.Time {
	var latest time.Time
	for _, filePath := range paths {
		commits, err := mcpClient.GetFileHistory(ctx, projectName, filePath, 5)
		if err != nil {
			continue
		}
		for _, commit := range commits {
			parsed := parseGitCommitTimestamp(commit.Date)
			if parsed.After(latest) {
				latest = parsed
			}
			break
		}
	}
	return latest
}

func (service *ProfileSyncService) writeProfileBundle(ctx context.Context, mcpClient *MCPClient, projectName string, candidateProfile CandidateProfileSyncPayload) ([]string, error) {
	profileJSONBytes, jsonError := FormatProfileJSON(candidateProfile)
	if jsonError != nil {
		return nil, fmt.Errorf("failed formatting profile JSON: %w", jsonError)
	}
	quickFillJSONBytes, quickFillError := FormatQuickFillJSON(candidateProfile.CustomFormAnswers)
	if quickFillError != nil {
		return nil, fmt.Errorf("failed formatting quick fill JSON: %w", quickFillError)
	}
	profileMarkdown := FormatProfileMarkdown(candidateProfile)
	profileLaTeXVars := FormatProfileLaTeXVariables(candidateProfile)

	fileItems := []MCPBatchFileItem{
		{Path: "profile/profile.json", Content: string(profileJSONBytes)},
		{Path: "profile/quick_fill.json", Content: string(quickFillJSONBytes)},
		{Path: "profile/PROFILE.md", Content: profileMarkdown},
		{Path: "profile/profile_vars.tex", Content: profileLaTeXVars},
	}
	syncedFiles := []string{
		"profile/profile.json",
		"profile/quick_fill.json",
		"profile/PROFILE.md",
		"profile/profile_vars.tex",
	}

	if batchError := mcpClient.BatchWriteFiles(ctx, projectName, fileItems, "chore: sync profile and quick fill from Job-cruiser"); batchError != nil {
		for _, item := range fileItems {
			if writeError := mcpClient.WriteProjectFile(ctx, projectName, item.Path, item.Content); writeError != nil {
				return nil, fmt.Errorf("failed writing %s to open-overleaf: %w", item.Path, writeError)
			}
		}
	}

	return syncedFiles, nil
}

func (service *ProfileSyncService) applyRemoteProfileToDatabase(ctx context.Context, userID string, remoteProfile CandidateProfileSyncPayload) error {
	if service.DatabasePool == nil {
		return fmt.Errorf("database pool not configured")
	}

	customLinks := remoteProfile.CustomLinks
	if customLinks == nil {
		customLinks = []ProfileCustomLinkItem{}
	}
	skills := remoteProfile.Skills
	if skills == nil {
		skills = []string{}
	}
	experiences := remoteProfile.Experiences
	if experiences == nil {
		experiences = []ProfileExperienceItem{}
	}
	projects := remoteProfile.Projects
	if projects == nil {
		projects = []ProfileProjectItem{}
	}
	education := remoteProfile.Education
	if education == nil {
		education = []ProfileEducationItem{}
	}
	achievements := remoteProfile.Achievements
	if achievements == nil {
		achievements = []ProfileAchievementItem{}
	}
	certifications := remoteProfile.Certifications
	if certifications == nil {
		certifications = []ProfileCertificationItem{}
	}
	researchPatents := remoteProfile.ResearchPatents
	if researchPatents == nil {
		researchPatents = []ProfileResearchPatentItem{}
	}
	openSource := remoteProfile.OpenSourceContributions
	if openSource == nil {
		openSource = []ProfileOpenSourceItem{}
	}
	customFormAnswers := remoteProfile.CustomFormAnswers
	if customFormAnswers == nil {
		customFormAnswers = map[string]any{}
	}

	customLinksJSON, _ := json.Marshal(customLinks)
	skillsJSON, _ := json.Marshal(skills)
	experiencesJSON, _ := json.Marshal(experiences)
	projectsJSON, _ := json.Marshal(projects)
	educationJSON, _ := json.Marshal(education)
	achievementsJSON, _ := json.Marshal(achievements)
	certificationsJSON, _ := json.Marshal(certifications)
	researchJSON, _ := json.Marshal(researchPatents)
	openSourceJSON, _ := json.Marshal(openSource)
	quickFillJSON, _ := json.Marshal(customFormAnswers)

	_, userErr := service.DatabasePool.Exec(
		ctx,
		`UPDATE users SET phone = CASE WHEN $2 <> '' THEN $2 ELSE phone END, location = CASE WHEN $3 <> '' THEN $3 ELSE location END, updated_at = CURRENT_TIMESTAMP WHERE id = $1`,
		userID,
		remoteProfile.Phone,
		remoteProfile.Location,
	)
	if userErr != nil {
		return fmt.Errorf("failed updating user record from Overleaf: %w", userErr)
	}

	upsertQuery := `
		INSERT INTO user_preferences (
			user_id, full_name, professional_headline, email, phone, location, country,
			linkedin_url, github_url, portfolio_url, custom_links, bio_experience_text,
			skills, projects, experiences, education, achievements, certifications,
			research_patents, open_source_contributions, custom_form_answers, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11::jsonb, $12,
			$13::jsonb, $14::jsonb, $15::jsonb, $16::jsonb, $17::jsonb, $18::jsonb,
			$19::jsonb, $20::jsonb, $21::jsonb, CURRENT_TIMESTAMP
		)
		ON CONFLICT (user_id) DO UPDATE SET
			full_name = EXCLUDED.full_name,
			professional_headline = EXCLUDED.professional_headline,
			email = EXCLUDED.email,
			phone = EXCLUDED.phone,
			location = EXCLUDED.location,
			country = EXCLUDED.country,
			linkedin_url = EXCLUDED.linkedin_url,
			github_url = EXCLUDED.github_url,
			portfolio_url = EXCLUDED.portfolio_url,
			custom_links = EXCLUDED.custom_links,
			bio_experience_text = EXCLUDED.bio_experience_text,
			skills = EXCLUDED.skills,
			projects = EXCLUDED.projects,
			experiences = EXCLUDED.experiences,
			education = EXCLUDED.education,
			achievements = EXCLUDED.achievements,
			certifications = EXCLUDED.certifications,
			research_patents = EXCLUDED.research_patents,
			open_source_contributions = EXCLUDED.open_source_contributions,
			custom_form_answers = EXCLUDED.custom_form_answers,
			updated_at = CURRENT_TIMESTAMP
	`

	_, prefErr := service.DatabasePool.Exec(
		ctx,
		upsertQuery,
		userID,
		remoteProfile.FullName,
		remoteProfile.ProfessionalHeadline,
		remoteProfile.Email,
		remoteProfile.Phone,
		remoteProfile.Location,
		remoteProfile.Country,
		remoteProfile.LinkedInURL,
		remoteProfile.GithubURL,
		remoteProfile.PortfolioURL,
		string(customLinksJSON),
		remoteProfile.BioSummary,
		string(skillsJSON),
		string(projectsJSON),
		string(experiencesJSON),
		string(educationJSON),
		string(achievementsJSON),
		string(certificationsJSON),
		string(researchJSON),
		string(openSourceJSON),
		string(quickFillJSON),
	)
	if prefErr != nil {
		return fmt.Errorf("failed updating user_preferences from Overleaf: %w", prefErr)
	}

	return nil
}

/*
SyncUserProfileBidirectional synchronizes candidate profile and Quick Fill answers between Job-cruiser and Open-Overleaf.
Supported directions are "auto", "push", and "pull".
*/
func (service *ProfileSyncService) SyncUserProfileBidirectional(
	ctx context.Context,
	userID string,
	requestedDirection string,
) (*BidirectionalSyncResult, error) {
	mcpClient, credentials, mcpClientError := LoadUserMCPClient(
		ctx,
		service.DatabasePool,
		userID,
		service.AESKey,
		service.MCPSecret,
	)
	if mcpClientError != nil {
		return nil, mcpClientError
	}

	localProfile, fetchError := service.FetchCandidateProfilePayload(ctx, userID)
	if fetchError != nil {
		return nil, fetchError
	}

	localProfileHash := ComputeProfileContentHash(*localProfile)
	localQuickFillHash := ComputeQuickFillContentHash(localProfile.CustomFormAnswers)
	localUpdatedAt, lastSyncedProfileHash, lastSyncedQuickFillHash := service.fetchSyncMetadata(ctx, userID)

	projectName := credentials.ProjectName
	remoteProfile := CandidateProfileSyncPayload{}
	remoteExists := false
	remoteQuickFill := map[string]any{}
	remoteQuickFillExists := false

	if strings.ToLower(strings.TrimSpace(requestedDirection)) != "push" {
		if rawProfile, readProfileErr := mcpClient.ReadProjectFile(ctx, projectName, "profile/profile.json"); readProfileErr == nil && strings.TrimSpace(rawProfile) != "" {
			if unmarshalErr := json.Unmarshal([]byte(rawProfile), &remoteProfile); unmarshalErr == nil {
				remoteExists = true
			}
		}
		if rawQuickFill, readQuickFillErr := mcpClient.ReadProjectFile(ctx, projectName, "profile/quick_fill.json"); readQuickFillErr == nil && strings.TrimSpace(rawQuickFill) != "" {
			if unmarshalErr := json.Unmarshal([]byte(rawQuickFill), &remoteQuickFill); unmarshalErr == nil {
				remoteQuickFillExists = true
			}
		}
	}

	if remoteQuickFillExists {
		remoteQuickFillFileHash := ComputeQuickFillContentHash(remoteQuickFill)
		if !remoteExists {
			remoteProfile = *localProfile
			remoteProfile.CustomFormAnswers = remoteQuickFill
			remoteExists = true
		} else if remoteQuickFillFileHash != lastSyncedQuickFillHash || remoteProfile.CustomFormAnswers == nil {
			remoteProfile.CustomFormAnswers = remoteQuickFill
		}
	}

	remoteProfileHash := ""
	var remoteUpdatedAt time.Time
	if remoteExists {
		remoteProfileHash = ComputeProfileContentHash(remoteProfile)
		needsRemoteTimestamp := remoteProfileHash != localProfileHash &&
			(lastSyncedProfileHash == "" || (localProfileHash != lastSyncedProfileHash && remoteProfileHash != lastSyncedProfileHash))
		if needsRemoteTimestamp {
			remoteUpdatedAt = service.latestRemoteFileTimestamp(ctx, mcpClient, projectName, []string{"profile/profile.json", "profile/quick_fill.json"})
		}
	}

	resolvedDirection := ResolveBidirectionalSyncDirection(
		requestedDirection,
		localProfileHash,
		remoteProfileHash,
		lastSyncedProfileHash,
		remoteExists,
		localUpdatedAt,
		remoteUpdatedAt,
	)

	nowTimestamp := time.Now().UTC().Format(time.RFC3339)
	syncFilesList := []string{
		"profile/profile.json",
		"profile/quick_fill.json",
		"profile/PROFILE.md",
		"profile/profile_vars.tex",
	}

	if resolvedDirection == "in_sync" {
		if !remoteQuickFillExists && remoteExists {
			if quickFillBytes, fmtErr := FormatQuickFillJSON(localProfile.CustomFormAnswers); fmtErr == nil {
				_ = mcpClient.WriteProjectFile(ctx, projectName, "profile/quick_fill.json", string(quickFillBytes))
			}
		}
		if service.DatabasePool != nil {
			_, _ = service.DatabasePool.Exec(
				ctx,
				`UPDATE user_overleaf_config SET last_synced_at = CURRENT_TIMESTAMP, last_synced_profile_hash = $2, last_synced_quick_fill_hash = $3, last_synced_direction = 'in_sync' WHERE user_id = $1`,
				userID,
				localProfileHash,
				localQuickFillHash,
			)
		}
		return &BidirectionalSyncResult{
			Direction:        "in_sync",
			Files:            syncFilesList,
			ProfileUpdated:   false,
			QuickFillUpdated: false,
			LastSyncedAt:     nowTimestamp,
			ProfileHash:      localProfileHash,
			QuickFillHash:    localQuickFillHash,
		}, nil
	}

	if resolvedDirection == "pull" {
		if !remoteExists {
			return nil, fmt.Errorf("no remote profile found in Open-Overleaf project %s", projectName)
		}
		quickFillChanged := ComputeQuickFillContentHash(remoteProfile.CustomFormAnswers) != localQuickFillHash
		if applyErr := service.applyRemoteProfileToDatabase(ctx, userID, remoteProfile); applyErr != nil {
			return nil, applyErr
		}
		finalProfileHash := ComputeProfileContentHash(remoteProfile)
		finalQuickFillHash := ComputeQuickFillContentHash(remoteProfile.CustomFormAnswers)
		_, _ = service.writeProfileBundle(ctx, mcpClient, projectName, remoteProfile)

		if service.DatabasePool != nil {
			_, _ = service.DatabasePool.Exec(
				ctx,
				`UPDATE user_overleaf_config SET last_synced_at = CURRENT_TIMESTAMP, last_synced_profile_hash = $2, last_synced_quick_fill_hash = $3, last_synced_direction = 'pulled' WHERE user_id = $1`,
				userID,
				finalProfileHash,
				finalQuickFillHash,
			)
		}
		return &BidirectionalSyncResult{
			Direction:        "pulled",
			Files:            syncFilesList,
			ProfileUpdated:   true,
			QuickFillUpdated: quickFillChanged,
			LastSyncedAt:     nowTimestamp,
			ProfileHash:      finalProfileHash,
			QuickFillHash:    finalQuickFillHash,
		}, nil
	}

	syncedFiles, writeError := service.writeProfileBundle(ctx, mcpClient, projectName, *localProfile)
	if writeError != nil {
		return nil, writeError
	}

	if service.DatabasePool != nil {
		_, _ = service.DatabasePool.Exec(
			ctx,
			`UPDATE user_overleaf_config SET last_synced_at = CURRENT_TIMESTAMP, last_synced_profile_hash = $2, last_synced_quick_fill_hash = $3, last_synced_direction = 'pushed' WHERE user_id = $1`,
			userID,
			localProfileHash,
			localQuickFillHash,
		)
	}

	return &BidirectionalSyncResult{
		Direction:        "pushed",
		Files:            syncedFiles,
		ProfileUpdated:   localProfileHash != lastSyncedProfileHash,
		QuickFillUpdated: localQuickFillHash != lastSyncedQuickFillHash,
		LastSyncedAt:     nowTimestamp,
		ProfileHash:      localProfileHash,
		QuickFillHash:    localQuickFillHash,
	}, nil
}

/*
SyncUserProfileToOverleaf writes structured profile.json, quick_fill.json, PROFILE.md, and profile_vars.tex
into the user's Open-Overleaf workspace via MCP.
*/
func (service *ProfileSyncService) SyncUserProfileToOverleaf(
	ctx context.Context,
	userID string,
) ([]string, error) {
	result, err := service.SyncUserProfileBidirectional(ctx, userID, "push")
	if err != nil {
		return nil, err
	}
	return result.Files, nil
}

/*
SyncAllDueProfiles queries all users who have auto sync enabled and whose sync interval has passed, then performs 2-way sync.
*/
func (service *ProfileSyncService) SyncAllDueProfiles(ctx context.Context) (int, error) {
	if service.DatabasePool == nil {
		return 0, nil
	}

	query := `
		SELECT uoc.user_id::text
		FROM user_overleaf_config uoc
		WHERE COALESCE(uoc.auto_sync_profile, true) = true
		  AND uoc.deployment_url IS NOT NULL
		  AND uoc.deployment_url != ''
		  AND uoc.encrypted_access_token IS NOT NULL
		  AND uoc.encrypted_access_token != ''
		  AND (
		    uoc.last_synced_at IS NULL
		    OR uoc.last_synced_at <= NOW() - (COALESCE(uoc.sync_interval_hours, 24) || ' hours')::interval
		  )
		LIMIT 100;
	`

	rows, queryErr := service.DatabasePool.Query(ctx, query)
	if queryErr != nil {
		return 0, fmt.Errorf("failed querying users due for profile sync: %w", queryErr)
	}
	defer rows.Close()

	var userIDs []string
	for rows.Next() {
		var uid string
		if scanErr := rows.Scan(&uid); scanErr == nil {
			userIDs = append(userIDs, uid)
		}
	}

	syncedCount := 0
	for _, uid := range userIDs {
		_, syncErr := service.SyncUserProfileBidirectional(ctx, uid, "auto")
		if syncErr == nil {
			syncedCount++
		}
	}

	return syncedCount, nil
}

/*
ShouldAutoSyncProfile checks whether the user has an active Open-Overleaf configuration with auto_sync_profile enabled.
*/
func (service *ProfileSyncService) ShouldAutoSyncProfile(ctx context.Context, userID string) bool {
	if service.DatabasePool == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	var enabled bool
	err := service.DatabasePool.QueryRow(
		ctx,
		`SELECT COALESCE(auto_sync_profile, true)
		 FROM user_overleaf_config
		 WHERE user_id = $1
		   AND deployment_url IS NOT NULL
		   AND deployment_url != ''
		   AND encrypted_access_token IS NOT NULL
		   AND encrypted_access_token != ''`,
		userID,
	).Scan(&enabled)
	if err != nil {
		return false
	}
	return enabled
}

/*
StartBackgroundSyncScheduler runs a recurring ticker that checks for and synchronizes due profiles to Open-Overleaf.
*/
func (service *ProfileSyncService) StartBackgroundSyncScheduler(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Hour)
	go func() {
		_, _ = service.SyncAllDueProfiles(ctx)
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
				_, _ = service.SyncAllDueProfiles(ctx)
			}
		}
	}()
}
