package app

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

const dayForm = "2006-01-02"

var (
	groups     = []string{"O+", "O-", "A+", "A-", "B+", "B-", "AB+", "AB-"}
	components = []string{"whole", "red", "platelets", "plasma"}
	compName   = map[string]string{"whole": "Whole blood", "red": "Red cells", "platelets": "Platelets", "plasma": "Plasma"}
)

func split(g string) (abo string, neg bool) {
	return strings.TrimRight(g, "+-"), strings.HasSuffix(g, "-")
}

// compatible reports whether blood of the donor may be considered for the patient.
// Whole blood: same group only. Red cells: the donor may not bring an A, B or Rh D antigen that
// the patient lacks. Plasma: the other way round for A and B, Rh does not count. Platelets: like
// plasma, and Rh negative patients get Rh negative donors.
func compatible(component, donor, patient string) bool {
	if !slices.Contains(groups, donor) || !slices.Contains(groups, patient) {
		return false
	}
	d, dn := split(donor)
	p, pn := split(patient)
	has := func(g, x string) bool { return strings.Contains(g, x) }
	redOK := (!has(d, "A") || has(p, "A")) && (!has(d, "B") || has(p, "B"))
	plasmaOK := (!has(p, "A") || has(d, "A")) && (!has(p, "B") || has(d, "B"))
	switch component {
	case "red":
		return redOK && (dn || !pn)
	case "plasma":
		return plasmaOK
	case "platelets":
		return plasmaOK && (dn || !pn)
	}
	return donor == patient
}

// donorsFor lists the donor groups for a patient, the same group first.
func donorsFor(component, patient string, allow bool) []string {
	out := []string{patient}
	for _, g := range groups {
		if allow && g != patient && compatible(component, g, patient) {
			out = append(out, g)
		}
	}
	return out
}

// Gap is the number of days a donor rests after a donation.
type Gap struct{ Male, Female int64 }

// Rules are the eligibility rules of a group. They only help to choose whom to ask.
type Rules struct {
	MinAge, MaxAge, MinWeight int64
	Gaps                      map[string]Gap // by the component that was given last
}

func rulesOf(o Row) Rules {
	r := Rules{MinAge: o.I("min_age"), MaxAge: o.I("max_age"), MinWeight: o.I("min_weight"), Gaps: map[string]Gap{}}
	for _, c := range components {
		r.Gaps[c] = Gap{o.I("gap_" + c + "_m"), o.I("gap_" + c + "_f")}
	}
	return r
}

// Reason is a sentence with its values, translated when it is shown.
type Reason struct {
	Text string
	Args []any
}

func (r Reason) in(lang string) string {
	args := make([]any, len(r.Args))
	for i, a := range r.Args {
		switch v := a.(type) {
		case time.Time:
			args[i] = platform.Date(lang, v)
		case string:
			args[i] = platform.T(lang, v)
		default:
			args[i] = v
		}
	}
	return platform.T(lang, r.Text, args...)
}

// Verdict says whether a donor may be asked on a day. From is the first possible day,
// and it is empty when time alone will not change the answer.
type Verdict struct {
	OK   bool
	From string
	Why  []Reason
}

func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse(dayForm, s)
	return t, err == nil
}

func ageOn(birth, day time.Time) int64 {
	n := int64(day.Year() - birth.Year())
	if day.Month() < birth.Month() || (day.Month() == birth.Month() && day.Day() < birth.Day()) {
		n--
	}
	return n
}

// nextAfter is the first day a donor may give again after a donation.
func (r Rules) nextAfter(day, component, sex string) string {
	t, ok := parseDay(day)
	if !ok {
		return ""
	}
	g := r.Gaps[component]
	n := g.Male
	if sex != "male" {
		n = g.Female
	}
	return t.AddDate(0, 0, int(n)).Format(dayForm)
}

// check applies the rules to a donor on a day. deferrals hold "until" and "reason".
func (r Rules) check(d Row, deferrals []Row, day string) Verdict {
	v := Verdict{OK: true, From: day}
	on, ok := parseDay(day)
	if !ok {
		return Verdict{Why: []Reason{{"No valid day was given", nil}}}
	}
	never := false
	stop := func(from string, text string, args ...any) {
		v.OK = false
		v.Why = append(v.Why, Reason{text, args})
		if from == "" {
			never = true
		} else if from > v.From {
			v.From = from
		}
	}
	if b, ok := parseDay(d.S("birth")); !ok {
		stop("", "The date of birth is missing")
	} else if age := ageOn(b, on); age < r.MinAge {
		stop(b.AddDate(int(r.MinAge), 0, 0).Format(dayForm), "Younger than %s years", r.MinAge)
	} else if age > r.MaxAge {
		stop("", "Older than %s years", r.MaxAge)
	}
	if !d.B("weight_ok") {
		stop("", "Weighs less than %s kg", r.MinWeight)
	}
	if last := d.S("last_day"); last != "" {
		if next := r.nextAfter(last, d.S("last_comp"), d.S("sex")); next > day {
			t, _ := parseDay(next)
			stop(next, "Gave blood recently, can give again from %s", t)
		}
	}
	for _, x := range deferrals {
		if u, ok := parseDay(x.S("until")); ok && x.S("until") > day {
			stop(x.S("until"), "%s: waiting until %s", x.S("reason"), u)
		}
	}
	switch p := d.S("pause_until"); {
	case p == "always":
		stop("", "Paused by the donor")
	case p > day:
		t, _ := parseDay(p)
		stop(p, "Paused by the donor until %s", t)
	}
	if never {
		v.From = ""
	}
	return v
}

