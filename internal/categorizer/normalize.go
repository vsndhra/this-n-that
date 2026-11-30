package categorizer

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	vpaRe         = regexp.MustCompile(`(?i)\b[a-z0-9._-]+@[a-z0-9]+\b`)
	ifscRe        = regexp.MustCompile(`(?i)\b[A-Z]{4}0[A-Z0-9]{6}\b`)
	maskedCardRe  = regexp.MustCompile(`(?i)\b\d{4,6}[xX*]{4,8}\d{2,4}\b`)
	longDigitsRe  = regexp.MustCompile(`\b\d{5,}\b`)
	alnumRefRe    = regexp.MustCompile(`(?i)\b(?:ref|txn|utr|rrn|sip|ord|order|inv|chq|upi)[a-z0-9-]*\d{3,}\b`)
	nonWordRe     = regexp.MustCompile(`[^a-zA-Z0-9\s&'.-]+`)
	multiSpaceRe  = regexp.MustCompile(`\s+`)
	trailingLocRe = regexp.MustCompile(`(?i)\s+(?:BLR|BENGALURU|BANGALORE|MUM|MUMBAI|DEL|DELHI|HYD|HYDERABAD|CHE|CHENNAI|PNQ|PUNE|GGN|GURUGRAM|NOIDA|IN)$`)
)

// NormalizeMerchant extracts a privacy-safe, canonical merchant name from a raw
// bank narration (e.g. "UPI-SWIGGY-SWIGGY@ICICI-HDFC0000123-600123456789-FOOD" -> "Swiggy").
// Account numbers, VPAs, IFSC codes, card masks, and long numeric references are stripped.
func NormalizeMerchant(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "Unknown"
	}

	upper := strings.ToUpper(s)

	// Fast path for structured UPI narrations: UPI-MERCHANT-... or UPI/MERCHANT/...
	if strings.HasPrefix(upper, "UPI-") || strings.HasPrefix(upper, "UPI/") {
		if m := extractUPIMerchant(s); m != "" {
			return sanitizeAndTitle(m)
		}
	}

	// Structured NEFT / IMPS / RTGS / ACH / NACH / POS prefixes.
	for _, prefix := range []string{
		"NEFT CR-", "NEFT DR-", "NEFT-", "NEFT/",
		"IMPS-", "IMPS/", "MMT/IMPS/",
		"RTGS-", "RTGS/",
		"ACH D-", "ACH C-", "NACH-", "ECS-",
		"BIL/INFT/", "BIL/ONL/",
	} {
		if strings.HasPrefix(upper, prefix) {
			rest := s[len(prefix):]
			if m := firstMeaningfulSegment(rest); m != "" {
				return sanitizeAndTitle(m)
			}
		}
	}

	if strings.HasPrefix(upper, "POS ") || strings.HasPrefix(upper, "ECOM ") || strings.HasPrefix(upper, "ATM ") {
		cleaned := sanitizeAndTitle(s[4:])
		if cleaned != "" {
			return cleaned
		}
	}

	cleaned := sanitizeAndTitle(s)
	if cleaned == "" {
		return "Unknown"
	}
	return cleaned
}

func extractUPIMerchant(s string) string {
	sep := "-"
	if strings.Count(s, "/") > strings.Count(s, "-") {
		sep = "/"
	}
	parts := strings.Split(s, sep)
	// Skip leading "UPI" and optional sub-markers like "P2M", "P2A", "DR", "CR".
	for i := 1; i < len(parts); i++ {
		seg := strings.TrimSpace(parts[i])
		if seg == "" {
			continue
		}
		up := strings.ToUpper(seg)
		if up == "P2M" || up == "P2A" || up == "DR" || up == "CR" || up == "UPI" {
			continue
		}
		if vpaRe.MatchString(seg) || ifscRe.MatchString(seg) || isAllDigits(seg) {
			continue
		}
		return seg
	}
	return ""
}

func firstMeaningfulSegment(s string) string {
	sep := "-"
	if strings.Count(s, "/") > strings.Count(s, "-") {
		sep = "/"
	}
	for _, part := range strings.Split(s, sep) {
		seg := strings.TrimSpace(part)
		if seg == "" || isAllDigits(seg) || ifscRe.MatchString(seg) || vpaRe.MatchString(seg) {
			continue
		}
		return seg
	}
	return s
}

func sanitizeAndTitle(s string) string {
	s = vpaRe.ReplaceAllString(s, " ")
	s = ifscRe.ReplaceAllString(s, " ")
	s = maskedCardRe.ReplaceAllString(s, " ")
	s = alnumRefRe.ReplaceAllString(s, " ")
	s = longDigitsRe.ReplaceAllString(s, " ")
	s = nonWordRe.ReplaceAllString(s, " ")
	s = multiSpaceRe.ReplaceAllString(strings.TrimSpace(s), " ")
	s = trailingLocRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}

	words := strings.Fields(s)
	if len(words) > 5 {
		words = words[:5]
	}
	for i, w := range words {
		words[i] = titleWord(w)
	}
	return strings.Join(words, " ")
}

func titleWord(w string) string {
	if len(w) == 0 {
		return w
	}
	runes := []rune(strings.ToLower(w))
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
