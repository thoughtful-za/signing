package security

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/ask"
)

const (
	aiSpendUnitUSD    = 0.0001
	aiSecurityShare   = 0.20
	aiPublicReserve   = 0.50
	aiMaxOutputTokens = 800
	MaxChecksPerDay   = 40
)

// AIConfig reuses the answers-box Gemini settings.
type AIConfig struct {
	APIKey         string
	Model          string
	BaseURL        string
	Timeout        time.Duration
	DailyBudgetUSD float64
	InputUSDPerM   float64
	OutputUSDPerM  float64
}

type AIService struct {
	Cfg   AIConfig
	Rates ask.RateStore
	HTTP  *http.Client
	Now   func() time.Time
}

func NewAIService(cfg AIConfig, rates ask.RateStore) *AIService {
	if cfg.Model == "" {
		cfg.Model = ask.DefaultModel
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = ask.DefaultBaseURL
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 12 * time.Second
	}
	if cfg.Timeout > 18*time.Second {
		cfg.Timeout = 18 * time.Second
	}
	if cfg.InputUSDPerM <= 0 {
		cfg.InputUSDPerM = ask.DefaultInputUSDPerM
	}
	if cfg.OutputUSDPerM <= 0 {
		cfg.OutputUSDPerM = ask.DefaultOutputUSDPerM
	}
	return &AIService{
		Cfg:   cfg,
		Rates: rates,
		HTTP:  &http.Client{Timeout: cfg.Timeout},
		Now:   time.Now,
	}
}

func (a *AIService) Configured() bool {
	return a != nil && strings.TrimSpace(a.Cfg.APIKey) != "" && a.Cfg.DailyBudgetUSD > 0
}

type modelFinding struct {
	Block       string `json:"block"`
	Value       string `json:"value"`
	Usual       string `json:"usual"`
	Why         string `json:"why"`
	Surrounding string `json:"surrounding"`
}

type modelResult struct {
	OutOfLine bool           `json:"outOfLine"`
	Summary   string         `json:"summary"`
	Findings  []modelFinding `json:"findings"`
}

func (a *AIService) dayKeyShared() string {
	return "ask-spend:" + a.Now().UTC().Format("2006-01-02")
}

func (a *AIService) dayKeySecurity() string {
	return "security-ai-spend:" + a.Now().UTC().Format("2006-01-02")
}

func (a *AIService) peek(ctx context.Context, key string) (int, error) {
	if a.Rates == nil {
		return 0, nil
	}
	if p, ok := a.Rates.(interface {
		PeekRate(ctx context.Context, key string) (int, error)
	}); ok {
		return p.PeekRate(ctx, key)
	}
	return 0, nil
}

func (a *AIService) addSpend(ctx context.Context, key string, units int) (int, error) {
	if a.Rates == nil {
		return units, nil
	}
	n := 0
	var err error
	for i := 0; i < units; i++ {
		n, err = a.Rates.IncrRate(ctx, key, 48*time.Hour, 1_000_000_000)
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func (a *AIService) reserveBudget(ctx context.Context, promptChars int) (bool, error) {
	totalBudgetUnits := int(a.Cfg.DailyBudgetUSD/aiSpendUnitUSD + 0.5)
	shareUnits := int(a.Cfg.DailyBudgetUSD*aiSecurityShare/aiSpendUnitUSD + 0.5)
	publicReserveUnits := int(a.Cfg.DailyBudgetUSD*aiPublicReserve/aiSpendUnitUSD + 0.5)
	if totalBudgetUnits <= 0 || shareUnits <= 0 {
		return false, nil
	}
	inputTokens := float64(promptChars)/3.0 + 400
	usd := inputTokens*a.Cfg.InputUSDPerM/1e6 + float64(aiMaxOutputTokens)*a.Cfg.OutputUSDPerM/1e6
	worst := int(usd/aiSpendUnitUSD) + 1
	if worst < 1 {
		worst = 1
	}
	secSpent, err := a.peek(ctx, a.dayKeySecurity())
	if err != nil {
		return false, err
	}
	sharedSpent, err := a.peek(ctx, a.dayKeyShared())
	if err != nil {
		return false, err
	}
	if secSpent+worst > shareUnits {
		return false, nil
	}
	if sharedSpent+worst > totalBudgetUnits-publicReserveUnits {
		return false, nil
	}
	newSec, err := a.addSpend(ctx, a.dayKeySecurity(), worst)
	if err != nil {
		return false, err
	}
	if newSec > shareUnits {
		return false, nil
	}
	newShared, err := a.addSpend(ctx, a.dayKeyShared(), worst)
	if err != nil {
		return false, err
	}
	if newShared > totalBudgetUnits-publicReserveUnits {
		return false, nil
	}
	return true, nil
}

func (a *AIService) Review(ctx context.Context, sysPrompt, userPrompt string) (modelResult, error) {
	var zero modelResult
	if !a.Configured() {
		return zero, fmt.Errorf("ai unavailable")
	}
	ok, err := a.reserveBudget(ctx, len(sysPrompt)+len(userPrompt))
	if err != nil {
		return zero, err
	}
	if !ok {
		return zero, fmt.Errorf("over budget")
	}
	body := map[string]any{
		"systemInstruction": map[string]any{"parts": []map[string]string{{"text": sysPrompt}}},
		"contents": []map[string]any{{
			"role":  "user",
			"parts": []map[string]string{{"text": userPrompt}},
		}},
		"generationConfig": map[string]any{
			"maxOutputTokens":  aiMaxOutputTokens,
			"thinkingConfig":   map[string]any{"thinkingLevel": "minimal"},
			"responseMimeType": "application/json",
		},
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return zero, err
	}
	ctx, cancel := context.WithTimeout(ctx, a.Cfg.Timeout)
	defer cancel()
	url := strings.TrimRight(a.Cfg.BaseURL, "/") + "/models/" + a.Cfg.Model + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return zero, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", a.Cfg.APIKey)
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("ai unavailable")
	}
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return zero, fmt.Errorf("ai unavailable")
	}
	var result modelResult
	if err := json.Unmarshal([]byte(out.Candidates[0].Content.Parts[0].Text), &result); err != nil {
		return zero, err
	}
	return result, nil
}
