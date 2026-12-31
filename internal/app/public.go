package app

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// publicCols are the only columns of a request that a public page reads.
const publicCols = "r.id,r.workspace_id,r.code,r.patient,r.hospital,r.hospital_bn,r.place,r.grp,r.component,r.bags,r.reserve,r.allow,r.needed_at,r.urgency,r.status,r.token,r.verified_at,r.created_at"

func (s *service) publicRequests(where string, args ...any) ([]Row, error) {
	rs, err := s.a.DB.All("SELECT "+publicCols+","+counts+",o.slug,o.name_bn,w.name FROM requests r JOIN org o ON o.workspace_id=r.workspace_id JOIN workspaces w ON w.id=o.workspace_id WHERE w.status='active' AND "+where, args...)
	for _, r := range rs {
		r["patient"] = initialsOf(r.S("patient"))
	}
	return rs, err
}

func (s *service) bySlug(c *ctx) (Row, error) {
	o, err := s.a.DB.One("SELECT o.*,w.name FROM org o JOIN workspaces w ON w.id=o.workspace_id WHERE o.slug=? AND w.status='active'", c.R.PathValue("slug"))
	if err == nil && o == nil {
		err = platform.ErrNotFound
	}
	return o, err
}

func init() {
	platform.Private = append(platform.Private, "/d/", "/a/", "/n/", "/donor", "/pass/")
}

