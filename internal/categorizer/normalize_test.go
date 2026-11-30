package categorizer

import "testing"

func TestNormalizeMerchant(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{
			raw:  "UPI-SWIGGY-SWIGGY@ICICI-HDFC0000123-600123456789-FOOD ORDER",
			want: "Swiggy",
		},
		{
			raw:  "UPI/ZOMATO/9876543210/ORDER",
			want: "Zomato",
		},
		{
			raw:  "UPI-P2M-ZEPTO MARKETPLACE-ZEPTO@AXISBANK-UTIB0000456-600234567890",
			want: "Zepto Marketplace",
		},
		{
			raw:  "POS 411111XXXXXX1111 BLUE TOKAI COFFEE BLR",
			want: "Blue Tokai Coffee",
		},
		{
			raw:  "NEFT CR-ACME TECH PVT LTD-SALARY JAN 2026-REF998877",
			want: "Acme Tech Pvt Ltd",
		},
		{
			raw:  "ACH D-HDFC MUTUAL FUND-SIP12345",
			want: "Hdfc Mutual Fund",
		},
	}

	for _, tc := range tests {
		got := NormalizeMerchant(tc.raw)
		if got != tc.want {
			t.Errorf("NormalizeMerchant(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