// Cand is a donor with everything that decided the place in the queue.
type Cand struct {
	D     Row
	Km    float64
	Exact bool
	Score int64
	Why   []Reason
}

// Need is what the ranking has to know about a request.
type Need struct {
	Group, Component, Day string
	Allow, Critical       bool
	Place                 int64
	RestDays              int64 // donors asked within these days are left alone
	Now                   int64
}

// Left counts the donors who were passed over, by reason.
type Left map[string]int64

// rank chooses and orders donors: the same group first, then distance, last contact and answers.
// Columns used from history: asked, accepted, noshow, gave, busy.
func rank(n Need, r Rules, donors []Row, deferrals map[int64][]Row) ([]Cand, Left) {
	out, left := []Cand{}, Left{}
	for _, d := range donors {
		if d.S("status") != "active" || !(d.S("grp") == n.Group || (n.Allow && compatible(n.Component, d.S("grp"), n.Group))) {
			continue
		}
		if !r.check(d, deferrals[d.I("id")], n.Day).OK {
			left["Not eligible on that day"]++
			continue
		}
		km := distance(d.I("place"), n.Place)
		if km > float64(d.I("travel_km")) && !covers(ids(d.S("reach")), n.Place) {
			left["Too far away"]++
			continue
		}
		if d.B("busy") {
			left["Already helping another patient"]++
			continue
		}
		since := n.Now - d.I("last_asked")
		if d.I("last_asked") > 0 && since < n.RestDays*86400 && !n.Critical {
			left["Asked in the last days"]++
			continue
		}
		c := Cand{D: d, Km: km, Exact: d.S("grp") == n.Group, Score: 100}
		if c.Exact {
			c.Why = append(c.Why, Reason{"Same group", nil})
		} else {
			c.Why = append(c.Why, Reason{"Compatible group", nil})
		}
		c.Score -= min(45, int64(km*1.2))
		c.Why = append(c.Why, Reason{"about %s km away", []any{int64(km + .5)}})
		if d.I("last_asked") > 0 && since < 60*86400 {
			c.Score -= 12
			c.Why = append(c.Why, Reason{"asked %s days ago", []any{max(0, since) / 86400}})
		}
		if a := d.I("asked"); a > 0 {
			c.Score += d.I("accepted")*20/a - 8
			c.Why = append(c.Why, Reason{"said yes %s of %s times", []any{d.I("accepted"), a}})
		}
		if d.I("noshow") > 0 {
			c.Score -= 15 * min(3, d.I("noshow"))
			c.Why = append(c.Why, Reason{"did not come once before", nil})
		}
		if d.I("gave") > 0 {
			c.Score += min(9, d.I("gave")*3)
		}
		if !d.B("checked") {
			c.Score -= 6
			c.Why = append(c.Why, Reason{"number not confirmed yet", nil})
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Exact != b.Exact {
			return a.Exact
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Km != b.Km {
			return a.Km < b.Km
		}
		return a.D.I("id") < b.D.I("id")
	})
	return out, left
}

// waveSize is how many donors the next wave asks: a few for each bag that is still open.
func waveSize(open, perBag int64) int64 {
	if open <= 0 {
		return 0
	}
	return min(60, max(3, open*max(1, perBag)))
}

// quiet reports whether messages wait until morning. from and to are hours; equal means never.
func quiet(hour, from, to int64) bool {
	if from == to {
		return false
	}
	if from < to {
		return hour >= from && hour < to
	}
	return hour >= from || hour < to
}

func median(l []int64) int64 {
	if len(l) == 0 {
		return 0
	}
	l = slices.Clone(l)
	slices.Sort(l)
	if n := len(l); n%2 == 0 {
		return (l[n/2-1] + l[n/2]) / 2
	}
	return l[len(l)/2]
}

// Badge is earned through confirmed donations.
type Badge struct {
	N    int64
	Name string
}

var badges = []Badge{{1, "First drop"}, {3, "Steady hand"}, {5, "Five times there"}, {10, "Ten times there"}, {25, "Pillar"}}

func earned(n int64) []Badge {
	out := []Badge{}
	for _, b := range badges {
		if n >= b.N {
			out = append(out, b)
		}
	}
	return out
}
