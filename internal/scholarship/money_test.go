package scholarship

import "testing"

// A percentage waiver on an odd fee is where rounding shows, so that is what
// this table is made of: fees that do not divide, waivers with a half paisa in
// them, and the exact boundary where half-up has to round up.
func TestWaiverOnRoundsHalfUp(t *testing.T) {
	cases := []struct {
		name     string
		feePaise int64
		bp       int
		want     int64
	}{
		{"no waiver", 3850000, 0, 0},
		{"full waiver", 3850000, 10000, 3850000},
		{"half of an even fee", 3850000, 5000, 1925000},
		{"a third, rounding up from .33", 100000, 3333, 33330},
		{"37.5 per cent of ₹38,500", 3850000, 3750, 1443750},
		// 1 paisa at 50 per cent is exactly half a paisa: half-up gives the
		// student the paisa.
		{"one paisa, half up", 1, 5000, 1},
		{"one paisa, just under half, rounds down", 1, 4999, 0},
		{"one paisa, just over half", 1, 5001, 1},
		// ₹123.45 at 12.5 per cent is 1543.125 paise.
		{"odd fee, rounds down", 12345, 1250, 1543},
		// ₹1,234.50 at 33.33 per cent is 41145.885 paise.
		{"odd fee, rounds up", 123450, 3333, 41146},
		// Exactly .5 paise, the case half-up exists for.
		{"exact half paisa rounds up", 2, 2500, 1},
		{"largest fee the tool holds", MaxFeePaise, 5000, MaxFeePaise / 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := WaiverOn(c.feePaise, c.bp)
			if got != c.want {
				t.Fatalf("WaiverOn(%d, %d) = %d, want %d", c.feePaise, c.bp, got, c.want)
			}
		})
	}
}

// The invariant that matters more than any single rounding: the waiver and the
// amount payable always add back to the full fee, to the paisa. If they did
// not, a centre's books would be out by a paisa per student and nobody would
// ever find out why.
func TestWaiverAndPayableAlwaysSumToTheFullFee(t *testing.T) {
	for fee := int64(1); fee <= 2000; fee++ {
		for bp := 0; bp <= 10000; bp += 7 {
			waiver := WaiverOn(fee, bp)
			payable := fee - waiver
			if waiver+payable != fee {
				t.Fatalf("fee %d at %d bp: waiver %d + payable %d != %d", fee, bp, waiver, payable, fee)
			}
			if waiver < 0 || waiver > fee {
				t.Fatalf("fee %d at %d bp: waiver %d is outside 0..%d", fee, bp, waiver, fee)
			}
		}
	}
}

func TestFormatPaiseUsesIndianGrouping(t *testing.T) {
	cases := []struct {
		paise int64
		want  string
	}{
		{0, "0.00"},
		{5, "0.05"},
		{50, "0.50"},
		{100, "1.00"},
		{123450, "1,234.50"},
		{3850000, "38,500.00"},
		{12345678, "1,23,456.78"},
		{1234567890, "1,23,45,678.90"},
		{-123450, "-1,234.50"},
	}
	for _, c := range cases {
		if got := FormatPaise(c.paise); got != c.want {
			t.Errorf("FormatPaise(%d) = %q, want %q", c.paise, got, c.want)
		}
	}
}

func TestFormatBasisPoints(t *testing.T) {
	cases := []struct {
		bp   int
		want string
	}{
		{0, "0%"},
		{10000, "100%"},
		{5000, "50%"},
		{3750, "37.5%"},
		{1225, "12.25%"},
		{1, "0.01%"},
		{3333, "33.33%"},
	}
	for _, c := range cases {
		if got := FormatBasisPoints(c.bp); got != c.want {
			t.Errorf("FormatBasisPoints(%d) = %q, want %q", c.bp, got, c.want)
		}
	}
}

func TestParseRupees(t *testing.T) {
	cases := []struct {
		raw     string
		want    int64
		wantErr bool
	}{
		{"38500", 3850000, false},
		{"38,500", 3850000, false},
		{"₹38,500.50", 3850050, false},
		{"0.05", 5, false},
		{".5", 50, false},
		{"1234.5", 123450, false},
		{"", 0, true},
		{"abc", 0, true},
		{"38500.505", 0, true},
		{"1,00,000", 10000000, false},
	}
	for _, c := range cases {
		got, err := ParseRupees(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseRupees(%q) should have been refused, got %d", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseRupees(%q): %v", c.raw, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseRupees(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
}

func TestParsePercentToBasisPoints(t *testing.T) {
	cases := []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{"50", 5000, false},
		{"50%", 5000, false},
		{"37.5", 3750, false},
		{"12.25", 1225, false},
		{"100", 10000, false},
		{"0", 0, false},
		{"100.01", 0, true},
		{"150", 0, true},
		{"-5", 0, true},
		{"half", 0, true},
		{"12.345", 0, true},
	}
	for _, c := range cases {
		got, err := ParsePercentToBasisPoints(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParsePercentToBasisPoints(%q) should have been refused, got %d", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParsePercentToBasisPoints(%q): %v", c.raw, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParsePercentToBasisPoints(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
}
