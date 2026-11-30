package categorizer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ledger/internal/model"
	"ledger/internal/money"
)

const defaultGeminiModel = "gemini-2.5-flash"

// MerchantClassifier classifies a batch of cleaned merchant strings into known category names.
type MerchantClassifier interface {
	ClassifyMerchants(ctx context.Context, merchants []string, categories []string) (map[string]string, error)
}

// GeminiClient calls the Gemini generateContent REST API using net/http.
type GeminiClient struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
}

// NewGeminiClient constructs a GeminiClient. If model is empty, it defaults to gemini-2.5-flash.
func NewGeminiClient(apiKey, modelName string) *GeminiClient {
	if strings.TrimSpace(modelName) == "" {
		modelName = defaultGeminiModel
	}
	return &GeminiClient{
		APIKey:  strings.TrimSpace(apiKey),
		Model:   strings.TrimSpace(modelName),
		BaseURL: "https://generativelanguage.googleapis.com/v1beta",
		HTTPClient: &http.Client{
			Timeout: 45 * time.Second,
		},
	}
}

// Configured reports whether an API key is set.
func (c *GeminiClient) Configured() bool {
	return c != nil && c.APIKey != ""
}

type geminiRequest struct {
	Contents         []geminiContent        `json:"contents"`
	GenerationConfig geminiGenerationConfig `json:"generationConfig"`
}

type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiGenerationConfig struct {
	Temperature      float64 `json:"temperature"`
	ResponseMimeType string  `json:"responseMimeType,omitempty"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type merchantBatchPayload struct {
	Mappings []struct {
		Merchant string `json:"merchant"`
		Category string `json:"category"`
	} `json:"mappings"`
}

// ClassifyMerchants sends ONLY cleaned merchant names (no account numbers, balances,
// or personal info) and the allowed categories to Gemini, requesting JSON output.
func (c *GeminiClient) ClassifyMerchants(ctx context.Context, merchants []string, categories []string) (map[string]string, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("gemini api key is not configured")
	}
	if len(merchants) == 0 {
		return map[string]string{}, nil
	}

	inputJSON, _ := json.Marshal(struct {
		AllowedCategories []string `json:"allowed_categories"`
		Merchants         []string `json:"merchants"`
	}{
		AllowedCategories: categories,
		Merchants:         merchants,
	})

	prompt := fmt.Sprintf(`Classify each Indian bank transaction merchant name into exactly one category from allowed_categories.
Return valid JSON matching: {"mappings":[{"merchant":"<exact input merchant>","category":"<exact category from allowed_categories>"}]}.
Use "Uncategorized" only if no category fits.

Input:
%s`, string(inputJSON))

	rawText, err := c.generateJSON(ctx, prompt)
	if err != nil {
		return nil, err
	}

	var parsed merchantBatchPayload
	if err := json.Unmarshal([]byte(stripMarkdownFences(rawText)), &parsed); err != nil {
		return nil, fmt.Errorf("decode gemini classification json: %w", err)
	}

	out := make(map[string]string, len(parsed.Mappings))
	for _, m := range parsed.Mappings {
		out[m.Merchant] = m.Category
	}
	return out, nil
}

// ParsePDFTextFallback parses extracted PDF text ONLY when deterministic bank parsers fail.
func (c *GeminiClient) ParsePDFTextFallback(ctx context.Context, bankHint, text string) (string, []model.ParsedTransaction, error) {
	if !c.Configured() {
		return "", nil, fmt.Errorf("gemini api key is not configured for PDF fallback")
	}

	prompt := fmt.Sprintf(`Extract bank transactions from the following statement text (bank hint: %q).
Return valid JSON matching:
{"bank":"<bank name>","transactions":[{"date":"YYYY-MM-DD","description":"<narration>","amount":"<decimal string e.g. 1234.56>","type":"debit|credit","balance":"<closing balance decimal string>"}]}

Statement text:
%s`, bankHint, text)

	rawText, err := c.generateJSON(ctx, prompt)
	if err != nil {
		return "", nil, err
	}

	var payload struct {
		Bank         string `json:"bank"`
		Transactions []struct {
			Date        string `json:"date"`
			Description string `json:"description"`
			Amount      string `json:"amount"`
			Type        string `json:"type"`
			Balance     string `json:"balance"`
		} `json:"transactions"`
	}
	if err := json.Unmarshal([]byte(stripMarkdownFences(rawText)), &payload); err != nil {
		return "", nil, fmt.Errorf("decode gemini pdf fallback json: %w", err)
	}

	txs := make([]model.ParsedTransaction, 0, len(payload.Transactions))
	for _, item := range payload.Transactions {
		d, err := time.Parse("2006-01-02", strings.TrimSpace(item.Date))
		if err != nil {
			continue
		}
		amt, err := money.ParsePaise(item.Amount)
		if err != nil || amt <= 0 {
			continue
		}
		bal, err := money.ParsePaise(item.Balance)
		if err != nil {
			bal = 0
		}
		txType := model.TxDebit
		if strings.EqualFold(strings.TrimSpace(item.Type), "credit") {
			txType = model.TxCredit
		}
		txs = append(txs, model.ParsedTransaction{
			Date:        d,
			Description: strings.TrimSpace(item.Description),
			Amount:      amt,
			Type:        txType,
			Balance:     bal,
		})
	}
	return payload.Bank, txs, nil
}

func (c *GeminiClient) generateJSON(ctx context.Context, prompt string) (string, error) {
	reqBody := geminiRequest{
		Contents: []geminiContent{
			{Parts: []geminiPart{{Text: prompt}}},
		},
		GenerationConfig: geminiGenerationConfig{
			Temperature:      0,
			ResponseMimeType: "application/json",
		},
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshal gemini request: %w", err)
	}

	endpoint := fmt.Sprintf("%s/models/%s:generateContent?key=%s", strings.TrimRight(c.BaseURL, "/"), c.Model, c.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("create gemini request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call gemini api: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read gemini response: %w", err)
	}

	var gResp geminiResponse
	if err := json.Unmarshal(respBytes, &gResp); err != nil {
		return "", fmt.Errorf("decode gemini response (status %d): %w", resp.StatusCode, err)
	}
	if gResp.Error != nil {
		return "", fmt.Errorf("gemini api error %d: %s", gResp.Error.Code, gResp.Error.Message)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("gemini api status %d", resp.StatusCode)
	}
	if len(gResp.Candidates) == 0 || len(gResp.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini returned empty candidates")
	}
	return gResp.Candidates[0].Content.Parts[0].Text, nil
}

func stripMarkdownFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}
