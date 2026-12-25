package ask

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
		c.Model = "gpt-6-luna"
	}
	if c.BaseURL == "" {
		c.BaseURL = "https://api.openai.com/v1"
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
		c.InputUSDPerM = 0.10
	}
	if c.OutputUSDPerM == 0 {
		c.OutputUSDPerM = 0.50
	}
	if c.MaxQuestion == 0 {
		c.MaxQuestion = 500
	}
	if c.MaxAnswer == 0 {
		c.MaxAnswer = 1500
	}
	if c.MaxOutputTok == 0 {
		c.MaxOutputTok = 500
	}
}

type Service struct {
	Cfg    Config
	Rates  RateStore
	Client *http.Client
	Now    func() time.Time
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
	Question string `json:"question"`
	History  []Turn `json:"history"`
	Page     string `json:"page"`
}

type Result struct {
	Status string `json:"status"`
	Answer string `json:"answer,omitempty"`
}

type inputMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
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
	if _, err := s.Rates.IncrRate(ctx, "ask-ip:"+ip, s.Cfg.IPWindow, s.Cfg.IPLimit); err != nil {
		return Result{}, ErrRateLimited
	}
	worst := s.worstCaseUnits()
	before, err := s.spentToday(ctx)
	if err != nil {
		return Result{}, ErrUpstream
	}
	if s.budgetUnits() <= 0 || before+worst > s.budgetUnits() {
		return Result{Status: StatusDailyLimit}, nil
	}
	// Reserve the worst case first so concurrent requests cannot pass the ceiling.
	reserved, err := s.spend(ctx, worst)
	if err != nil {
		return Result{}, ErrUpstream
	}
	if reserved > s.budgetUnits() {
		return Result{Status: StatusDailyLimit}, nil
	}

	msgs := []inputMessage{}
	hist := in.History
	if len(hist) > 3 {
		hist = hist[len(hist)-3:]
	}
	for _, t := range hist {
		hq := clip(strings.TrimSpace(t.Question), 500)
		ha := clip(strings.TrimSpace(t.Answer), 1500)
		if hq != "" {
			msgs = append(msgs, inputMessage{Role: "user", Content: Redact(hq)})
		}
		if ha != "" {
			msgs = append(msgs, inputMessage{Role: "assistant", Content: Redact(ha)})
		}
	}
	page := CleanPage(in.Page)
	user := "Question: " + Redact(q)
	if page != "" {
		user = "Page: " + page + "\n" + user
	}
	msgs = append(msgs, inputMessage{Role: "user", Content: user})

	answer, usedUnits, err := s.call(ctx, msgs)
	if err != nil {
		return Result{}, err
	}
	// Settle the reservation: the worst case is already counted, which keeps the
	// ceiling hard. usedUnits is kept for future tuning only.
	_ = usedUnits
	return Result{Status: StatusOK, Answer: answer}, nil
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

func (s *Service) call(ctx context.Context, msgs []inputMessage) (string, int, error) {
	body := map[string]any{
		"model":             s.Cfg.Model,
		"instructions":      Rules + "\n\n# Knowledge\n\n" + Knowledge,
		"input":             msgs,
		"store":             false,
		"max_output_tokens": s.Cfg.MaxOutputTok,
		"reasoning":         map[string]string{"effort": "none"},
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return "", 0, ErrUpstream
	}
	ctx, cancel := context.WithTimeout(ctx, s.Cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.Cfg.BaseURL, "/")+"/responses", bytes.NewReader(buf))
	if err != nil {
		return "", 0, ErrUpstream
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.Cfg.APIKey)
	resp, err := s.Client.Do(req)
	if err != nil {
		return "", 0, ErrUpstream
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", 0, ErrUpstream
	}
	var out struct {
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", 0, ErrUpstream
	}
	var sb strings.Builder
	for _, o := range out.Output {
		if o.Type != "message" {
			continue
		}
		for _, c := range o.Content {
			if c.Type == "output_text" {
				sb.WriteString(c.Text)
			}
		}
	}
	answer := CleanAnswer(sb.String(), s.Cfg.MaxAnswer)
	if answer == "" {
		return "", 0, ErrUpstream
	}
	usd := float64(out.Usage.InputTokens)*s.Cfg.InputUSDPerM/1e6 + float64(out.Usage.OutputTokens)*s.Cfg.OutputUSDPerM/1e6
	return answer, int(usd/spendUnitUSD) + 1, nil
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

var _ = fmt.Sprintf
