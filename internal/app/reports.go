package app

import (
	"encoding/csv"
	"sort"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// Slice is one line of a report: a district, a group or a month.
type Slice struct {
	Name, Key                  string
	Requests, Done, Bags, Gave int64
	First                      []int64
}

// Median is the typical time to the first acceptance in seconds.
func (l Slice) Median() int64 { return median(l.First) }

// Share is the fulfilled part of the closed requests in percent.
func (l Slice) Share() int64 {
	if l.Requests == 0 {
		return 0
	}
	return (200*l.Done + l.Requests) / (2 * l.Requests)
}

func (l *Slice) add(r Row) {
	l.Bags += r.I("bags")
	l.Gave += r.I("gave")
	if r.S("status") == "fulfilled" || r.S("status") == "expired" {
		l.Requests++
		if r.S("status") == "fulfilled" {
			l.Done++
		}
	}
	if f := r.I("first_accept_at"); f > 0 {
		l.First = append(l.First, max(0, f-r.I("verified_at")))
	}
}

// span turns seconds into "12 min" or "3 h 5 min".
func span(lang string, n int64) string {
	if n < 3600 {
		return platform.T(lang, "%s min", max(1, n/60))
	}
	if n < 86400 {
		return platform.T(lang, "%s h %s min", n/3600, n%3600/60)
	}
	return platform.T(lang, "%s days", n/86400)
}

func init() {
	platform.Funcs["span"] = func(l string) any { return func(v any) string { return span(l, Row{"v": v}.I("v")) } }
}

const reportCols = "r.code,r.place,r.grp,r.component,r.bags,r.urgency,r.source,r.status,r.created_at,r.verified_at,r.first_accept_at,r.closed_at,r.wave," + counts

func (s *service) reportRows(c *ctx, days int64) ([]Row, error) {
	x := s.scope(c)
	return s.a.DB.All("SELECT "+reportCols+" FROM requests r WHERE r.workspace_id=? AND r.created_at>? AND r.status<>'rejected' AND "+x.requests()+" ORDER BY r.id", x.ws, platform.Now()-days*86400)
}

func daysOf(c *ctx) int64 {
	if n := num(c.F("days")); n == 30 || n == 365 {
		return n
	}
	return 90
}

func (s *service) summary(c *ctx, days int64) (Slice, []Slice, []Slice, []platform.Point, error) {
	rows, err := s.reportRows(c, days)
	all, dist, grp := Slice{}, map[int64]*Slice{}, map[string]*Slice{}
	weeks := map[string]int64{}
	for _, r := range rows {
		all.add(r)
		d := r.I("place") / 100
		if dist[d] == nil {
			dist[d] = &Slice{Name: districtName(c.Lang, d)}
		}
		dist[d].add(r)
		if grp[r.S("grp")] == nil {
			grp[r.S("grp")] = &Slice{Name: r.S("grp")}
		}
		grp[r.S("grp")].add(r)
		weeks[dayOf(r.I("created_at"))]++
	}
	ds, gs := []Slice{}, []Slice{}
	for _, v := range dist {
		ds = append(ds, *v)
	}
	sort.Slice(ds, func(i, j int) bool {
		if ds[i].Bags != ds[j].Bags {
			return ds[i].Bags > ds[j].Bags
		}
		return ds[i].Name < ds[j].Name
	})
	for _, g := range groups {
		if grp[g] != nil {
			gs = append(gs, *grp[g])
		}
	}
	bars := []platform.Point{}
	step := max(1, int(days)/12)
	for i := int(days) - 1; i >= 0; i -= step {
		n := int64(0)
		for k := 0; k < step && i-k >= 0; k++ {
			n += weeks[addDays(today(), k-i)]
		}
		t, _ := parseDay(addDays(today(), -i))
		label, _ := cutLast(platform.Date(c.Lang, t)) // without the year
		bars = append(bars, platform.Point{Label: label, N: n})
	}
	return all, ds, gs, bars, err
}

func (s *service) reportRoutes() {
	a := s.a
	a.Member("GET /app/reports", "viewer", func(c *ctx) error {
		days := daysOf(c)
		all, ds, gs, bars, err := s.summary(c, days)
		if err != nil {
			return err
		}
		x := s.scope(c)
		d := Row{"Title": "Reports", "Days": days, "All": all, "Districts": ds, "Groups": gs, "Bars": bars, "Staff": c.Can("editor")}
		if c.Can("editor") {
			since := platform.Now() - days*86400
			d["Answers"], _ = a.DB.All("SELECT a.status,COUNT(*) AS n FROM asks a JOIN requests r ON r.id=a.request_id WHERE a.workspace_id=? AND a.asked_at>? AND a.status<>'asked' AND "+x.requests()+" GROUP BY a.status ORDER BY n DESC", x.ws, since)
			d["Asked"] = a.DB.Int("SELECT COUNT(*) FROM asks a JOIN requests r ON r.id=a.request_id WHERE a.workspace_id=? AND a.asked_at>? AND "+x.requests(), x.ws, since)
		}
		return c.Render("reports", d)
	})
	a.Member("GET /app/reports/requests.csv", "viewer", func(c *ctx) error {
		rows, err := s.reportRows(c, daysOf(c))
		if err != nil {
			return err
		}
		c.Audit("report.export", "requests")
		stamp := func(n int64) string {
			if n == 0 {
				return ""
			}
			return at(n).Format(time.RFC3339)
		}
		return table(c, "requests.csv", []string{"code", "district", "upazila", "group", "component", "bags", "urgency", "source", "status", "created", "checked", "first_acceptance", "closed", "waves", "asked", "accepted", "gave"}, len(rows), func(i int) []string {
			r := rows[i]
			return []string{r.S("code"), districtName("en", r.I("place")/100), upazilas[r.I("place")].En, r.S("grp"), r.S("component"), r.S("bags"), r.S("urgency"), r.S("source"), r.S("status"), stamp(r.I("created_at")), stamp(r.I("verified_at")), stamp(r.I("first_accept_at")), stamp(r.I("closed_at")), r.S("wave"), r.S("asked"), r.S("accepted"), r.S("gave")}
		})
	})
	a.Member("GET /app/reports/donors.csv", "editor", func(c *ctx) error {
		x := s.scope(c)
		rows, err := a.DB.All("SELECT d.*,(SELECT COUNT(*) FROM donations g WHERE g.donor_id=d.id) AS gave FROM donors d WHERE d.workspace_id=? AND "+x.donors()+" ORDER BY d.id", x.ws)
		if err != nil {
			return err
		}
		c.Audit("report.export", "donors")
		rules := rulesOf(s.org(x.ws))
		// no name, number, email, birth date or code: a line cannot be traced to a person
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].I("place") != rows[j].I("place") {
				return rows[i].I("place") < rows[j].I("place")
			}
			return rows[i].S("grp") < rows[j].S("grp")
		})
		return table(c, "donors.csv", []string{"district", "group", "age_band", "status", "eligible_today", "donations"}, len(rows), func(i int) []string {
			d := rows[i]
			b, _ := parseDay(d.S("birth"))
			band := map[bool]string{true: "under 30", false: "30 and over"}[ageOn(b, at(platform.Now())) < 30]
			return []string{districtName("en", d.I("place")/100), d.S("grp"), band, d.S("status"), map[bool]string{true: "yes", false: "no"}[rules.check(d, s.deferralsOf(d.I("id")), today()).OK], d.S("gave")}
		})
	})
}

func table(c *ctx, name string, head []string, n int, line func(int) []string) error {
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w := csv.NewWriter(c.W)
	_ = w.Write(head)
	for i := range n {
		_ = w.Write(line(i))
	}
	w.Flush()
	return w.Error()
}

// cutLast splits a text at its last space.
func cutLast(s string) (string, string) {
	i := strings.LastIndex(s, " ")
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i+1:]
}
