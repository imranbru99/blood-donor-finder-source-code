package app

import (
	"io"
	"slices"
	"strings"
	"testing"
)

var testRules = Rules{MinAge: 18, MaxAge: 60, MinWeight: 50, Gaps: map[string]Gap{"whole": {90, 120}, "red": {120, 180}, "platelets": {14, 14}, "plasma": {28, 28}}}

func TestCompatibleGroups(t *testing.T) {
	// for each patient: the donor groups that fit, in the usual order
	red := map[string]string{
		"O+": "O+ O-", "O-": "O-", "A+": "O+ O- A+ A-", "A-": "O- A-",
		"B+": "O+ O- B+ B-", "B-": "O- B-", "AB+": "O+ O- A+ A- B+ B- AB+ AB-", "AB-": "O- A- B- AB-",
	}
	plasma := map[string]string{
		"O+": "O+ O- A+ A- B+ B- AB+ AB-", "O-": "O+ O- A+ A- B+ B- AB+ AB-", "A+": "A+ A- AB+ AB-", "A-": "A+ A- AB+ AB-",
		"B+": "B+ B- AB+ AB-", "B-": "B+ B- AB+ AB-", "AB+": "AB+ AB-", "AB-": "AB+ AB-",
	}
	platelets := map[string]string{
		"O+": "O+ O- A+ A- B+ B- AB+ AB-", "O-": "O- A- B- AB-", "A+": "A+ A- AB+ AB-", "A-": "A- AB-",
		"B+": "B+ B- AB+ AB-", "B-": "B- AB-", "AB+": "AB+ AB-", "AB-": "AB-",
	}
	for comp, table := range map[string]map[string]string{"red": red, "plasma": plasma, "platelets": platelets} {
		for p, want := range table {
			for _, d := range groups {
				if got := compatible(comp, d, p); got != slices.Contains(strings.Fields(want), d) {
					t.Errorf("%s from %s to %s: %v", comp, d, p, got)
				}
			}
			l := donorsFor(comp, p, true)
			if l[0] != p || len(l) != len(strings.Fields(want)) {
				t.Errorf("%s for %s: %v", comp, p, l)
			}
			if l := donorsFor(comp, p, false); len(l) != 1 || l[0] != p {
				t.Errorf("only the same group was asked for: %v", l)
			}
		}
	}
	for _, d := range groups {
		for _, p := range groups {
			if compatible("whole", d, p) != (d == p) {
				t.Errorf("whole blood from %s to %s", d, p)
			}
		}
	}
}

func TestEligibility(t *testing.T) {
	const day = "2027-03-01"
	base := func(over Row) Row {
		d := Row{"birth": "1995-05-05", "weight_ok": int64(1), "sex": "male", "last_day": "", "last_comp": "whole", "pause_until": ""}
		for k, v := range over {
			d[k] = v
		}
		return d
	}
	for _, x := range []struct {
		name string
		d    Row
		defs []Row
		ok   bool
		from string
	}{
		{"healthy", base(nil), nil, true, day},
		{"18 today", base(Row{"birth": "2009-03-01"}), nil, true, day},
		{"18 tomorrow", base(Row{"birth": "2009-03-02"}), nil, false, "2027-03-02"},
		{"60", base(Row{"birth": "1966-03-02"}), nil, true, day},
		{"61", base(Row{"birth": "1966-03-01"}), nil, false, ""},
		{"no birth date", base(Row{"birth": ""}), nil, false, ""},
		{"light", base(Row{"weight_ok": int64(0)}), nil, false, ""},
		{"man, whole, day 90", base(Row{"last_day": "2026-12-01"}), nil, true, day},
		{"man, whole, day 89", base(Row{"last_day": "2026-12-02"}), nil, false, "2027-03-02"},
		{"woman, whole, day 90", base(Row{"sex": "female", "last_day": "2026-12-01"}), nil, false, "2027-03-31"},
		{"man, red", base(Row{"last_day": "2026-12-01", "last_comp": "red"}), nil, false, "2027-03-31"},
		{"platelets", base(Row{"last_day": "2027-02-15", "last_comp": "platelets"}), nil, true, day},
		{"plasma", base(Row{"last_day": "2027-02-15", "last_comp": "plasma"}), nil, false, "2027-03-15"},
		{"tattoo", base(nil), []Row{{"reason": "Tattoo", "until": "2027-06-01"}}, false, "2027-06-01"},
		{"tattoo healed", base(nil), []Row{{"reason": "Tattoo", "until": day}}, true, day},
		{"the longest wait counts", base(Row{"last_day": "2026-12-02"}), []Row{{"reason": "Tattoo", "until": "2027-06-01"}}, false, "2027-06-01"},
		{"pause", base(Row{"pause_until": "2027-03-20"}), nil, false, "2027-03-20"},
		{"pause without end", base(Row{"pause_until": "always"}), nil, false, ""},
	} {
		v := testRules.check(x.d, x.defs, day)
		if v.OK != x.ok || v.From != x.from {
			t.Errorf("%s: %v from %q, want %v from %q", x.name, v.OK, v.From, x.ok, x.from)
		}
		if !v.OK {
			for _, w := range v.Why {
				if s := w.in("bn"); strings.Contains(s, "%!") || s == w.in("en") {
					t.Errorf("%s: %q", x.name, s)
				}
			}
		}
	}
	other := testRules
	other.Gaps = map[string]Gap{"whole": {100, 120}}
	if other.check(base(Row{"last_day": "2026-12-01"}), nil, day).OK {
		t.Error("a changed rule had no effect")
	}
}

