package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

var contacts = []string{"call", "sms", "whatsapp", "email", "message"}

func (s *service) blocked(ws int64, phone string) bool {
	return s.a.DB.Int("SELECT COUNT(*) FROM blocks WHERE workspace_id=? AND hash=?", ws, s.phoneHash(phone)) > 0
}

// phoneHash is keyed, so that the block list cannot be turned back into numbers without the secret.
func (s *service) phoneHash(phone string) string {
	return platform.Hash("phone:" + s.a.Cfg.Secret + ":" + phone)
}

// donorForm reads and checks the fields that donors and volunteers fill in.
func donorForm(c *ctx, f func(string) string) (Row, error) {
	phone, ok := cleanPhone(f("phone"))
	b, bok := parseDay(f("birth"))
	last := f("last_day")
	_, lok := parseDay(last)
	_, place := upazilas[num(f("place"))]
	switch {
	case strings.TrimSpace(f("name")) == "":
		return nil, c.Oops("Enter a name.")
	case !ok:
		return nil, c.Oops("Enter a mobile number such as 01700-000000.")
	case f("email") != "" && !anEmail.MatchString(f("email")):
		return nil, c.Oops("Enter a valid email address or leave it empty.")
	case !slices.Contains(groups, f("grp")):
		return nil, c.Oops("Choose a blood group.")
	case f("sex") != "male" && f("sex") != "female":
		return nil, c.Oops("Choose male or female. The waiting time after a donation differs.")
	case !bok || ageOn(b, at(platform.Now())) < 16 || ageOn(b, at(platform.Now())) > 90:
		return nil, c.Oops("Enter your date of birth. Donors must be at least 16 to sign up.")
	case !place:
		return nil, c.Oops("Choose an upazila or thana.")
	case last != "" && (!lok || last > today()):
		return nil, c.Oops("The last donation cannot be in the future.")
	case !slices.Contains(contacts, f("contact_by")) || (f("contact_by") == "email" && f("email") == ""):
		return nil, c.Oops("Choose how we may contact you. For email, add an address.")
	}
	km := num(f("travel_km"))
	if km < 1 || km > 300 {
		km = 15
	}
	comp := f("last_comp")
	if !slices.Contains(components, comp) {
		comp = "whole"
	}
	l := f("lang")
	if l != "en" {
		l = "bn"
	}
	return Row{"name": platform.Trunc(80, f("name")), "phone": phone, "email": strings.ToLower(f("email")), "grp": f("grp"), "sex": f("sex"), "birth": f("birth"), "weight_ok": f("weight_ok") == "1", "place": num(f("place")), "travel_km": km, "last_day": last, "last_comp": comp, "contact_by": f("contact_by"), "lang": l}, nil
}

// join adds a donor and returns the token of the private page.
func (s *service) join(c *ctx, ws int64, rec Row, by int64) (int64, string, error) {
	if s.blocked(ws, rec.S("phone")) || s.a.DB.Int("SELECT COUNT(*) FROM donors WHERE workspace_id=? AND phone=?", ws, rec.S("phone")) > 0 {
		return 0, "", c.Oops("This number could not be registered. If you signed up before, open your private link or sign in with your number.")
	}
	w, err := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if err != nil {
		return 0, "", err
	}
	if lim, ok := s.a.PlanOf(w).Limits["donors"]; ok && lim >= 0 && s.a.DB.Int("SELECT COUNT(*) FROM donors WHERE workspace_id=?", ws) >= lim {
		s.a.NotifyWorkspace(ws, "manager", "The donor list of your plan is full. New donors cannot sign up.", "/app/billing")
		return 0, "", c.Oops("The donor list of this group is full at the moment. Please call the group.")
	}
	tok, now := platform.Token(18), platform.Now()
	rec["workspace_id"], rec["code"], rec["token"], rec["token_hash"], rec["consent_at"], rec["consent_by"], rec["created_at"] = ws, "", s.a.Seal(tok), platform.Hash(tok), now, by, now
	id, err := s.a.DB.Insert("donors", rec)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, "", c.Oops("This number could not be registered. If you signed up before, open your private link or sign in with your number.")
		}
		return 0, "", err
	}
	_, err = s.a.DB.Run("UPDATE donors SET code=? WHERE id=?", fmt.Sprintf("D-%04d", id), id)
	s.publish(ws, "donors")
	return id, tok, err
}

