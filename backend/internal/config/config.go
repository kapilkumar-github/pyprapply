package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL   string
	Addr          string
	AppURL        string
	CookieSecure  bool
	EmailProvider string
	ResendAPIKey  string
	EmailFrom     string
	PDFProvider   string
	// ChromeNoSandbox runs Chrome without its sandbox: needed inside a container that drops all capabilities.
	ChromeNoSandbox bool
	// AI features (resume upload, job analysis): provider "openrouter" or "none".
	AIProvider       string
	OpenRouterKey    string
	OpenRouterModels []string
	// CodeRunner runs learners' Node.js and TypeScript in Docker: "docker" or "none" (off).
	CodeRunner      string
	CodeRunnerImage string
	// RunnerURL and RunnerToken are for CODE_RUNNER=remote: the code runner service (cmd/runner), which holds nothing but the token.
	RunnerURL   string
	RunnerToken string
	// AdminCode gates /api/admin/stats. Empty disables the endpoint.
	AdminCode string
	// Interview settings (docs/ai-interviewer-prd.md section 14). The feature is off unless InterviewEnabled is true.
	InterviewEnabled     bool
	InterviewRounds      []string
	InterviewAllowEmails []string
	// VoicePublicURL is the wss:// address the browser opens for the live call.
	VoicePublicURL string
	// InterviewOpenRouterKey is a separate key from OpenRouterKey, so a used-up cap can't break the other AI features.
	InterviewOpenRouterKey string
	InterviewModels        []string
	// InterviewLLMURL replaces OpenRouter's chat address for interviews (a local Ollama, for example). Empty keeps OpenRouter.
	InterviewLLMURL string
	// Credits and cost limits (PRD sections 9 and 14). All amounts are starting guesses kept in settings.
	CreditsFreeMonthly   int
	CreditsDailyMax      int
	CreditsPerMinute     int
	InterviewDailyBudget float64 // USD a day for free interviews; 0 turns the limit off
	InterviewMaxPriceIn  float64 // USD per million prompt tokens: the price ceiling sent to OpenRouter
	// The public demo interview (docs/ai-interviewer.md, "Demo"). Off unless DemoEnabled is true.
	DemoEnabled bool
	// DemoOwnerEmail is whose resume the demo uses, DemoResumeID pins one of that account's resumes, and VoiceHealthURL is the voice
	// service's /healthz for the "offline" check. All of them are settings, never code: the repository is public.
	DemoOwnerEmail, DemoResumeID, VoiceHealthURL                                                                      string
	DemoMaxConcurrent, DemoPerVisitorDay, DemoPerIPDay, DemoUploadsPerVisitorDay, DemoStartsPerDay, DemoUploadsPerDay int
	InterviewMaxPriceOut                                                                                              float64
}

