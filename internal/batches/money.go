package batches

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money is an amount in whole paise. There is no float anywhere in this tool's
// arithmetic.
//
// A tranche claim is a legally significant number: it is reconciled against a
// bank advice and, eventually, against a utilisation certificate. A binary
// float cannot hold 0.1 of anything exactly, so a register kept in float64
// drifts — a sanctioned cost per trainee multiplied out across a batch of
// forty and split into tranches stops agreeing with the figure on the sanction
// order, by a paisa here and a paisa there, and nobody can say which number is
// the real one. Integers do not drift. Every cost, every expected tranche,
// every receipt and every outstanding balance in this package is an int64
// count of paise.
type Money int64

// Symbol is what goes in front of a figure on screen and in an export.
const Symbol = "₹"

// ParseMoney reads an amount typed by a person and returns whole paise.
//
// It accepts a rupee symbol, thousands separators in either the Indian or the
// Western grouping, and up to two decimal places. It refuses a third decimal
// place rather than rounding it away: somebody who types 18000.555 has made a
// mistake, and silently turning it into 18000.56 is how a register ends up
// disagreeing with the sanction order.
func ParseMoney(raw string) (Money, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, nil
	}
	text = strings.NewReplacer("₹", "", "Rs.", "", "Rs", "", ",", "", " ", "", " ", "").Replace(text)

	negative := false
	switch {
	case strings.HasPrefix(text, "-"):
		negative, text = true, text[1:]
	case strings.HasPrefix(text, "+"):
		text = text[1:]
	}
	if text == "" {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}

	whole, frac, hasFrac := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places; an amount is a whole number of paise", raw)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%q is not an amount", raw)
			}
		}
	}

	major, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || major > (1<<62)/100 {
		return 0, fmt.Errorf("%q is too large to be an amount", raw)
	}
	minor := major * 100
	if hasFrac && frac != "" {
		fraction, err := strconv.ParseInt((frac + "00")[:2], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		minor += fraction
	}
	if negative {
		minor = -minor
	}
	return Money(minor), nil
}

// String renders the amount as a plain decimal with two places, no symbol and
// no grouping — the form a CSV column and a sorted spreadsheet want.
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// MarshalJSON writes the raw integer count of paise. The interface is given
// the integer and formats it for display, so there is one authority on what
// the number is and a second one only on how it looks.
func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(int64(m)) }

// UnmarshalJSON reads either the integer, or a decimal string from a
// hand-edited data file. A JSON float is refused: once an amount has been
// through a float it is no longer certain, and quietly accepting one would
// hide the fact.
func (m *Money) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "null" {
		*m = 0
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		parsed, err := ParseMoney(s)
		if err != nil {
			return err
		}
		*m = parsed
		return nil
	}
	if strings.ContainsAny(text, ".eE") {
		return fmt.Errorf("%s is a decimal: amounts are whole paise, so write %q as a string instead", text, text)
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return fmt.Errorf("could not read an amount from %s", text)
	}
	*m = Money(n)
	return nil
}

// Format renders the amount for a human: ₹, grouped digits, two decimal
// places. Indian grouping puts the first separator after three digits and
// every two after that — ₹12,34,567.00 — which is what a rupee figure looks
// like on a sanction order and is not what plain three-digit grouping gives.
func (m Money) Format() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, Symbol, groupIndian(strconv.FormatInt(v/100, 10)), v%100)
}

func groupIndian(digits string) string {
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

// ErrOverflow is returned instead of a silently wrapped product. A wrapped
// int64 would show a negative tranche, which is worse than a refusal.
var ErrOverflow = errors.New("those figures multiply out to more than this tool will hold")

// ShareOf takes a share in basis points — hundredths of a per cent, so 3000 is
// 30% and 1625 is 16.25% — off a base amount, rounded half away from zero.
//
// Basis points rather than a percentage with decimals because a tranche split
// is quoted in whole and half per cents and a scheme that pays 16.67% of a
// cost in a tranche is not expressible in an integer percentage. The rounding
// is stated and tested: a remainder of exactly half a paisa goes away from
// zero, which is symmetric, so reversing a rounded tranche gives back exactly
// the figure that was computed.
func ShareOf(base Money, basisPoints int64) (Money, error) {
	if base == 0 || basisPoints == 0 {
		return 0, nil
	}
	product := int64(base) * basisPoints
	if product/basisPoints != int64(base) {
		return 0, ErrOverflow
	}
	return Money(divRoundHalfAway(product, 10000)), nil
}

// Times multiplies an amount by a whole count — a cost per trainee by the
// number of trainees the tranche is paid on — and refuses to wrap.
func Times(base Money, count int) (Money, error) {
	if base == 0 || count == 0 {
		return 0, nil
	}
	product := int64(base) * int64(count)
	if product/int64(count) != int64(base) {
		return 0, ErrOverflow
	}
	return Money(product), nil
}

// divRoundHalfAway divides by a positive divisor and rounds a remainder of
// exactly half away from zero. Go's integer division truncates towards zero,
// which would round a tranche down, so the remainder is examined explicitly.
func divRoundHalfAway(numerator, divisor int64) int64 {
	quotient, remainder := numerator/divisor, numerator%divisor
	if remainder < 0 {
		remainder = -remainder
	}
	if remainder*2 < divisor {
		return quotient
	}
	if numerator < 0 {
		return quotient - 1
	}
	return quotient + 1
}

// AddMoney sums amounts and refuses to wrap. Balances are summed by replaying
// a whole register, so the guard belongs here and not at every call site.
func AddMoney(values ...Money) (Money, error) {
	var total int64
	for _, v := range values {
		next := total + int64(v)
		if (next > total) != (int64(v) > 0) && int64(v) != 0 {
			return 0, ErrOverflow
		}
		total = next
	}
	return Money(total), nil
}

// FormatBasisPoints renders a share for a human: 3000 reads "30%", 1625 reads
// "16.25%".
func FormatBasisPoints(bps int) string {
	sign := ""
	if bps < 0 {
		sign, bps = "-", -bps
	}
	whole, frac := bps/100, bps%100
	if frac == 0 {
		return fmt.Sprintf("%s%d%%", sign, whole)
	}
	text := strings.TrimRight(fmt.Sprintf("%02d", frac), "0")
	return fmt.Sprintf("%s%d.%s%%", sign, whole, text)
}