func (s *service) publicRoutes() {
	a := s.a
	a.Public("GET /find", func(c *ctx) error {
		where, args := "r.status='open' AND o.listed=1", []any{}
		if g := c.F("grp"); g != "" {
			where, args = where+" AND r.grp=?", append(args, g)
		}
		if d := num(c.F("district")); d > 0 {
			where, args = where+" AND r.place/100=?", append(args, d)
		}
		rs, err := s.publicRequests(where+" ORDER BY r.needed_at LIMIT 60", args...)
		if err != nil {
			return err
		}
		gs, err := a.DB.All("SELECT o.*,w.name FROM org o JOIN workspaces w ON w.id=o.workspace_id WHERE o.listed=1 AND w.status='active' AND EXISTS(SELECT 1 FROM donors d WHERE d.workspace_id=o.workspace_id) ORDER BY w.name")
		if err != nil {
			return err
		}
		return c.Render("find", Row{"Title": "Open blood requests", "Rows": rs, "Groups": gs, "Grp": c.F("grp"), "District": num(c.F("district"))})
	})
	a.Public("GET /compatibility", func(c *ctx) error {
		type cell struct{ Same, OK bool }
		type line struct {
			G     string
			Cells []cell
		}
		type table struct {
			Name  string
			Lines []line
		}
		ts := []table{}
		for _, comp := range []string{"red", "plasma", "platelets"} {
			t := table{Name: comp}
			for _, d := range groups {
				l := line{G: d}
				for _, p := range groups {
					l.Cells = append(l.Cells, cell{d == p, compatible(comp, d, p)})
				}
				t.Lines = append(t.Lines, l)
			}
			ts = append(ts, t)
		}
		return c.Render("compatibility", Row{"Title": "Who can give blood to whom?", "Tables": ts})
	})
	a.Public("GET /g/{slug}", func(c *ctx) error {
		o, err := s.bySlug(c)
		if err != nil {
			return err
		}
		ws := o.I("workspace_id")
		rs, err := s.publicRequests("r.status='open' AND r.workspace_id=? ORDER BY r.needed_at LIMIT 40", ws)
		if err != nil {
			return err
		}
		camps, _ := a.DB.All("SELECT c.*,(SELECT COUNT(*) FROM camp_regs g WHERE g.camp_id=c.id AND g.status<>'cancelled') AS taken FROM camps c WHERE workspace_id=? AND status='open' AND day>=? ORDER BY day", ws, today())
		ap, _ := a.DB.All("SELECT a.*,h.name,h.name_bn,h.place,h.phone,h.address FROM appeals a JOIN hospitals h ON h.id=a.hospital_id WHERE a.workspace_id=? AND a.status='open' AND a.until>=? ORDER BY a.id DESC", ws, today())
		return c.Render("group", Row{"Title": pick(c.Lang, o, "name"), "O": o, "Rows": rs, "Camps": camps, "Appeals": ap, "Donors": a.DB.Int("SELECT COUNT(*) FROM donors WHERE workspace_id=? AND status='active'", ws), "Gave": a.DB.Int("SELECT COUNT(*) FROM donations WHERE workspace_id=? AND day>?", ws, addDays(today(), -365))})
	})
	a.Public("GET /g/{slug}/donor", func(c *ctx) error {
		o, err := s.bySlug(c)
		if err != nil {
			return err
		}
		var r Row
		if t := c.F("for"); t != "" {
			if rs, _ := s.publicRequests("r.token=? AND r.workspace_id=? AND r.status='open'", t, o.I("workspace_id")); len(rs) > 0 {
				r = rs[0]
			}
		}
		return c.Render("donor_join", Row{"Title": "Become a blood donor", "O": o, "D": Row{"grp": c.F("grp"), "travel_km": int64(15), "contact_by": "call", "lang": c.Lang, "last_comp": "whole"}, "Contacts": contacts, "MinWeight": o.I("min_weight"), "Today": today(), "For": r})
	})
	a.Public("POST /g/{slug}/donor", func(c *ctx) error {
		o, err := s.bySlug(c)
		if err != nil {
			return err
		}
		if c.F("website") != "" {
			return c.Go("/g/"+o.S("slug"), "Thank you.")
		}
		if !a.Allow("join:"+c.IP(), 6, time.Hour) {
			return c.Oops("Too many sign-ups from this address. Please try again later.")
		}
		if c.F("consent") != "1" {
			return c.Oops("Please read the text and tick that you agree.")
		}
		rec, err := donorForm(c, c.F)
		if err != nil {
			return err
		}
		if p := c.R.FormValue("password"); p != "" {
			if len(p) < 8 || len(p) > 200 {
				return c.Oops("Use a password of at least 8 characters.")
			}
			rec["pass"] = platform.HashPassword(p)
		}
		id, tok, err := s.join(c, o.I("workspace_id"), rec, 0)
		if err != nil {
			return err
		}
		if rec.S("email") != "" {
			a.MailPrivate(rec.S("email"), platform.T(c.Lang, subjects["link"]), platform.T(c.Lang, "Your private donor page: %s Keep this link for yourself.", a.Cfg.BaseURL+"/d/"+tok))
		}
		_ = id
		return c.Go("/d/"+tok, "Welcome! This page is your private donor page. Save its address.")
	})
	a.Public("GET /g/{slug}/request", func(c *ctx) error {
		o, err := s.bySlug(c)
		if err != nil {
			return err
		}
		hs, _ := a.DB.All("SELECT * FROM hospitals WHERE workspace_id=? ORDER BY name", o.I("workspace_id"))
		return c.Render("ask_blood", Row{"Title": "Ask for blood", "O": o, "Hospitals": hs, "Soon": at(platform.Now() + 6*3600).Format("2006-01-02T15:00")})
	})
	a.Public("POST /g/{slug}/request", func(c *ctx) error {
		o, err := s.bySlug(c)
		if err != nil {
			return err
		}
		if c.F("website") != "" {
			return c.Go("/g/"+o.S("slug"), "Thank you.")
		}
		if !a.Allow("need:"+c.IP(), 5, time.Hour) {
			return c.Oops("Too many requests from this address. Please call the group.")
		}
		if c.F("consent") != "1" {
			return c.Oops("Please read the text and tick that you agree.")
		}
		in := inputOf(c, c.F)
		in.Source, in.User = "public", 0
		if err := proofOf(c, &in); err != nil {
			return err
		}
		_, tok, err := s.create(c, o, in)
		if err != nil {
			return err
		}
		if in.ContactEmail != "" {
			a.MailPrivate(in.ContactEmail, platform.T(c.Lang, "Your blood request"), platform.T(c.Lang, "Follow your request on this private page: %s", a.Cfg.BaseURL+"/n/"+tok))
		}
		return c.Go("/n/"+tok, "Your request has arrived. Save the address of this page: here you see every answer.")
	})
	a.Public("GET /r/{token}", func(c *ctx) error {
		rs, err := s.publicRequests("r.token=? AND r.status NOT IN('new','rejected')", c.R.PathValue("token"))
		if err != nil {
			return err
		}
		if len(rs) == 0 {
			return platform.ErrNotFound
		}
		r := rs[0]
		return c.Render("request_public", Row{"Title": c.Say("%s blood needed", r.S("grp")), "R": r, "Share": s.shareText(c.Lang, r), "Donors": donorsFor(r.S("component"), r.S("grp"), r.B("allow")), "Link": a.Cfg.BaseURL + "/r/" + r.S("token"), "Now": platform.Now(), "Full": r.I("accepted")+r.I("gave") >= r.I("bags")+r.I("reserve")})
	})
	a.Public("GET /report", func(c *ctx) error {
		return c.Render("report", Row{"Title": "Report a problem", "R": c.F("r"), "A": c.F("a"), "G": c.F("g"), "Kinds": kinds})
	})
	a.Public("POST /report", s.report)

	// the donor's answer to one request
	ask := func(c *ctx) (Row, Row, Row, Row, error) {
		if !a.Allow("page:"+c.IP(), 240, time.Minute) {
			return nil, nil, nil, nil, c.Oops("Too many requests. Please wait a minute.")
		}
		k, _ := a.DB.One("SELECT * FROM asks WHERE token=? AND donor_id>0", c.R.PathValue("token"))
		if k == nil {
			return nil, nil, nil, nil, platform.ErrNotFound
		}
		r, _ := a.DB.One("SELECT r.*,"+counts+" FROM requests r WHERE r.id=?", k.I("request_id"))
		d, _ := a.DB.One("SELECT id,name,grp,lang,place FROM donors WHERE id=?", k.I("donor_id"))
		if r == nil || d == nil {
			return nil, nil, nil, nil, platform.ErrNotFound
		}
		return k, r, d, s.org(k.I("workspace_id")), nil
	}
	a.Public("GET /a/{token}", func(c *ctx) error {
		k, r, d, o, err := ask(c)
		if err != nil {
			return err
		}
		yes := k.S("status") == "accepted" && r.S("status") == "open"
		show := Row{}
		for _, f := range []string{"code", "grp", "component", "bags", "hospital", "hospital_bn", "place", "needed_at", "urgency", "status", "gave", "accepted", "note", "token"} {
			show[f] = r[f]
		}
		if yes { // the contact leaves the server only after the donor has accepted
			show["contact_name"], show["contact_phone"], show["ward"], show["patient"] = r["contact_name"], r["contact_phone"], r["ward"], r["patient"]
		}
		full := r.I("accepted")+r.I("gave") >= r.I("bags")+r.I("reserve")
		return c.Render("answer", Row{"Title": "Can you give blood?", "K": k, "R": show, "D": d, "O": o, "Yes": yes, "Full": full, "Open": r.S("status") == "open", "Token": c.R.PathValue("token"), "Exact": d.S("grp") == r.S("grp")})
	})
	a.Public("POST /a/{token}", func(c *ctx) error {
		k, _, _, _, err := ask(c)
		if err != nil {
			return err
		}
		if !a.Allow("ans:"+k.S("id"), 20, time.Hour) {
			return c.Oops("Too many changes. Please try again later.")
		}
		self, msg := "/a/"+c.R.PathValue("token"), ""
		switch c.F("do") {
		case "accept":
			err, msg = s.answer(k.I("id"), "accept", 0, "", "link"), "Thank you! The contact is below."
		case "later":
			err, msg = s.answer(k.I("id"), "later", num(c.F("hours")), "", "link"), "All right. We will ask you again."
		case "no":
			err, msg = s.answer(k.I("id"), "no", 0, c.F("why"), "link"), "Thank you for telling us. That helps, because we can ask somebody else at once."
		default:
			return platform.ErrNotFound
		}
		if errors.Is(err, errEnough) {
			return c.Go(self, "Enough donors have accepted already. Thank you for being ready.")
		}
		if err != nil {
			return err
		}
		return c.Go(self, msg)
	})

	// the family's private page
	need := func(c *ctx) (Row, error) {
		if !a.Allow("page:"+c.IP(), 240, time.Minute) {
			return nil, c.Oops("Too many requests. Please wait a minute.")
		}
		r, _ := a.DB.One("SELECT r.*,"+counts+" FROM requests r WHERE r.secret_hash=?", platform.Hash(c.R.PathValue("token")))
		if r == nil || r.B("erased") {
			return nil, platform.ErrNotFound
		}
		return r, nil
	}
	a.Public("GET /n/{token}", func(c *ctx) error {
		r, err := need(c)
		if err != nil {
			return err
		}
		ks, err := a.DB.All("SELECT a.id,a.status,a.answered_at,a.km,d.name,d.phone,d.grp,(SELECT COUNT(*) FROM reveals v WHERE v.ask_id=a.id AND v.who='family') AS seen FROM asks a JOIN donors d ON d.id=a.donor_id WHERE a.request_id=? AND a.status IN('accepted','gave') ORDER BY a.answered_at", r.I("id"))
		if err != nil {
			return err
		}
		live := r.S("status") == "open"
		for _, k := range ks {
			if k.I("seen") == 0 || !live {
				k["phone"] = ""
			}
			k["name"] = firstName(k.S("name"))
		}
		return c.Render("need", Row{"Title": "Your blood request", "R": r, "Rows": ks, "O": s.org(r.I("workspace_id")), "Token": c.R.PathValue("token"), "Live": live, "Share": s.shareText(c.Lang, r), "Link": a.Cfg.BaseURL + "/r/" + r.S("token")})
	})
	a.Public("POST /n/{token}", func(c *ctx) error {
		r, err := need(c)
		if err != nil {
			return err
		}
		self := "/n/" + c.R.PathValue("token")
		switch c.F("do") {
		case "show":
			k, _ := a.DB.One("SELECT * FROM asks WHERE id=? AND request_id=? AND status IN('accepted','gave')", num(c.F("ask")), r.I("id"))
			if k == nil || r.S("status") != "open" {
				return c.Oops("This number is not available.")
			}
			if a.DB.Int("SELECT COUNT(*) FROM reveals WHERE ask_id=? AND who='family'", k.I("id")) == 0 {
				if err := s.open(k, 0, "family", r.S("code"), c.IP()); err != nil {
					return err
				}
			}
			return c.Go(self, "")
		case "enough", "cancel":
			to := map[string]string{"enough": "fulfilled", "cancel": "cancelled"}[c.F("do")]
			if err := s.close(r.I("id"), to, "by the family"); err != nil {
				return err
			}
			s.tell(r.I("workspace_id"), r, "/app/requests/"+r.S("id"), "%s: closed by the family", r.S("code"))
			return c.Go(self, "The request is closed.")
		}
		return platform.ErrNotFound
	})
	a.Public("GET /card/{token}", func(c *ctx) error {
		g, _ := a.DB.One("SELECT g.*,d.name,d.sex FROM donations g JOIN donors d ON d.id=g.donor_id WHERE g.card=?", c.R.PathValue("token"))
		if g == nil {
			return platform.ErrNotFound
		}
		o := s.org(g.I("workspace_id"))
		n := a.DB.Int("SELECT COUNT(*) FROM donations WHERE donor_id=? AND (day<? OR (day=? AND id<=?))", g.I("donor_id"), g.S("day"), g.S("day"), g.I("id"))
		var b *Badge
		if l := earned(n); len(l) > 0 {
			b = &l[len(l)-1]
		}
		return c.Render("card", Row{"Title": "Thank you", "G": g, "O": o, "N": n, "Badge": b, "Next": rulesOf(o).nextAfter(g.S("day"), g.S("component"), g.S("sex")), "Link": a.Cfg.BaseURL + "/card/" + g.S("card")})
	})
}