func (s *service) deferralsOf(donor int64) []Row {
	rs, _ := s.a.DB.All("SELECT * FROM deferrals WHERE donor_id=? AND until>? ORDER BY until DESC", donor, today())
	return rs
}

func (s *service) byToken(c *ctx) (Row, Row, error) {
	if !s.a.Allow("page:"+c.IP(), 240, time.Minute) {
		return nil, nil, c.Oops("Too many requests. Please wait a minute.")
	}
	d, err := s.a.DB.One("SELECT * FROM donors WHERE token_hash=?", platform.Hash(c.R.PathValue("token")))
	if err != nil || d == nil {
		return nil, nil, platform.ErrNotFound
	}
	return d, s.org(d.I("workspace_id")), nil
}

func (s *service) addDeferral(c *ctx, d Row) error {
	r, _ := s.a.DB.One("SELECT * FROM deferral_reasons WHERE id=? AND workspace_id=?", num(c.F("reason")), d.I("workspace_id"))
	since := c.F("since")
	if _, ok := parseDay(since); r == nil || !ok || since > today() {
		return c.Oops("Choose a reason and the day it happened or ended.")
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM deferrals WHERE donor_id=?", d.I("id")) > 40 {
		return c.Oops("There are already many entries.")
	}
	_, err := s.a.DB.Insert("deferrals", Row{"workspace_id": d.I("workspace_id"), "donor_id": d.I("id"), "reason": r.S("name"), "reason_bn": r.S("name_bn"), "since": since, "until": addDays(since, int(r.I("days"))), "created_at": platform.Now()})
	return err
}

func (s *service) setPause(c *ctx, d Row) error {
	p := c.F("pause")
	switch p {
	case "always", "":
	case "30", "90", "180":
		p = addDays(today(), int(num(p)))
	default:
		return c.Oops("Choose how long you want to pause.")
	}
	_, err := s.a.DB.Run("UPDATE donors SET pause_until=? WHERE id=?", p, d.I("id"))
	return err
}

func (s *service) setAreas(c *ctx, d Row) error {
	l := ids(d.S("reach"))
	if x := num(c.F("remove")); x > 0 {
		l = slices.DeleteFunc(l, func(n int64) bool { return n == x })
	} else if x := num(c.F("area")); !validArea(x) || len(l) >= 12 {
		return c.Oops("Choose an area. At most twelve are possible.")
	} else if !slices.Contains(l, x) {
		l = append(l, x)
	}
	_, err := s.a.DB.Run("UPDATE donors SET reach=? WHERE id=?", joinIDs(l), d.I("id"))
	return err
}

