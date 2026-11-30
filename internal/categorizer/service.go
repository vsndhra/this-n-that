package categorizer

import (
	"context"
	"log/slog"
	"strings"

	"ledger/internal/db"
	"ledger/internal/model"
)

const (
	defaultBatchSize = 75 // within 50..100 merchants per Gemini call
)

// Service normalizes transaction merchants, looks up cached rules in merchant_rules,
// and calls the LLM classifier in batches of 50-100 only for unseen merchants.
type Service struct {
	store      db.Store
	classifier MerchantClassifier
	batchSize  int
	logger     *slog.Logger
}

// NewService creates a categorization Service. classifier may be nil (offline mode).
func NewService(store db.Store, classifier MerchantClassifier, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:      store,
		classifier: classifier,
		batchSize:  defaultBatchSize,
		logger:     logger,
	}
}

// CategorizationStats summarizes how transactions were resolved.
type CategorizationStats struct {
	RuleHits       int
	LLMClassified  int
	LLMBatches     int
	Uncategorized  int
}

// PrepareAndCategorize normalizes descriptions, resolves known rules from merchant_rules,
// classifies unseen merchants via Gemini in batches of 50-100, and saves new rules.
func (s *Service) PrepareAndCategorize(ctx context.Context, parsed []model.ParsedTransaction) ([]db.TxToInsert, CategorizationStats, error) {
	var stats CategorizationStats

	cats, err := s.store.ListCategories(ctx)
	if err != nil {
		return nil, stats, err
	}

	catNameToID := make(map[string]int64, len(cats))
	catNames := make([]string, 0, len(cats))
	var uncategorizedID *int64
	for _, c := range cats {
		catNameToID[strings.ToLower(c.Name)] = c.ID
		catNames = append(catNames, c.Name)
		if strings.EqualFold(c.Name, "Uncategorized") {
			id := c.ID
			uncategorizedID = &id
		}
	}

	// 1. Normalize descriptions first and collect unique merchants.
	merchants := make([]string, len(parsed))
	uniqueSet := make(map[string]struct{})
	var uniqueMerchants []string
	for i, tx := range parsed {
		m := NormalizeMerchant(tx.Description)
		merchants[i] = m
		if _, ok := uniqueSet[m]; !ok {
			uniqueSet[m] = struct{}{}
			uniqueMerchants = append(uniqueMerchants, m)
		}
	}

	// 2. Check merchant_rules cache before calling LLM.
	rulesMap, err := s.store.GetMerchantRules(ctx, uniqueMerchants)
	if err != nil {
		return nil, stats, err
	}

	var unseen []string
	for _, m := range uniqueMerchants {
		if _, ok := rulesMap[m]; !ok {
			unseen = append(unseen, m)
		}
	}

	// 3. Call Gemini only for unseen merchants in batches of 50..100, saving rules back.
	if len(unseen) > 0 && s.classifier != nil {
		if gc, ok := s.classifier.(*GeminiClient); !ok || gc.Configured() {
			var newRules []model.MerchantRule
			for start := 0; start < len(unseen); start += s.batchSize {
				end := start + s.batchSize
				if end > len(unseen) {
					end = len(unseen)
				}
				batch := unseen[start:end]
				stats.LLMBatches++

				classified, err := s.classifier.ClassifyMerchants(ctx, batch, catNames)
				if err != nil {
					s.logger.Warn("gemini batch classification failed, falling back to Uncategorized",
						"batch_size", len(batch), "error", err)
					continue
				}

				for _, m := range batch {
					catName, ok := classified[m]
					if !ok {
						continue
					}
					catID, ok := catNameToID[strings.ToLower(strings.TrimSpace(catName))]
					if !ok {
						continue
					}
					rulesMap[m] = catID
					stats.LLMClassified++
					newRules = append(newRules, model.MerchantRule{
						NormalizedMerchant: m,
						CategoryID:         catID,
						Source:             model.SourceLLM,
					})
				}
			}

			if len(newRules) > 0 {
				if err := s.store.UpsertMerchantRules(ctx, newRules); err != nil {
					return nil, stats, err
				}
			}
		}
	}

	// 4. Attach resolved category IDs to transactions.
	out := make([]db.TxToInsert, len(parsed))
	for i, tx := range parsed {
		m := merchants[i]
		var catID *int64
		if id, ok := rulesMap[m]; ok {
			idCopy := id
			catID = &idCopy
			stats.RuleHits++
		} else {
			catID = uncategorizedID
			stats.Uncategorized++
		}
		out[i] = db.TxToInsert{
			ParsedTransaction:  tx,
			NormalizedMerchant: m,
			CategoryID:         catID,
		}
	}

	return out, stats, nil
}
