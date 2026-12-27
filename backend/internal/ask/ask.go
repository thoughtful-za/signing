package ask

import (
	"github.com/thoughtful-za/signing/internal/store"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed knowledge.md
var Knowledge string

//go:embed rules.md
var Rules string

// RateStore is the small part of the platform store the answers box needs.
type RateStore interface {
	IncrRate(ctx context.Context, key string, window time.Duration, limit int) (int, error)
}

// Gemini defaults. Prices are the paid-tier list prices for
// gemini-3.5-flash-lite in US dollars per million tokens, from
// https://ai.google.dev/gemini-api/docs/pricing (checked 2026-12-25).
const (
	DefaultModel         = "gemini-3.5-flash-lite"
	DefaultBaseURL       = "https://generativelanguage.googleapis.com/v1beta"
	DefaultInputUSDPerM  = 0.30
	DefaultOutputUSDPerM = 2.50
)

type Config struct {
	APIKey  string
	Model   string
	BaseURL string
	Timeout time.Duration
	// Per-IP limit.
	IPLimit  int
	IPWindow time.Duration
	// Hard daily spending ceiling in US dollars. 0 switches the box off.
	DailyBudgetUSD float64
	// Model prices in US dollars per million tokens, used to count spend.
	InputUSDPerM  float64
	OutputUSDPerM float64
	MaxQuestion   int
	MaxAnswer     int
	MaxOutputTok  int
}

func (c *Config) defaults() {
	if c.Model == "" {
		c.Model = DefaultModel
	}
	if c.BaseURL == "" {
		c.BaseURL = DefaultBaseURL
	}
	if c.Timeout == 0 {
		c.Timeout = 15 * time.Second
	}
	if c.IPLimit == 0 {
		c.IPLimit = 10
	}
	if c.IPWindow == 0 {
		c.IPWindow = 10 * time.Minute
	}
	if c.InputUSDPerM == 0 {
		c.InputUSDPerM = DefaultInputUSDPerM
	}
	if c.OutputUSDPerM == 0 {
		c.OutputUSDPerM = DefaultOutputUSDPerM
	}
	if c.MaxQuestion == 0 {
		c.MaxQuestion = 500
	}
	if c.MaxAnswer == 0 {
		c.MaxAnswer = 1500
	}
	if c.MaxOutputTok == 0 {
		c.MaxOutputTok = 650
	}
}

type Service struct {
	Cfg    Config
	Rates  RateStore
	Client *http.Client
	Now    func() time.Time
	// Usage, if set, receives the token counts and cost of each answered
	// question. Used only by local cost measurement; it never sees text.
	Usage func(inputTokens, outputTokens int, usd float64)
}

func New(cfg Config, rates RateStore) *Service {
	cfg.defaults()
	return &Service{Cfg: cfg, Rates: rates, Client: &http.Client{}, Now: time.Now}
}

// Status values returned to the browser.
const (
	StatusOK            = "ok"
	StatusNotConfigured = "not_configured"
	StatusDailyLimit    = "daily_limit"
)

var (
	ErrBadQuestion = errors.New("please type a question of up to 500 characters")
	ErrRateLimited = errors.New("too many questions from this connection, please wait a few minutes")
	ErrUpstream    = errors.New("the answer service did not respond, please try again or email sterling@thoughtful.co.za")
)

func (s *Service) Configured() bool { return strings.TrimSpace(s.Cfg.APIKey) != "" }

const spendUnitUSD = 0.0001 // one counter unit = 0.01 US cent

func (s *Service) dayKey() string {
	return "ask-spend:" + s.Now().UTC().Format("2006-01-02")
}

func (s *Service) budgetUnits() int {
	return int(s.Cfg.DailyBudgetUSD/spendUnitUSD + 0.5)
}

// spend adds units to today's counter and reports the new total.
func (s *Service) spend(ctx context.Context, units int) (int, error) {
	total := 0
	var err error
	for i := 0; i < units; i++ {
		total, err = s.Rates.IncrRate(ctx, s.dayKey(), 48*time.Hour, 1<<30)
		if err != nil && total == 0 {
			return 0, err
		}
	}
	return total, nil
}

// PeekRate reads a rate bucket without increasing it.
type PeekRate interface {
	PeekRate(ctx context.Context, key string) (int, error)
}

func (s *Service) spentToday(ctx context.Context) (int, error) {
	if p, ok := s.Rates.(PeekRate); ok {
		return p.PeekRate(ctx, s.dayKey())
	}
	// Without a way to read the counter the ceiling cannot be enforced, so fail closed.
	return 0, errors.New("spend counter cannot be read")
}

// worstCaseUnits is the most one question can cost, reserved before calling the model.
func (s *Service) worstCaseUnits() int {
	inputTokens := float64(len(Rules)+len(Knowledge))/3.0 + float64(s.Cfg.MaxQuestion+3*800)/2.0 + 200
	usd := inputTokens*s.Cfg.InputUSDPerM/1e6 + float64(s.Cfg.MaxOutputTok)*s.Cfg.OutputUSDPerM/1e6
	u := int(usd/spendUnitUSD) + 1
	return u
}

// Status tells the browser whether to show the box, the fallback, or nothing.
func (s *Service) Status(ctx context.Context) string {
	if !s.Configured() {
		return StatusNotConfigured
	}
	if s.budgetUnits() <= 0 {
		return StatusDailyLimit
	}
	spent, err := s.spentToday(ctx)
	if err != nil || spent+s.worstCaseUnits() > s.budgetUnits() {
		return StatusDailyLimit
	}
	return StatusOK
}

type Turn struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

type Request struct {
	Question     string         `json:"question"`
	History      []Turn         `json:"history"`
	Page         string         `json:"page"`
	PageName     string         `json:"page_name,omitempty"`
	Role         string         `json:"role,omitempty"`
	Controls     []ControlState `json:"controls,omitempty"`
	GuideReply   bool           `json:"guide_reply,omitempty"`
	ActiveRecipe string         `json:"active_recipe,omitempty"`
}

type Result struct {
	Status string     `json:"status"`
	Answer string     `json:"answer,omitempty"`
	Guide  *GuidePlan `json:"guide,omitempty"`
	// ID is the random id of the saved usage record, set by the HTTP handler
	// only when the record was saved. The browser sends it back with a vote.
	ID string `json:"id,omitempty"`

	// Details for the private usage record. Never sent to the browser.
	Question     string  `json:"-"` // cleaned question, after Redact
	Page         string  `json:"-"` // cleaned public page
	InputTokens  int     `json:"-"`
	OutputTokens int     `json:"-"`
	CostUSD      float64 `json:"-"`
	Unknown      bool    `json:"-"` // the model said the knowledge does not cover it
	Unmet        bool    `json:"unmet,omitempty"`
	UnmetSummary string  `json:"-"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type part struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

func textContent(role, text string) content {
	return content{Role: role, Parts: []part{{Text: text}}}
}

// Ask answers one question. The returned error never contains question text.
func (s *Service) Ask(ctx context.Context, ip string, in Request) (Result, error) {
	if !s.Configured() {
		return Result{Status: StatusNotConfigured}, nil
	}
	q := strings.TrimSpace(in.Question)
	if q == "" || utf8.RuneCountInString(q) > s.Cfg.MaxQuestion {
		return Result{}, ErrBadQuestion
	}
	rateKey := "ask-ip:" + ip
	rateLim := s.Cfg.IPLimit
	if in.GuideReply {
		rateKey = "ask-reply-ip:" + ip
		rateLim = s.Cfg.IPLimit * 3
	}
	if _, err := s.Rates.IncrRate(ctx, rateKey, s.Cfg.IPWindow, rateLim); err != nil {
		// Only a passed limit is "too many questions". A storage failure is
		// returned as it is, so the handler can answer 503.
		if errors.Is(err, store.ErrConflict) {
			return Result{Question: Redact(q), Page: CleanPage(in.Page)}, ErrRateLimited
		}
		return Result{Question: Redact(q), Page: CleanPage(in.Page)}, err
	}
	worst := s.worstCaseUnits()
	before, err := s.spentToday(ctx)
	if err != nil {
		return Result{Question: Redact(q), Page: CleanPage(in.Page)}, ErrUpstream
	}
	if s.budgetUnits() <= 0 || before+worst > s.budgetUnits() {
		return Result{Status: StatusDailyLimit, Question: Redact(q), Page: CleanPage(in.Page)}, nil
	}
	// Reserve the worst case first so concurrent requests cannot pass the ceiling.
	reserved, err := s.spend(ctx, worst)
	if err != nil {
		return Result{Question: Redact(q), Page: CleanPage(in.Page)}, ErrUpstream
	}
	if reserved > s.budgetUnits() {
		return Result{Status: StatusDailyLimit, Question: Redact(q), Page: CleanPage(in.Page)}, nil
	}

	msgs := []content{}
	hist := in.History
	if len(hist) > 3 {
		hist = hist[len(hist)-3:]
	}
	for _, t := range hist {
		hq := clip(strings.TrimSpace(t.Question), 500)
		ha := clip(strings.TrimSpace(t.Answer), 1500)
		if hq != "" {
			msgs = append(msgs, textContent("user", Redact(hq)))
		}
		if ha != "" {
			msgs = append(msgs, textContent("model", Redact(ha)))
		}
	}
	page := CleanPage(in.Page)
	pageName := CleanPageName(in.PageName)
	role := CleanRole(in.Role)
	controls := CleanControls(in.Controls)
	var ctxLines []string
	if page != "" {
		ctxLines = append(ctxLines, "Page: "+page)
	}
	if pageName != "" {
		ctxLines = append(ctxLines, "PageName: "+pageName)
	}
	if role != "" {
		ctxLines = append(ctxLines, "Role: "+role)
	}
	if len(controls) > 0 {
		var cs []string
		for _, c := range controls {
			cs = append(cs, c.ID+":"+c.State)
		}
		ctxLines = append(ctxLines, "Controls: "+strings.Join(cs, ", "))
	}
	if in.ActiveRecipe != "" && len(in.ActiveRecipe) <= 50 {
		ctxLines = append(ctxLines, "ActiveGuide: "+in.ActiveRecipe)
	}
	ctxLines = append(ctxLines, "Question: "+Redact(q))
	msgs = append(msgs, textContent("user", strings.Join(ctxLines, "\n")))

	base := Result{Question: Redact(q), Page: page}
	answer, usedUnits, meta, err := s.call(ctx, msgs)
	base.InputTokens, base.OutputTokens, base.CostUSD, base.Unknown = meta.In, meta.Out, meta.USD, meta.Unknown
	if err != nil {
		return base, err
	}
	_ = usedUnits
	base.Status, base.Answer = StatusOK, answer
	if (meta.Unknown || AnswerSaysUnsupported(answer)) && LooksLikeCapability(base.Question) {
		base.Unmet = true
		base.UnmetSummary = CapabilitySummary(base.Question)
		if !strings.Contains(strings.ToLower(base.Answer), "move quickly") {
			base.Answer = strings.TrimSpace(base.Answer + UnmetReply)
		}
	}
	recipe := ""
	modelMode := ""
	var params map[string]string
	if meta.Guide != nil {
		recipe = meta.Guide.Recipe
		modelMode = meta.Guide.Mode
		params = meta.Guide.Params
	}
	if recipe == "" || recipe == "none" {
		recipe = InferRecipeFallback(q)
	}
	if recipe != "" && recipe != "none" {
		base.Guide = CompileRecipe(recipe, InferMode(q, modelMode), params, pageName, role)
	}
	// When the guide already runs in Show or Do mode, the person has chosen,
	// so drop a closing "show you or do it for you?" question from the answer.
	if base.Guide != nil && (base.Guide.Mode == ModeShow || base.Guide.Mode == ModeDo) {
		base.Answer = StripModeChoiceQuestion(base.Answer)
	}
	return base, nil
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

var modelName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)

// call asks Gemini for one answer with generateContent:
// POST {base}/models/{model}:generateContent, key in the x-goog-api-key header.
// Errors never include the key, the URL or any question text.
// callMeta holds token counts and cost of one model call.
type callMeta struct {
	In, Out int
	USD     float64
	Unknown bool
	Guide   *ModelGuide
}

func (s *Service) call(ctx context.Context, msgs []content) (string, int, callMeta, error) {
	answer, units, meta, err := s.callOnce(ctx, msgs)
	if err != nil {
		return answer, units, meta, err
	}
	why := badLanguage(questionLanguage(msgs), answer)
	if why == "" {
		return answer, units, meta, nil
	}
	// One more try when the answer is in the wrong language or has letters
	// from another script. The retry is only used if it fixes the problem.
	retry := append([]content{}, msgs...)
	last := retry[len(retry)-1]
	parts := append([]part{}, last.Parts...)
	if len(parts) > 0 {
		parts[len(parts)-1].Text += "\n\n(Write the whole answer in the language of the question above, using only the Latin alphabet.)"
	}
	retry[len(retry)-1] = content{Role: last.Role, Parts: parts}
	a2, u2, m2, err2 := s.callOnce(ctx, retry)
	meta.In += m2.In
	meta.Out += m2.Out
	meta.USD += m2.USD
	if err2 == nil && a2 != "" && badLanguage(questionLanguage(msgs), a2) == "" {
		meta.Unknown = m2.Unknown
		if m2.Guide != nil && m2.Guide.Recipe != "" {
			meta.Guide = m2.Guide
		}
		return a2, units + u2, meta, nil
	}
	return answer, units + u2, meta, nil
}

// questionLanguage guesses the language of the latest question in the messages.
func questionLanguage(msgs []content) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "user" {
			continue
		}
		var b strings.Builder
		for _, p := range msgs[i].Parts {
			b.WriteString(p.Text)
		}
		t := b.String()
		if k := strings.LastIndex(t, "Question: "); k >= 0 {
			t = t[k+len("Question: "):]
		}
		return GuessLanguage(t)
	}
	return ""
}

// badLanguage reports why an answer does not match the question's language:
// "script" when it has letters outside the Latin alphabet, "language" when
// the question is in another language but the answer reads as English.
func badLanguage(qLang, answer string) string {
	plain := mdLink.ReplaceAllString(answer, "$1")
	for _, r := range plain {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return "script"
		}
	}
	switch qLang {
	case "af", "zu", "xh", "fr":
		if GuessLanguage(plain) == "en" {
			return "language"
		}
	}
	return ""
}

func (s *Service) callOnce(ctx context.Context, msgs []content) (string, int, callMeta, error) {
	var meta callMeta
	if !modelName.MatchString(s.Cfg.Model) {
		return "", 0, meta, ErrUpstream
	}
	body := map[string]any{
		"systemInstruction": textContent("", Rules+"\n\n# Knowledge\n\n"+Knowledge),
		"contents":          msgs,
		"generationConfig": map[string]any{
			"maxOutputTokens": s.Cfg.MaxOutputTok,
			// Flash-Lite thinks very little by default; keep it that way for speed and cost.
			"thinkingConfig": map[string]any{"thinkingLevel": "minimal"},
			// The model returns {"answer": ..., "known": ...} so the usage record
			// can tell when the knowledge did not cover the question.
			"responseMimeType": "application/json",
			"responseSchema": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					// The model names the question's language first, so the answer that
					// follows is written in that language.
					"language": map[string]any{"type": "STRING", "description": "The language the question is written in, as its English name, for example English, Afrikaans, Zulu, Xhosa or French."},
					"answer":   map[string]any{"type": "STRING", "description": "The full answer, written in the language named in language."},
					"known":    map[string]any{"type": "BOOLEAN"},
					"guide": map[string]any{
						"type": "OBJECT",
						"description": "Optional guided task plan. Leave recipe empty for informational questions.",
						"properties": map[string]any{
							"recipe": map[string]any{"type": "STRING", "enum": RecipeIDs},
							"mode":   map[string]any{"type": "STRING", "enum": []string{"ask", "show", "do"}},
							"params": map[string]any{
								"type": "OBJECT",
								"properties": map[string]any{
									"name":             map[string]any{"type": "STRING"},
									"business_name":    map[string]any{"type": "STRING"},
									"title":            map[string]any{"type": "STRING"},
									"role":             map[string]any{"type": "STRING"},
									"view_titles":      map[string]any{"type": "STRING"},
									"sign_titles":      map[string]any{"type": "STRING"},
									"expiry_days":      map[string]any{"type": "STRING"},
									"retention_months": map[string]any{"type": "STRING"},
									"invite_code":      map[string]any{"type": "STRING"},
								},
							},
						},
					},
				},
				"required":         []string{"language", "answer", "known"},
				"propertyOrdering": []string{"language", "answer", "known", "guide"},
			},
		},
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return "", 0, meta, ErrUpstream
	}
	ctx, cancel := context.WithTimeout(ctx, s.Cfg.Timeout)
	defer cancel()
	url := strings.TrimRight(s.Cfg.BaseURL, "/") + "/models/" + s.Cfg.Model + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return "", 0, meta, ErrUpstream
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", s.Cfg.APIKey)
	resp, err := s.Client.Do(req)
	if err != nil {
		return "", 0, meta, ErrUpstream
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", 0, meta, ErrUpstream
	}
	var out struct {
		Candidates []struct {
			Content      content `json:"content"`
			FinishReason string  `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Usage struct {
			PromptTokens     int `json:"promptTokenCount"`
			CandidatesTokens int `json:"candidatesTokenCount"`
			ThoughtsTokens   int `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", 0, meta, ErrUpstream
	}
	if out.PromptFeedback.BlockReason != "" || len(out.Candidates) == 0 {
		return "", 0, meta, ErrUpstream
	}
	c := out.Candidates[0]
	switch c.FinishReason {
	case "", "STOP", "MAX_TOKENS":
	default:
		// SAFETY, RECITATION, BLOCKLIST, PROHIBITED_CONTENT and others: no answer.
		return "", 0, meta, ErrUpstream
	}
	var sb strings.Builder
	for _, p := range c.Content.Parts {
		if !p.Thought {
			sb.WriteString(p.Text)
		}
	}
	text, known, guide := splitModelJSON(sb.String())
	meta.Unknown = !known
	meta.Guide = guide
	answer := FixLinkLabels(DropRepeatedBrackets(CleanAnswer(text, s.Cfg.MaxAnswer)))
	// Thinking tokens are billed as output tokens.
	outTokens := out.Usage.CandidatesTokens + out.Usage.ThoughtsTokens
	usd := float64(out.Usage.PromptTokens)*s.Cfg.InputUSDPerM/1e6 + float64(outTokens)*s.Cfg.OutputUSDPerM/1e6
	meta.In, meta.Out, meta.USD = out.Usage.PromptTokens, outTokens, usd
	if s.Usage != nil {
		s.Usage(out.Usage.PromptTokens, outTokens, usd)
	}
	if answer == "" {
		return "", 0, meta, ErrUpstream
	}
	return answer, int(usd/spendUnitUSD) + 1, meta, nil
}

// splitModelJSON reads the JSON reply {"answer": ..., "known": ...}. If the
// reply is not that JSON, the whole text is used as the answer and known is true.
func splitModelJSON(s string) (string, bool, *ModelGuide) {
	t := strings.TrimSpace(s)
	fence := "```"
	if strings.HasPrefix(t, fence) {
		t = strings.TrimPrefix(t, fence+"json")
		t = strings.TrimPrefix(t, fence)
		t = strings.TrimSuffix(strings.TrimSpace(t), fence)
		t = strings.TrimSpace(t)
	}
	if strings.HasPrefix(t, "{") {
		var v struct {
			Answer *string     `json:"answer"`
			Known  *bool       `json:"known"`
			Guide  *ModelGuide `json:"guide"`
		}
		if err := json.Unmarshal([]byte(t), &v); err == nil && v.Answer != nil {
			known := v.Known == nil || *v.Known
			return *v.Answer, known, v.Guide
		}
	}
	return s, true, nil
}


// CleanAnswer removes control characters and em dashes and limits length.
func CleanAnswer(s string, max int) string {
	s = strings.ReplaceAll(s, "\u2014", ", ")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		r := []rune(s)
		cut := string(r[:max])
		if i := strings.LastIndexAny(cut, ".!?\n"); i > max/2 {
			cut = cut[:i+1]
		}
		s = strings.TrimSpace(cut)
	}
	return s
}

var mdLink = regexp.MustCompile(`\[([^\]\n]{1,120})\]\((https://(?:www\.)?signing\.co\.za)?(/[A-Za-z0-9/_.#-]*)\)`)

// pageNames maps public pages to the label a link to them should carry.
var pageNames = []struct {
	prefix string
	label  string
	words  []string
}{
	{"/", "Home", []string{"home"}},
	{"/features", "Features", []string{"feature"}},
	{"/docs", "API docs", []string{"api", "doc", "developer"}},
	{"/whitepaper", "Whitepaper", []string{"whitepaper"}},
	{"/help/enable-2fa", "How to turn on 2FA", []string{"2fa", "two-factor", "two factor", "authenticator", "recovery"}},
	{"/help/roles", "Roles explained", []string{"role"}},
	{"/signup", "Sign up", []string{"sign up", "sign-up", "signup", "account", "inscri", "registr"}},
	{"/login", "Sign in", []string{"sign in", "sign-in", "signin", "login", "log in", "magic"}},
	{"/app/security", "Security", []string{"security"}},
	{"/app/profile", "Profile", []string{"profile"}},
	{"/app", "Your dashboard", []string{"dashboard", "app"}},
}

// FixLinkLabels renames a link whose label names a different page from the one
// it opens, for example [Specimen](https://signing.co.za/features) becomes
// [Features](https://signing.co.za/features). Links to signing or preview
// links are turned into plain text.
func FixLinkLabels(s string) string {
	return mdLink.ReplaceAllStringFunc(s, func(m string) string {
		g := mdLink.FindStringSubmatch(m)
		label, host, path := g[1], g[2], g[3]
		if strings.HasPrefix(path, "/s/") || strings.HasPrefix(path, "/p/") {
			return label
		}
		clean := strings.TrimRight(path, "/")
		if clean == "" {
			clean = "/"
		}
		for _, p := range pageNames {
			if p.prefix != clean {
				continue
			}
			low := strings.ToLower(label)
			for _, w := range p.words {
				if strings.Contains(low, w) {
					return m
				}
			}
			return "[" + p.label + "](" + host + path + ")"
		}
		return m
	})
}

var repeatedBracket = regexp.MustCompile(`(?i)\b([\p{L}][\p{L} -]{1,60}?)\s*\(\s*([\p{L}][\p{L} -]{1,60}?)\s*\)`)

// DropRepeatedBrackets removes a bracketed repeat of the words just before it,
// for example "Two-factor authentication (two-factor authentication)" becomes
// "Two-factor authentication".
func DropRepeatedBrackets(s string) string {
	return repeatedBracket.ReplaceAllStringFunc(s, func(m string) string {
		g := repeatedBracket.FindStringSubmatch(m)
		if strings.EqualFold(strings.TrimSpace(g[1]), strings.TrimSpace(g[2])) {
			return g[1]
		}
		return m
	})
}
