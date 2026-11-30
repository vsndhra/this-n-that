package money

import (
	"fmt"
	"strings"
)

// ParsePaise parses a monetary string (e.g. "1,234.56", "₹500", "-42.5") into
// integer paise using exact integer arithmetic without floating-point numbers.
func ParsePaise(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty amount")
	}

	// Strip common currency symbols and Indian accounting suffixes.
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "₹", "")
	s = strings.TrimSpace(s)

	for _, prefix := range []string{"INR", "Rs.", "Rs", "RS.", "RS"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
			break
		}
	}

	negative := false
	if strings.HasPrefix(s, "-") {
		negative = true
		s = strings.TrimSpace(strings.TrimPrefix(s, "-"))
	} else if strings.HasPrefix(s, "+") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "+"))
	}

	// Handle trailing (Cr)/(Dr) or Cr/Dr markers occasionally found in Indian statements.
	upper := strings.ToUpper(s)
	switch {
	case strings.HasSuffix(upper, "(DR)"):
		s = strings.TrimSpace(s[:len(s)-4])
	case strings.HasSuffix(upper, "(CR)"):
		s = strings.TrimSpace(s[:len(s)-4])
	case strings.HasSuffix(upper, "DR"):
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(upper, "CR"):
		s = strings.TrimSpace(s[:len(s)-2])
	}

	if s == "" {
		return 0, fmt.Errorf("invalid amount %q", raw)
	}

	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("invalid amount %q: multiple decimal points", raw)
	}

	wholeStr := parts[0]
	if wholeStr == "" {
		wholeStr = "0"
	}
	var whole int64
	for i := 0; i < len(wholeStr); i++ {
		c := wholeStr[i]
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid amount %q", raw)
		}
		whole = whole*10 + int64(c-'0')
	}

	var frac int64
	if len(parts) == 2 {
		fracStr := parts[1]
		if len(fracStr) > 2 {
			// Ensure remaining fractional digits are zeros or reject loss of precision.
			for i := 2; i < len(fracStr); i++ {
				if fracStr[i] != '0' {
					return 0, fmt.Errorf("amount %q has sub-paise precision", raw)
				}
			}
			fracStr = fracStr[:2]
		}
		for i := 0; i < len(fracStr); i++ {
			c := fracStr[i]
			if c < '0' || c > '9' {
				return 0, fmt.Errorf("invalid amount %q", raw)
			}
		}
		switch len(fracStr) {
		case 0:
			frac = 0
		case 1:
			frac = int64(fracStr[0]-'0') * 10
		case 2:
			frac = int64(fracStr[0]-'0')*10 + int64(fracStr[1]-'0')
		}
	}

	paise := whole*100 + frac
	if negative {
		paise = -paise
	}
	return paise, nil
}

// FormatINR formats integer paise as an exact decimal string (e.g. 12345 -> "123.45").
func FormatINR(paise int64) string {
	sign := ""
	if paise < 0 {
		sign = "-"
		paise = -paise
	}
	return fmt.Sprintf("%s%d.%02d", sign, paise/100, paise%100)
}
