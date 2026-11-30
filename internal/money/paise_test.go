package money

import "testing"

func TestParsePaise(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{in: "0", want: 0},
		{in: "0.00", want: 0},
		{in: "1,234.56", want: 123456},
		{in: "12,34,567.89", want: 123456789},
		{in: "500", want: 50000},
		{in: "42.5", want: 4250},
		{in: "₹ 1,050.05", want: 105005},
		{in: "INR 99.90", want: 9990},
		{in: "-250.75", want: -25075},
		{in: "1,500.00 Cr", want: 150000},
		{in: ".50", want: 50},
		{in: "10.000", want: 1000},
		{in: "", wantErr: true},
		{in: "abc", wantErr: true},
		{in: "1.2.3", wantErr: true},
		{in: "10.123", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParsePaise(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParsePaise(%q): expected error, got %d", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParsePaise(%q): unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParsePaise(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestFormatINR(t *testing.T) {
	if got := FormatINR(123456); got != "1234.56" {
		t.Fatalf("got %q, want 1234.56", got)
	}
	if got := FormatINR(-50); got != "-0.50" {
		t.Fatalf("got %q, want -0.50", got)
	}
}