func Load() (Config, error) {
	c := Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		Addr:          envOr("ADDR", ":8080"),
		AppURL:        envOr("APP_URL", "http://localhost:3000"),
		EmailProvider: envOr("EMAIL_PROVIDER", "log"),
		PDFProvider:   envOr("PDF_PROVIDER", "chrome"),
	}
	if c.DatabaseURL == "" {
		return c, errors.New("DATABASE_URL is required")
	}
	secure, err := strconv.ParseBool(envOr("COOKIE_SECURE", "false"))
	if err != nil {
		return c, errors.New("COOKIE_SECURE must be true or false")
	}
	c.CookieSecure = secure
	noSandbox, err := strconv.ParseBool(envOr("CHROME_NO_SANDBOX", "false"))
	if err != nil {
		return c, errors.New("CHROME_NO_SANDBOX must be true or false")
	}
	c.ChromeNoSandbox = noSandbox
	c.ResendAPIKey = os.Getenv("RESEND_API_KEY")
	c.EmailFrom = os.Getenv("EMAIL_FROM")
	// RESUME_PARSER_PROVIDER is the old name, still read so existing env files keep working.
	c.AIProvider = envOr("AI_PROVIDER", envOr("RESUME_PARSER_PROVIDER", "none"))
	c.AdminCode = os.Getenv("ADMIN_CODE")
	c.CodeRunner = envOr("CODE_RUNNER", "none")
	c.CodeRunnerImage = os.Getenv("CODE_RUNNER_IMAGE")
	c.RunnerURL, c.RunnerToken = os.Getenv("RUNNER_URL"), os.Getenv("RUNNER_TOKEN")
	if c.CodeRunner != "docker" && c.CodeRunner != "none" && c.CodeRunner != "remote" {
		return c, errors.New("CODE_RUNNER must be docker, remote or none")
	}
	if c.CodeRunner == "remote" && (c.RunnerURL == "" || c.RunnerToken == "") {
		return c, errors.New("CODE_RUNNER=remote needs RUNNER_URL and RUNNER_TOKEN")
	}
	enabled, err := strconv.ParseBool(envOr("INTERVIEW_ENABLED", "false"))
	if err != nil {
		return c, errors.New("INTERVIEW_ENABLED must be true or false")
	}
	c.InterviewEnabled = enabled
	c.InterviewRounds = splitList(os.Getenv("INTERVIEW_ROUNDS"))
	for _, e := range splitList(os.Getenv("INTERVIEW_ALLOW_EMAILS")) {
		c.InterviewAllowEmails = append(c.InterviewAllowEmails, strings.ToLower(e))
	}
	c.VoicePublicURL = os.Getenv("VOICE_PUBLIC_URL")
	c.InterviewOpenRouterKey = os.Getenv("INTERVIEW_OPENROUTER_API_KEY")
	c.InterviewModels = splitList(os.Getenv("INTERVIEW_MODELS"))
	c.InterviewLLMURL = os.Getenv("INTERVIEW_LLM_URL")
	for _, n := range []struct {
		key string
		def int
		dst *int
	}{{"CREDITS_FREE_MONTHLY", 90, &c.CreditsFreeMonthly}, {"CREDITS_DAILY_MAX", 60, &c.CreditsDailyMax}, {"CREDITS_PER_INTERVIEW_MINUTE", 1, &c.CreditsPerMinute}} {
		v, err := strconv.Atoi(envOr(n.key, strconv.Itoa(n.def)))
		if err != nil || v < 0 {
			return c, errors.New(n.key + " must be a whole number")
		}
		*n.dst = v
	}
	for _, n := range []struct {
		key string
		def string
		dst *float64
	}{{"INTERVIEW_DAILY_BUDGET_USD", "0.50", &c.InterviewDailyBudget}, {"INTERVIEW_MAX_PRICE_IN", "0.10", &c.InterviewMaxPriceIn}, {"INTERVIEW_MAX_PRICE_OUT", "0.60", &c.InterviewMaxPriceOut}} {
		v, err := strconv.ParseFloat(envOr(n.key, n.def), 64)
		if err != nil || v < 0 {
			return c, errors.New(n.key + " must be a number")
		}
		*n.dst = v
	}
	demo, err := strconv.ParseBool(envOr("DEMO_ENABLED", "false"))
	if err != nil {
		return c, errors.New("DEMO_ENABLED must be true or false")
	}
	c.DemoEnabled = demo
	c.DemoOwnerEmail, c.DemoResumeID, c.VoiceHealthURL = strings.TrimSpace(os.Getenv("DEMO_OWNER_EMAIL")), strings.TrimSpace(os.Getenv("DEMO_RESUME_ID")), os.Getenv("VOICE_HEALTH_URL")
	for _, n := range []struct {
		key string
		def int
		dst *int
	}{{"DEMO_MAX_CONCURRENT", 1, &c.DemoMaxConcurrent}, {"DEMO_PER_VISITOR_DAY", 3, &c.DemoPerVisitorDay}, {"DEMO_PER_IP_DAY", 10, &c.DemoPerIPDay},
		{"DEMO_UPLOADS_PER_VISITOR_DAY", 2, &c.DemoUploadsPerVisitorDay}, {"DEMO_STARTS_PER_DAY", 50, &c.DemoStartsPerDay}, {"DEMO_UPLOADS_PER_DAY", 30, &c.DemoUploadsPerDay}} {
		v, err := strconv.Atoi(envOr(n.key, strconv.Itoa(n.def)))
		if err != nil || v < 0 {
			return c, errors.New(n.key + " must be a whole number")
		}
		*n.dst = v
	}
	c.OpenRouterKey = os.Getenv("OPENROUTER_API_KEY")
	for _, m := range strings.Split(os.Getenv("OPENROUTER_MODELS"), ",") {
		if m = strings.TrimSpace(m); m != "" {
			c.OpenRouterModels = append(c.OpenRouterModels, m)
		}
	}
	return c, nil
}

// splitList reads a comma separated list, dropping blanks.
func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
