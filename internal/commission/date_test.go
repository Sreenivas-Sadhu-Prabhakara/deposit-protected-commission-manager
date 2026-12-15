package commission

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDateRejectsADayThatDoesNotExist(t *testing.T) {
	cases := []struct {
		in    string
		fails bool
	}{
		{in: "2027-03-01"},
		{in: ""},
		{in: "2028-02-29"},              // a leap year
		{in: "2027-02-29", fails: true}, // not a leap year
		{in: "2027-02-30", fails: true},
		{in: "2027-13-01", fails: true},
		{in: "01-03-2027", fails: true},
		{in: "2027/03/01", fails: true},
		{in: "tomorrow", fails: true},
	}
	for _, tc := range cases {
		got, err := ParseDate(tc.in)
		if tc.fails {
			if err == nil {
				t.Errorf("ParseDate(%q) = %s, wanted a refusal", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseDate(%q): %v", tc.in, err)
			continue
		}
		if tc.in != "" && got.String() != tc.in {
			t.Errorf("ParseDate(%q).String() = %q", tc.in, got)
		}
	}
}

func TestDateJSONUsesTheISOStringAndEmptyForUnset(t *testing.T) {
	raw, err := json.Marshal(MustParseDate("2027-03-01"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"2027-03-01"` {
		t.Errorf("marshalled as %s", raw)
	}
	raw, err = json.Marshal(Date{})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `""` {
		t.Errorf("an unset date marshalled as %s, want an empty string", raw)
	}
	// A file written by an older build carried the parts as an object.
	var back Date
	if err := json.Unmarshal([]byte(`{"year":2027,"month":3,"day":1}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.String() != "2027-03-01" {
		t.Errorf("the object form loaded as %s", back)
	}
}

func TestDaysAndWeeksAcrossAwkwardBoundaries(t *testing.T) {
	cases := []struct {
		from, to string
		days     int
	}{
		{"2027-03-01", "2027-03-01", 0},
		{"2027-02-28", "2027-03-01", 1},
		{"2028-02-28", "2028-03-01", 2}, // leap year
		{"2027-12-31", "2028-01-01", 1},
		{"2027-03-10", "2027-03-01", -9},
	}
	for _, tc := range cases {
		if got := DaysBetween(MustParseDate(tc.from), MustParseDate(tc.to)); got != tc.days {
			t.Errorf("DaysBetween(%s, %s) = %d, want %d", tc.from, tc.to, got, tc.days)
		}
	}
	if got := AddWeeks(MustParseDate("2028-02-01"), 4); got.String() != "2028-02-29" {
		t.Errorf("four weeks from 2028-02-01 = %s, want 2028-02-29", got)
	}
	if got := AddDays(Date{}, 7); !got.Zero() {
		t.Error("moving an unset date should leave it unset")
	}
	if got := DaysBetween(Date{}, MustParseDate("2027-03-01")); got != 0 {
		t.Errorf("counting from an unset date = %d, want 0", got)
	}
}

func TestTodayIsADayWithNoClockOnIt(t *testing.T) {
	now := time.Now()
	d := Today()
	if d.Year != now.Year() || d.Month != now.Month() || d.Day != now.Day() {
		t.Errorf("Today() = %s, want %s", d, now.Format(ISO))
	}
}
