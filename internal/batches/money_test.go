package batches

import (
	"encoding/json"
	"testing"
)

func TestParseMoney(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want Money
		bad  bool
	}{
		{name: "empty is nought", in: "   ", want: 0},
		{name: "whole rupees", in: "18000", want: 1800000},
		{name: "two decimal places", in: "18000.55", want: 1800055},
		{name: "one decimal place pads", in: "18000.5", want: 1800050},
		{name: "rupee symbol and Indian grouping", in: "₹12,34,567.89", want: 123456789},
		{name: "western grouping", in: "1,234,567.89", want: 123456789},
		{name: "Rs. prefix", in: "Rs. 4,500", want: 450000},
		{name: "negative recovery", in: "-2500.25", want: -250025},
		{name: "three decimals refused, not rounded", in: "18000.555", bad: true},
		{name: "letters refused", in: "eighteen thousand", bad: true},
		{name: "lone minus refused", in: "-", bad: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseMoney(c.in)
			if c.bad {
				if err == nil {
					t.Fatalf("%q was accepted as %d", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("%q gave %d paise, wanted %d", c.in, got, c.want)
			}
		})
	}
}

func TestMoneyFormat(t *testing.T) {
	cases := []struct {
		in         Money
		plain      string
		formatted  string
		formatNote string
	}{
		{in: 0, plain: "0.00", formatted: "₹0.00"},
		{in: 1800000, plain: "18000.00", formatted: "₹18,000.00"},
		{in: 123456789, plain: "1234567.89", formatted: "₹12,34,567.89"},
		{in: -250025, plain: "-2500.25", formatted: "-₹2,500.25"},
		{in: 100, plain: "1.00", formatted: "₹1.00"},
	}
	for _, c := range cases {
		if got := c.in.String(); got != c.plain {
			t.Errorf("%d paise printed %q, wanted %q", int64(c.in), got, c.plain)
		}
		if got := c.in.Format(); got != c.formatted {
			t.Errorf("%d paise formatted %q, wanted %q", int64(c.in), got, c.formatted)
		}
	}
}

func TestMoneyJSONRefusesFloats(t *testing.T) {
	var m Money
	if err := json.Unmarshal([]byte(`1800055`), &m); err != nil || m != 1800055 {
		t.Fatalf("integer paise did not round-trip: %v, %v", m, err)
	}
	if err := json.Unmarshal([]byte(`"18000.55"`), &m); err != nil || m != 1800055 {
		t.Fatalf("decimal string did not round-trip: %v, %v", m, err)
	}
	if err := json.Unmarshal([]byte(`18000.55`), &m); err == nil {
		t.Fatal("a JSON float was accepted as an amount")
	}
	raw, err := json.Marshal(Money(1800055))
	if err != nil || string(raw) != "1800055" {
		t.Fatalf("marshalled to %s, %v", raw, err)
	}
}

func TestShareOfRounding(t *testing.T) {
	cases := []struct {
		name string
		base Money
		bps  int64
		want Money
	}{
		{name: "30% of a round cost", base: 1800000, bps: 3000, want: 540000},
		{name: "a third of a rupee, rounded down from 33.33 paise", base: 100, bps: 3333, want: 33},
		{name: "a third of a rupee, rounded up from 33.34 paise", base: 100, bps: 3334, want: 33},
		{name: "16.67% of a sanctioned cost", base: 1800000, bps: 1667, want: 300060},
		{name: "exactly half a paisa goes up", base: 1, bps: 5000, want: 1},
		{name: "exactly half a paisa goes down from zero", base: -1, bps: 5000, want: -1},
		{name: "under half truncates", base: 1, bps: 4999, want: 0},
		{name: "nothing of nothing", base: 0, bps: 3000, want: 0},
		{name: "an unset share is nothing", base: 1800000, bps: 0, want: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ShareOf(c.base, c.bps)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("%d bps of %d gave %d, wanted %d", c.bps, c.base, got, c.want)
			}
		})
	}
	if _, err := ShareOf(Money(1<<62), 10000); err == nil {
		t.Fatal("an overflowing share was not refused")
	}
}

func TestTimesAndAdd(t *testing.T) {
	got, err := Times(1800000, 40)
	if err != nil || got != 72000000 {
		t.Fatalf("cost per trainee times forty gave %d, %v", got, err)
	}
	if _, err := Times(Money(1<<62), 40); err == nil {
		t.Fatal("an overflowing product was not refused")
	}
	sum, err := AddMoney(540000, 900000, -250025)
	if err != nil || sum != 1189975 {
		t.Fatalf("sum gave %d, %v", sum, err)
	}
	if _, err := AddMoney(Money(1<<62), Money(1<<62), Money(1<<62)); err == nil {
		t.Fatal("an overflowing sum was not refused")
	}
}

func TestFormatBasisPoints(t *testing.T) {
	cases := map[int]string{0: "0%", 3000: "30%", 1625: "16.25%", 10000: "100%", 1667: "16.67%", 50: "0.5%"}
	for bps, want := range cases {
		if got := FormatBasisPoints(bps); got != want {
			t.Errorf("%d bps read %q, wanted %q", bps, got, want)
		}
	}
}