// erase removes a person and keeps only numbers without a name.
func (s *service) erase(d Row) error {
	id := d.I("id")
	return s.atomic(func(t tx) error {
		if t.num("SELECT COUNT(*) FROM asks WHERE donor_id=? AND status='accepted'", id) > 0 {
			return platform.UserError("You have accepted a request. Withdraw first, so that the patient gets another donor.")
		}
		for _, q := range []string{
			"UPDATE asks SET donor_id=0,token=token||'-gone-'||id,reason='',status=CASE WHEN status IN('asked','later') THEN 'released' ELSE status END WHERE donor_id=?",
			"UPDATE donations SET donor_id=0,card=card||'-gone-'||id WHERE donor_id=?",
			"UPDATE calls SET donor_id=0,note='' WHERE donor_id=?",
			"UPDATE camp_regs SET donor_id=0,name='',phone='',email='',token=token||'-gone-'||id WHERE donor_id=?",
			"DELETE FROM deferrals WHERE donor_id=?", "DELETE FROM reveals WHERE donor_id=?", "DELETE FROM messages WHERE donor_id=?", "DELETE FROM donors WHERE id=?",
		} {
			if _, err := t.run(q, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// export collects everything that is stored about a donor.
func (s *service) export(d Row) Row {
	id := d.I("id")
	list := func(q string) []Row { rs, _ := s.a.DB.All(q, id); return rs }
	me := Row{}
	for _, k := range []string{"code", "name", "phone", "email", "grp", "sex", "birth", "weight_ok", "travel_km", "last_day", "last_comp", "pause_until", "contact_by", "lang", "status"} {
		me[k] = d[k]
	}
	me["place"] = placeName("en", d.I("place"))
	reach := []string{}
	for _, n := range ids(d.S("reach")) {
		reach = append(reach, placeName("en", n))
	}
	me["further_areas"], me["consent_at"], me["signed_up_at"] = reach, at(d.I("consent_at")).Format(time.RFC3339), at(d.I("created_at")).Format(time.RFC3339)
	return Row{"donor": me, "exported_at": time.Now().In(platform.Zone).Format(time.RFC3339),
		"waiting_periods": list("SELECT reason,since,until FROM deferrals WHERE donor_id=?"),
		"requests":        list("SELECT r.code,r.hospital,a.status,datetime(a.asked_at,'unixepoch') AS asked_utc,datetime(NULLIF(a.answered_at,0),'unixepoch') AS answered_utc,a.via,a.reason FROM asks a JOIN requests r ON r.id=a.request_id WHERE a.donor_id=?"),
		"donations":       list("SELECT day,component,at_name AS place FROM donations WHERE donor_id=?"),
		"calls":           list("SELECT result,note,datetime(created_at,'unixepoch') AS at_utc FROM calls WHERE donor_id=?"),
		"number_opened":   list("SELECT who,reason,datetime(created_at,'unixepoch') AS at_utc FROM reveals WHERE donor_id=?"),
		"messages":        list("SELECT kind,channel,status,body,datetime(created_at,'unixepoch') AS at_utc FROM messages WHERE donor_id=?"),
		"camps":           list("SELECT c.name,c.day,g.slot AS minute_of_day,g.status FROM camp_regs g JOIN camps c ON c.id=g.camp_id WHERE g.donor_id=?")}
}

func (s *service) reasons(ws int64) []Row {
	rs, _ := s.a.DB.All("SELECT * FROM deferral_reasons WHERE workspace_id=? ORDER BY name", ws)
	return rs
}

func (s *service) donorRoutes() {
	a := s.a
	// the donor's own page
	a.Public("GET /d/{token}", func(c *ctx) error {
		d, o, err := s.byToken(c)
		if err != nil {
			return err
		}
		id := d.I("id")
		asks, err := a.DB.All("SELECT a.*,r.code,r.grp,r.component,r.hospital,r.hospital_bn,r.place,r.needed_at,r.status AS rstatus FROM asks a JOIN requests r ON r.id=a.request_id WHERE a.donor_id=? ORDER BY a.asked_at DESC LIMIT 12", id)
		if err != nil {
			return err
		}
		gave, _ := a.DB.All("SELECT * FROM donations WHERE donor_id=? ORDER BY day DESC", id)
		seen, _ := a.DB.All("SELECT v.*,r.code FROM reveals v LEFT JOIN requests r ON r.id=v.request_id WHERE v.donor_id=? ORDER BY v.id DESC LIMIT 20", id)
		rules, defs := rulesOf(o), s.deferralsOf(id)
		v := rules.check(d, translated(c.Lang, defs), today())
		// open requests nearby that this donor could answer without being asked first
		near := []Row{}
		if v.OK && d.S("status") == "active" {
			rs, _ := a.DB.All("SELECT r.*,"+counts+" FROM requests r WHERE r.workspace_id=? AND r.status='open' AND r.needed_at>? AND NOT EXISTS(SELECT 1 FROM asks a WHERE a.request_id=r.id AND a.donor_id=?) ORDER BY r.needed_at", o.I("workspace_id"), platform.Now(), id)
			for _, r := range rs {
				if (d.S("grp") == r.S("grp") || r.B("allow") && compatible(r.S("component"), d.S("grp"), r.S("grp"))) && r.I("accepted")+r.I("gave") < r.I("bags")+r.I("reserve") && (distance(d.I("place"), r.I("place")) <= float64(d.I("travel_km")) || covers(ids(d.S("reach")), r.I("place"))) {
					near = append(near, r)
				}
			}
		}
		return c.Render("donor_me", Row{"Title": "Your donor page", "D": d, "O": o, "Asks": asks, "Gave": gave, "Seen": seen, "V": v, "Defs": defs, "Reasons": s.reasons(o.I("workspace_id")), "Badges": badges, "N": int64(len(gave)), "Near": near, "Token": c.R.PathValue("token"), "Contacts": contacts, "Today": today(), "MinWeight": rules.MinWeight, "From": v.From, "Link": a.Cfg.BaseURL + "/d/" + c.R.PathValue("token")})
	})
	a.Public("POST /d/{token}", func(c *ctx) error {
		d, o, err := s.byToken(c)
		if err != nil {
			return err
		}
		if !a.Allow("edit:"+d.S("id"), 40, time.Hour) {
			return c.Oops("Too many changes. Please try again later.")
		}
		self, msg := "/d/"+c.R.PathValue("token"), "Saved."
		switch c.F("do") {
		case "profile":
			rec, err := donorForm(c, c.F)
			if err != nil {
				return err
			}
			if rec.S("phone") != d.S("phone") {
				rec["checked"] = 0
				if s.blocked(o.I("workspace_id"), rec.S("phone")) || a.DB.Int("SELECT COUNT(*) FROM donors WHERE workspace_id=? AND phone=? AND id<>?", o.I("workspace_id"), rec.S("phone"), d.I("id")) > 0 {
					return c.Oops("This number could not be registered. If you signed up before, open your private link or sign in with your number.")
				}
				if d.S("status") == "unreachable" {
					rec["status"] = "active"
				}
			}
			if err := s.update("donors", d.I("id"), rec); err != nil {
				return err
			}
		case "pause":
			err = s.setPause(c, d)
		case "area":
			err = s.setAreas(c, d)
		case "wait":
			err = s.addDeferral(c, d)
		case "unwait":
			_, err = a.DB.Run("DELETE FROM deferrals WHERE id=? AND donor_id=?", num(c.F("id")), d.I("id"))
		case "password":
			p := c.R.FormValue("password")
			if len(p) < 8 || len(p) > 200 {
				return c.Oops("Use a password of at least 8 characters.")
			}
			_, err = a.DB.Run("UPDATE donors SET pass=? WHERE id=?", platform.HashPassword(p), d.I("id"))
			msg = "Password saved. You can now sign in with your number."
		case "renew":
			tok := platform.Token(18)
			_, err = a.DB.Run("UPDATE donors SET token=?,token_hash=? WHERE id=?", a.Seal(tok), platform.Hash(tok), d.I("id"))
			self, msg = "/d/"+tok, "This is your new private link. The old one no longer works."
		case "offer":
			return s.offer(c, d, o)
		case "erase":
			if c.F("sure") != "1" {
				return c.Oops("Tick the box to confirm that everything will be erased.")
			}
			if err := s.erase(d); err != nil {
				return err
			}
			s.publish(o.I("workspace_id"), "donors")
			return c.Go("/g/"+o.S("slug"), "Everything about you was erased. Thank you for the time you were with us.")
		default:
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		s.publish(o.I("workspace_id"), "donors")
		return c.Go(self, msg)
	})
	a.Public("GET /d/{token}/export.json", func(c *ctx) error {
		d, _, err := s.byToken(c)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
		c.W.Header().Set("Content-Disposition", `attachment; filename="my-donor-data.json"`)
		e := json.NewEncoder(c.W)
		e.SetIndent("", "  ")
		return e.Encode(s.export(d))
	})
	a.Public("GET /donor", func(c *ctx) error { return c.Render("donor_login", Row{"Title": "Donor sign-in"}) })
	a.Public("POST /donor", func(c *ctx) error {
		phone, _ := cleanPhone(c.F("phone"))
		if !a.Allow("dlogin:"+c.IP(), 10, 10*time.Minute) || !a.Allow("dlogin:"+phone, 6, 10*time.Minute) {
			return c.Oops("Too many attempts. Wait ten minutes and try again.")
		}
		rs, err := a.DB.All("SELECT d.* FROM donors d WHERE d.phone=? ORDER BY d.id LIMIT 5", phone)
		if err != nil {
			return err
		}
		if c.F("do") == "link" { // the answer is the same whether the number is known or not
			for _, d := range rs {
				if d.S("email") != "" {
					a.MailPrivate(d.S("email"), platform.T(d.S("lang"), subjects["link"]), platform.T(d.S("lang"), "Your private donor page: %s Keep this link for yourself.", a.Cfg.BaseURL+"/d/"+a.Open(d.S("token"))))
				}
			}
			return c.Go("/donor", "If the number belongs to a donor with an email address, the link is on its way. Without an email address, please call your group.")
		}
		for _, d := range rs {
			if d.S("pass") != "" && platform.CheckPassword(d.S("pass"), c.R.FormValue("password")) {
				return c.Go("/d/"+a.Open(d.S("token")), "")
			}
		}
		if len(rs) == 0 {
			_ = platform.HashPassword("same time") // do not answer faster for unknown numbers
		}
		return c.Oops("The number or the password is incorrect.")
	})

	// donors in the panel
	a.Member("GET /app/donors", "editor", func(c *ctx) error {
		x, args, where := s.scope(c), []any{c.WSID()}, "d.workspace_id=?"
		if g := c.F("grp"); g != "" {
			where, args = where+" AND d.grp=?", append(args, g)
		}
		if p := num(c.F("district")); p > 0 {
			where, args = where+" AND d.place/100=?", append(args, p)
		}
		if q := c.F("q"); q != "" {
			where, args = where+" AND (d.name LIKE ? OR d.code LIKE ?)", append(args, "%"+q+"%", "%"+q+"%")
		}
		rows, err := a.DB.All("SELECT d.*,(SELECT COUNT(*) FROM donations g WHERE g.donor_id=d.id) AS gave FROM donors d WHERE "+where+" AND "+x.donors()+" ORDER BY d.id DESC LIMIT 5000", args...)
		if err != nil {
			return err
		}
		o, defs := s.org(x.ws), map[int64][]Row{}
		ds, _ := a.DB.All("SELECT * FROM deferrals WHERE workspace_id=? AND until>?", x.ws, today())
		for _, d := range translated(c.Lang, ds) {
			defs[d.I("donor_id")] = append(defs[d.I("donor_id")], d)
		}
		rules, out, can := rulesOf(o), []Row{}, 0
		by := map[string]int64{}
		for _, d := range rows {
			v := rules.check(d, defs[d.I("id")], today())
			d["ok"], d["from"] = v.OK && d.S("status") == "active", v.From
			delete(d, "phone")
			delete(d, "token")
			if d.B("ok") {
				can++
				by[d.S("grp")]++
			}
			if c.F("ready") == "1" && !d.B("ok") {
				continue
			}
			out = append(out, d)
		}
		pg := max(1, num(c.F("page")))
		lo := min(int64(len(out)), (pg-1)*40)
		hi := min(int64(len(out)), pg*40)
		return c.Render("donors", Row{"Title": "Donors", "Rows": out[lo:hi], "Total": len(out), "All": len(rows), "Can": can, "By": by, "Grp": c.F("grp"), "District": num(c.F("district")), "Q": c.F("q"), "Ready": c.F("ready"), "Page": pg, "More": hi < int64(len(out)), "X": x, "O": o, "Next": pg + 1, "Prev": pg - 1})
	})
	a.Member("GET /app/donors/new", "editor", func(c *ctx) error {
		return c.Render("donor_new", Row{"Title": "Register a donor", "D": Row{"travel_km": int64(15), "contact_by": "call", "lang": "bn", "weight_ok": int64(1), "last_comp": "whole"}, "Contacts": contacts, "MinWeight": s.org(c.WSID()).I("min_weight"), "Today": today(), "O": s.org(c.WSID())})
	})
	a.Member("POST /app/donors", "editor", func(c *ctx) error {
		if c.F("consent") != "1" {
			return c.Oops("The donor has to agree first. Read the text to them.")
		}
		x := s.scope(c)
		rec, err := donorForm(c, c.F)
		if err != nil {
			return err
		}
		if !x.All && !covers(x.areas, rec.I("place")) {
			return c.Oops("This place is outside the area of your team.")
		}
		rec["checked"] = 1
		id, _, err := s.join(c, x.ws, rec, c.UID())
		if err != nil {
			return err
		}
		c.Audit("donor.create", fmt.Sprintf("D-%04d", id))
		if err := s.sendLink(id, c.UID()); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/donors/%d", id), "The donor is registered. Give them their private link.")
	})
	a.Member("GET /app/donors/{id}", "editor", func(c *ctx) error {
		d, _, err := s.donor(c, c.ID("id"))
		if err != nil {
			return err
		}
		id, o := d.I("id"), s.org(c.WSID())
		if a.DB.Int("SELECT COUNT(*) FROM reveals WHERE donor_id=? AND user_id=? AND ask_id=0 AND created_at>?", id, c.UID(), platform.Now()-900) == 0 {
			d["phone"] = ""
		}
		asks, _ := a.DB.All("SELECT a.*,r.code,r.grp,r.component,r.hospital,r.hospital_bn FROM asks a JOIN requests r ON r.id=a.request_id WHERE a.donor_id=? ORDER BY a.asked_at DESC LIMIT 20", id)
		gave, _ := a.DB.All("SELECT * FROM donations WHERE donor_id=? ORDER BY day DESC", id)
		seen, _ := a.DB.All("SELECT v.*,r.code FROM reveals v LEFT JOIN requests r ON r.id=v.request_id WHERE v.donor_id=? ORDER BY v.id DESC LIMIT 20", id)
		defs := s.deferralsOf(id)
		link, _ := a.DB.One("SELECT * FROM messages WHERE donor_id=? AND kind='link' AND status='copy' AND by_user=? ORDER BY id DESC LIMIT 1", id, c.UID())
		return c.Render("donor", Row{"Title": d.S("code"), "D": d, "Asks": asks, "Gave": gave, "Seen": seen, "V": rulesOf(o).check(d, translated(c.Lang, defs), today()), "Defs": defs, "Reasons": s.reasons(c.WSID()), "Badges": earned(int64(len(gave))), "N": len(gave), "Today": today(), "LinkMsg": link, "Age": func() int64 { b, _ := parseDay(d.S("birth")); return ageOn(b, at(platform.Now())) }()})
	})
	a.Member("POST /app/donors/{id}", "editor", func(c *ctx) error {
		d, _, err := s.donor(c, c.ID("id"))
		if err != nil {
			return err
		}
		self, msg := fmt.Sprintf("/app/donors/%d", d.I("id")), "Saved."
		switch c.F("do") {
		case "wait":
			err = s.addDeferral(c, d)
		case "unwait":
			_, err = a.DB.Run("DELETE FROM deferrals WHERE id=? AND donor_id=?", num(c.F("id")), d.I("id"))
		case "pause":
			err = s.setPause(c, d)
		case "link": // whoever holds the link sees the number, so this counts as an opening
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			if err = s.open(Row{"workspace_id": d.I("workspace_id"), "donor_id": d.I("id")}, c.UID(), c.User.S("name"), "Private link", c.IP()); err != nil {
				return err
			}
			err, msg = s.sendLink(d.I("id"), c.UID()), "The private link is ready to be sent."
		case "open":
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			if len([]rune(c.F("why"))) < 5 {
				return c.Oops("Write why you need the number. The donor can read it.")
			}
			err, msg = s.open(Row{"workspace_id": d.I("workspace_id"), "donor_id": d.I("id")}, c.UID(), c.User.S("name"), platform.Trunc(160, c.F("why")), c.IP()), ""
		case "gave":
			err = s.walkIn(c, d)
			msg = "The donation is recorded."
		case "status":
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			if !in([]string{"active", "unreachable", "blocked"}, c.F("status")) {
				return c.Oops("Choose a status.")
			}
			_, err = a.DB.Run("UPDATE donors SET status=? WHERE id=?", c.F("status"), d.I("id"))
		case "erase":
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			if err := s.erase(d); err != nil {
				return err
			}
			self, msg = "/app/donors", "The donor was erased."
		default:
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		c.Audit("donor."+c.F("do"), d.S("code"))
		s.publish(c.WSID(), "donors")
		return c.Go(self, msg)
	})
}

// translated puts the Bangla name of a waiting period where the rules look for it.
func translated(lang string, l []Row) []Row {
	for _, d := range l {
		d["reason"] = pick(lang, d, "reason")
	}
	return l
}

func (s *service) update(table string, id int64, r Row) error {
	sets, args := []string{}, []any{}
	for k, v := range r {
		sets, args = append(sets, k+"=?"), append(args, v)
	}
	_, err := s.a.DB.Run("UPDATE "+table+" SET "+strings.Join(sets, ",")+" WHERE id=?", append(args, id)...)
	return err
}

func (s *service) sendLink(id, by int64) error {
	d, err := s.a.DB.One("SELECT * FROM donors WHERE id=?", id)
	if err != nil || d == nil {
		return platform.ErrNotFound
	}
	o := s.org(d.I("workspace_id"))
	body := platform.T(d.S("lang"), "Your private donor page: %s Keep this link for yourself.", s.a.Cfg.BaseURL+"/d/"+s.a.Open(d.S("token")))
	return s.atomic(func(t tx) error { return s.send(t, o, d, 0, 0, "link", body, by) })
}

// walkIn records a donation that did not start with a request.
func (s *service) walkIn(c *ctx, d Row) error {
	day, comp, where := c.F("day"), c.F("component"), c.F("at_name")
	if _, ok := parseDay(day); !ok || day > today() || !slices.Contains(components, comp) || where == "" {
		return c.Oops("Enter the day, what was given and where.")
	}
	o := s.org(d.I("workspace_id"))
	return s.atomic(func(t tx) error {
		if t.num("SELECT COUNT(*) FROM donations WHERE donor_id=? AND day=?", d.I("id"), day) > 0 {
			return platform.UserError("A donation on this day is already recorded.")
		}
		return s.record(t, o, d, Row{"day": day, "component": comp, "place": d.I("place"), "at_name": platform.Trunc(120, where), "confirmed_by": c.UID(), "confirmed_role": c.Role})
	})
}

// offer lets a donor answer an open request without being asked first. The rules are the same.
func (s *service) offer(c *ctx, d, o Row) error {
	r, _ := s.a.DB.One("SELECT * FROM requests WHERE token=? AND workspace_id=? AND status='open'", c.F("request"), o.I("workspace_id"))
	if r == nil {
		return c.Oops("This request is closed. Thank you for looking.")
	}
	if d.S("status") != "active" || !(d.S("grp") == r.S("grp") || r.B("allow") && compatible(r.S("component"), d.S("grp"), r.S("grp"))) {
		return c.Oops("Your blood group does not fit this request.")
	}
	tok := platform.Token(12)
	err := s.atomic(func(t tx) error {
		if old, err := t.one("SELECT token FROM asks WHERE request_id=? AND donor_id=?", r.I("id"), d.I("id")); err != nil || old != nil {
			tok = old.S("token")
			return err
		}
		_, err := t.insert("asks", Row{"workspace_id": o.I("workspace_id"), "request_id": r.I("id"), "donor_id": d.I("id"), "wave": 0, "km": int64(distance(d.I("place"), r.I("place")) + .5), "exact": d.S("grp") == r.S("grp"), "token": tok, "asked_at": platform.Now(), "via": "self"})
		return err
	})
	if err != nil {
		return err
	}
	k, err := s.a.DB.One("SELECT id FROM asks WHERE token=?", tok)
	if err != nil {
		return err
	}
	if err := s.answer(k.I("id"), "accept", 0, "", "self"); errors.Is(err, errEnough) {
		return c.Go("/a/"+tok, "Enough donors have accepted already. Thank you for being ready.")
	} else if err != nil {
		return err
	}
	return c.Go("/a/"+tok, "Thank you! The contact is below.")
}