var kinds = []string{"money", "fake", "rude", "privacy", "other"}

// report stores a complaint. The reference is a public or private link, never a number from the form.
func (s *service) report(c *ctx) error {
	if c.F("website") != "" {
		return c.Go("/", "Thank you.")
	}
	if !s.a.Allow("report:"+c.IP(), 6, time.Hour) {
		return c.Oops("Too many messages. Please try again later.")
	}
	if !slices.Contains(kinds, c.F("kind")) || len([]rune(c.F("body"))) < 5 {
		return c.Oops("Choose what happened and describe it in a sentence.")
	}
	rec := Row{"kind": c.F("kind"), "body": platform.Trunc(2000, c.F("body")), "contact": platform.Trunc(120, c.F("contact")), "created_at": platform.Now()}
	if k, _ := s.a.DB.One("SELECT id,request_id,workspace_id FROM asks WHERE token=?", c.F("a")); k != nil {
		rec["workspace_id"], rec["request_id"], rec["ask_id"] = k["workspace_id"], k["request_id"], k["id"]
	} else if r, _ := s.a.DB.One("SELECT id,workspace_id FROM requests WHERE token=?", c.F("r")); r != nil {
		rec["workspace_id"], rec["request_id"] = r["workspace_id"], r["id"]
	} else if o, _ := s.a.DB.One("SELECT workspace_id FROM org WHERE slug=?", c.F("g")); o != nil {
		rec["workspace_id"] = o["workspace_id"]
	} else {
		return c.Oops("Please open the report link on the request or on the page of the group.")
	}
	if _, err := s.a.DB.Insert("abuse", rec); err != nil {
		return err
	}
	ws := rec.I("workspace_id")
	s.a.NotifyWorkspace(ws, "manager", "New report: "+strings.ToLower(words[rec.S("kind")]), "/app/safety")
	s.publish(ws, "safety")
	return c.Go("/report/thanks", "")
}
