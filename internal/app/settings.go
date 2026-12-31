package app

import (
	"net/url"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// limits are the numbers a group may set, with the range that makes sense.
var limits = []struct {
	Col, Label string
	Min, Max   int64
}{
	{"min_age", "Youngest age", 16, 30}, {"max_age", "Oldest age", 40, 80}, {"min_weight", "Lowest weight in kg", 40, 70},
	{"gap_whole_m", "Whole blood, men", 28, 400}, {"gap_whole_f", "Whole blood, women", 28, 400}, {"gap_red_m", "Red cells, men", 28, 400}, {"gap_red_f", "Red cells, women", 28, 400},
	{"gap_platelets_m", "Platelets, men", 2, 400}, {"gap_platelets_f", "Platelets, women", 2, 400}, {"gap_plasma_m", "Plasma, men", 7, 400}, {"gap_plasma_f", "Plasma, women", 7, 400},
	{"per_bag", "Donors asked for each open bag", 1, 20}, {"reserve", "Extra donors in reserve", 0, 5}, {"wait_critical", "Minutes between waves: within hours", 2, 120}, {"wait_urgent", "Minutes between waves: today", 5, 720}, {"wait_normal", "Minutes between waves: planned", 15, 2880},
	{"rest_days", "Days before asking the same donor again", 0, 60}, {"quiet_from", "Quiet from (hour)", 0, 23}, {"quiet_to", "Quiet until (hour)", 0, 23}, {"keep_days", "Days until names in closed requests are erased", 1, 365},
}

func (s *service) settingRoutes() {
	a := s.a
	a.Member("GET /app/rules", "manager", func(c *ctx) error {
		o := s.org(c.WSID())
		return c.Render("rules", Row{"Title": "Rules and settings", "O": o, "Eligible": limits[:11], "Match": limits[11:], "HasKey": o.S("sms_key") != "", "Reasons": s.reasons(c.WSID()), "Base": a.Cfg.BaseURL})
	})
	a.Member("POST /app/rules", "manager", func(c *ctx) error {
		o, rec := s.org(c.WSID()), Row{}
		switch c.F("part") {
		case "eligible", "match":
			l := limits[:11]
			if c.F("part") == "match" {
				l = limits[11:]
			}
			for _, f := range l {
				n := num(c.F(f.Col))
				if c.F(f.Col) == "" || n < f.Min || n > f.Max {
					return c.Oops("%s: enter a number from %s to %s.", c.Say(f.Label), f.Min, f.Max)
				}
				rec[f.Col] = n
			}
		case "page":
			slug := slugOf(c.F("slug"))
			if len(slug) < 3 || a.DB.Int("SELECT COUNT(*) FROM org WHERE slug=? AND workspace_id<>?", slug, c.WSID()) > 0 {
				return c.Oops("This page address is taken or too short.")
			}
			if _, ok := upazilas[num(c.F("place"))]; !ok {
				return c.Oops("Choose an upazila or thana.")
			}
			rec = Row{"slug": slug, "name_bn": platform.Trunc(80, c.F("name_bn")), "about": platform.Trunc(800, c.F("about")), "about_bn": platform.Trunc(800, c.F("about_bn")), "phone": platform.Trunc(40, c.F("phone")), "place": num(c.F("place")), "listed": c.F("listed") == "1"}
		case "script":
			rec = Row{"script": platform.Trunc(2000, c.F("script")), "script_bn": platform.Trunc(2000, c.F("script_bn"))}
		case "sms":
			if !c.Can("owner") {
				return platform.ErrForbidden
			}
			u, err := url.Parse(c.F("sms_url"))
			if c.F("sms_url") != "" && (err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && s.allow))) {
				return c.Oops("The address of the gateway must start with https://.")
			}
			if !in([]string{"json", "form"}, c.F("sms_format")) {
				return c.Oops("Choose a format.")
			}
			key := o.S("sms_key")
			if c.F("sms_url") != o.S("sms_url") {
				key = "" // a stored key never goes to another address
			}
			if v := c.F("sms_key"); v != "" {
				key = a.Seal(v)
			}
			or := func(v, d string) string {
				if v == "" {
					return d
				}
				return platform.Trunc(40, v)
			}
			rec = Row{"sms_url": platform.Trunc(400, c.F("sms_url")), "sms_format": c.F("sms_format"), "sms_to": or(c.F("sms_to"), "to"), "sms_text": or(c.F("sms_text"), "text"), "sms_field": platform.Trunc(40, c.F("sms_field")), "sms_key": key}
		default:
			return platform.ErrNotFound
		}
		cols, args := "", []any{}
		for k, v := range rec {
			if cols != "" {
				cols += ","
			}
			cols, args = cols+k+"=?", append(args, v)
		}
		if _, err := a.DB.Run("UPDATE org SET "+cols+" WHERE workspace_id=?", append(args, c.WSID())...); err != nil {
			return err
		}
		c.Audit("rules."+c.F("part"), "")
		return c.Go("/app/rules", "Saved.")
	})
}