func TestRanking(t *testing.T) {
	const now = 1_800_000_000
	d := func(id int64, grp string, place int64, over Row) Row {
		r := Row{"id": id, "grp": grp, "place": place, "status": "active", "birth": "1995-05-05", "weight_ok": int64(1), "sex": "male", "travel_km": int64(15), "checked": int64(1)}
		for k, v := range over {
			r[k] = v
		}
		return r
	}
	home, far := int64(106), int64(1802)
	n := Need{Group: "B+", Component: "red", Day: dayOf(now), Allow: true, Place: home, RestDays: 7, Now: now}
	order := func(n Need, l ...Row) ([]int64, Left) {
		c, left := rank(n, testRules, l, nil)
		out := []int64{}
		for _, x := range c {
			out = append(out, x.D.I("id"))
		}
		return out, left
	}
	l := []Row{
		d(1, "O-", home, nil), d(2, "B+", home, Row{"asked": int64(4), "accepted": int64(0)}), d(3, "B+", home, Row{"asked": int64(4), "accepted": int64(4)}),
		d(4, "A+", home, nil), d(5, "B+", far, nil), d(6, "B+", home, Row{"last_asked": int64(now - 86400)}),
		d(7, "B+", home, Row{"busy": int64(1)}), d(8, "B+", home, Row{"status": "blocked"}), d(9, "B+", far, Row{"reach": "1"}), d(10, "B+", home, Row{"noshow": int64(1)}),
	}
	got, left := order(n, l...)
	if want := []int64{3, 2, 10, 9, 1}; !slices.Equal(got[:3], want[:3]) || len(got) != 5 || got[4] != 1 {
		t.Errorf("order %v, want %v", got, want)
	}
	if left["Too far away"] != 1 || left["Asked in the last days"] != 1 || left["Already helping another patient"] != 1 {
		t.Errorf("left out: %v", left)
	}
	n.Allow = false
	if got, _ := order(n, l...); slices.Contains(got, 1) {
		t.Error("a compatible donor was offered although only the same group is wanted")
	}
	n.Critical = true
	if got, _ := order(n, l...); !slices.Contains(got, 6) {
		t.Error("within hours the rest time does not count")
	}
}

func TestSmallRules(t *testing.T) {
	for _, x := range [][3]int64{{0, 4, 0}, {-1, 4, 0}, {1, 4, 4}, {3, 4, 12}, {1, 1, 3}, {30, 4, 60}} {
		if got := waveSize(x[0], x[1]); got != x[2] {
			t.Errorf("wave for %d bags: %d, want %d", x[0], got, x[2])
		}
	}
	if !quiet(23, 22, 7) || !quiet(3, 22, 7) || quiet(7, 22, 7) || quiet(12, 22, 7) || quiet(5, 0, 0) || !quiet(13, 12, 14) {
		t.Error("quiet hours")
	}
	if median(nil) != 0 || median([]int64{9, 1, 5}) != 5 || median([]int64{4, 2}) != 3 {
		t.Error("median")
	}
	if (Slice{Requests: 3, Done: 2}).Share() != 67 {
		t.Error("the share is rounded")
	}
	if initialsOf("Rahima Khatun") != "R. K." || strings.Contains(initialsOf("Baby of Salma"), "Salma") {
		t.Error("initials", initialsOf("Rahima Khatun"))
	}
	for in, want := range map[string]string{"01700-000123": "01700000123", "+880 1700 000123": "01700000123", "০১৭০০০০০১২৩": "01700000123", "123": "", "02700000123": ""} {
		if got, ok := cleanPhone(in); ok != (want != "") || (ok && got != want) {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
}

func TestPlaces(t *testing.T) {
	if len(districts) != 64 {
		t.Fatalf("%d districts", len(districts))
	}
	for id, u := range upazilas {
		lat, lon, ok := point(id)
		if !ok || lat < 20.4 || lat > 26.8 || lon < 87.9 || lon > 92.8 {
			t.Errorf("%s lies outside of Bangladesh: %f %f", u.En, lat, lon)
		}
		if u.En == "" || u.Bn == "" || placeName("bn", id) == placeName("en", id) {
			t.Errorf("%d has no name in one language", id)
		}
	}
	if len(upazilas) < 480 {
		t.Errorf("only %d upazilas", len(upazilas))
	}
	if d := distance(106, 1802); d < 180 || d > 260 {
		t.Errorf("Mirpur to Chattogram: %f km", d)
	}
	if distance(106, 106) != 0 || distance(106, 1802) != distance(1802, 106) {
		t.Error("distance")
	}
	if !covers([]int64{1}, 106) || !covers([]int64{106}, 106) || covers([]int64{107}, 106) || covers(nil, 106) {
		t.Error("areas")
	}
}

func TestSMSRequest(t *testing.T) {
	o := Row{"sms_url": "https://sms.example.com/send", "sms_to": "to", "sms_text": "text", "sms_format": "json"}
	r, err := smsRequest(o, "k1", "01700000123", "Hi \"there\"", "7")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	if string(b) != `{"ref":"7","text":"Hi \"there\"","to":"8801700000123"}` || r.Header.Get("Authorization") != "Bearer k1" || len(r.Header.Get("X-Signature")) != 64 {
		t.Errorf("%s %v", b, r.Header)
	}
	o["sms_format"], o["sms_field"] = "form", "api_key"
	r, _ = smsRequest(o, "k1", "01700000123", "a&b", "7")
	b, _ = io.ReadAll(r.Body)
	if string(b) != "api_key=k1&text=a%26b&to=8801700000123" || r.Header.Get("Authorization") != "" {
		t.Errorf("%s", b)
	}
}
