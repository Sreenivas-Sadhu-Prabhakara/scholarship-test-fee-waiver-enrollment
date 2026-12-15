package scholarship

import (
	"fmt"
	"strings"
)

// Money here is always a whole number of paise held in an int64, and every
// field that holds one says so in its name. There is no float64 anywhere in
// this package: a fee that a family has agreed to pay is not something to hold
// in a binary fraction, and a waiver of a third of ₹38,500 has to come out the
// same every time it is read.
//
// MaxFeePaise keeps multiplication inside int64 with room to spare. A fee of
// ₹1,00,00,00,000 is far past anything a coaching centre charges; the cap is
// there so a typo of fifteen digits is refused at the form instead of
// overflowing silently later.
const MaxFeePaise int64 = 1_000_000_000_000 // ₹1,000 crore, in paise

// RoundingNote is the one sentence this tool says, everywhere, about how a
// percentage waiver lands on a whole paisa. It is shown in the interface
// beside every amount and stored on every locked fee.
const RoundingNote = "The waiver is rounded half-up to the nearest paisa, and the payable fee is the full fee minus that waiver — so waiver plus payable always equals the full fee exactly, to the paisa. Half-up rounds in the student's favour."

// WaiverOn applies a waiver in basis points to a fee in paise.
//
// Basis points, not percent: one hundredth of a percent, so 10000 is a full
// waiver and 3750 is 37.5 per cent. A centre that wants to advertise "37.5%
// off" can do so exactly, which a whole-number percent cannot.
//
// Rounding is half-up on the waiver. The payable amount is then the
// subtraction, never a second rounding, so the two parts always add back to
// the whole. Both arguments are expected to have been through Validate; a
// negative fee or a waiver outside 0–10000 would be a programming error here,
// so the function clamps rather than guessing.
func WaiverOn(fullFeePaise int64, waiverBasisPoints int) int64 {
	if fullFeePaise <= 0 || waiverBasisPoints <= 0 {
		return 0
	}
	if waiverBasisPoints >= 10000 {
		return fullFeePaise
	}
	product := fullFeePaise * int64(waiverBasisPoints)
	return (product + 5000) / 10000
}

// FormatBasisPoints writes a waiver the way a parent reads it: "50%", "37.5%",
// "12.25%" — trailing zeros trimmed, never "50.00%".
func FormatBasisPoints(bp int) string {
	sign := ""
	if bp < 0 {
		sign = "-"
		bp = -bp
	}
	whole := bp / 100
	frac := bp % 100
	switch {
	case frac == 0:
		return fmt.Sprintf("%s%d%%", sign, whole)
	case frac%10 == 0:
		return fmt.Sprintf("%s%d.%d%%", sign, whole, frac/10)
	default:
		return fmt.Sprintf("%s%d.%02d%%", sign, whole, frac)
	}
}

// FormatPaise writes paise as rupees and paise with Indian digit grouping —
// ₹1,23,456.00, not ₹123,456.00 — because that is how the receipt a centre
// hands over is read. The ₹ sign is not included, so the caller decides.
func FormatPaise(paise int64) string {
	sign := ""
	if paise < 0 {
		sign = "-"
		paise = -paise
	}
	rupees := paise / 100
	fraction := paise % 100
	return fmt.Sprintf("%s%s.%02d", sign, groupIndian(rupees), fraction)
}

// groupIndian puts the last three digits in one group and every two digits
// before that in their own, which is the lakh/crore grouping.
func groupIndian(n int64) string {
	digits := fmt.Sprintf("%d", n)
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	if head != "" {
		parts = append([]string{head}, parts...)
	}
	return strings.Join(parts, ",") + "," + tail
}

// ParseRupees reads an amount a human typed — "38500", "38,500", "38500.50",
// "₹38,500" — into whole paise, without ever going through a float.
//
// More than two decimal places is refused rather than truncated: somebody who
// typed 38500.505 meant something, and this tool is not going to decide what.
func ParseRupees(raw string) (int64, error) {
	return parseFixed2(raw, "rupees", "two decimal places: rupees go to the paisa and no further")
}

// ParsePercentToBasisPoints reads a waiver a human typed — "50", "37.5",
// "12.25", "50%" — into basis points. Two decimal places of percent is exactly
// one basis point, so the same fixed-point parse serves both and no float is
// involved either way.
func ParsePercentToBasisPoints(raw string) (int, error) {
	bp, err := parseFixed2(strings.TrimSuffix(strings.TrimSpace(raw), "%"), "per cent",
		"two decimal places: a waiver goes to a hundredth of a per cent and no further")
	if err != nil {
		return 0, err
	}
	if bp > 10000 {
		return 0, fmt.Errorf("%s is more than a full waiver: a waiver cannot be more than 100%% of the fee", strings.TrimSpace(raw))
	}
	if bp < 0 {
		return 0, fmt.Errorf("%s: a waiver cannot be negative", strings.TrimSpace(raw))
	}
	return int(bp), nil
}

func parseFixed2(raw, unit, precisionNote string) (int64, error) {
	text := strings.TrimSpace(raw)
	text = strings.NewReplacer("₹", "", ",", "", " ", "").Replace(text)
	if text == "" {
		return 0, fmt.Errorf("an amount is needed, in %s", unit)
	}
	negative := false
	switch text[0] {
	case '-':
		negative, text = true, text[1:]
	case '+':
		text = text[1:]
	}
	whole, fraction, hasFraction := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if !allDigits(whole) || (hasFraction && !allDigits(fraction)) {
		return 0, fmt.Errorf("%q is not an amount in %s", strings.TrimSpace(raw), unit)
	}
	if len(fraction) > 2 {
		return 0, fmt.Errorf("%q has more than %s", strings.TrimSpace(raw), precisionNote)
	}
	if len(whole) > 15 {
		return 0, fmt.Errorf("%q is far larger than anything this tool will hold", strings.TrimSpace(raw))
	}
	var paise int64
	for i := 0; i < len(whole); i++ {
		paise = paise*10 + int64(whole[i]-'0')
	}
	paise *= 100
	switch len(fraction) {
	case 1:
		paise += int64(fraction[0]-'0') * 10
	case 2:
		paise += int64(fraction[0]-'0')*10 + int64(fraction[1]-'0')
	}
	if negative {
		paise = -paise
	}
	return paise, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
