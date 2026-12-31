package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// candidates ranks everybody who could still be asked for a request.
func (s *service) candidates(r, o Row) ([]Cand, Left, error) {
	gs := donorsFor(r.S("component"), r.S("grp"), r.B("allow"))
	donors, err := s.a.DB.All(`SELECT d.*,
 (SELECT COUNT(*) FROM asks a WHERE a.donor_id=d.id) AS asked,
 (SELECT COUNT(*) FROM asks a WHERE a.donor_id=d.id AND a.status IN('accepted','gave')) AS accepted,
 (SELECT COUNT(*) FROM asks a WHERE a.donor_id=d.id AND a.status='noshow') AS noshow,
 (SELECT COUNT(*) FROM donations g WHERE g.donor_id=d.id) AS gave,
 EXISTS(SELECT 1 FROM asks a WHERE a.donor_id=d.id AND a.status='accepted') AS busy
 FROM donors d WHERE d.workspace_id=? AND d.status='active' AND d.grp IN('`+strings.Join(gs, "','")+`') AND NOT EXISTS(SELECT 1 FROM asks a WHERE a.donor_id=d.id AND a.request_id=?)`, r.I("workspace_id"), r.I("id"))
	if err != nil {
		return nil, nil, err
	}
	day := dayOf(r.I("needed_at"))
	defs, err := s.a.DB.All("SELECT * FROM deferrals WHERE workspace_id=? AND until>?", r.I("workspace_id"), day)
	if err != nil {
		return nil, nil, err
	}
	by := map[int64][]Row{}
	for _, d := range defs {
		by[d.I("donor_id")] = append(by[d.I("donor_id")], d)
	}
	l, left := rank(Need{Group: r.S("grp"), Component: r.S("component"), Day: day, Allow: r.B("allow"), Critical: r.S("urgency") == "critical", Place: r.I("place"), RestDays: o.I("rest_days"), Now: platform.Now()}, rulesOf(o), donors, by)
	return l, left, nil
}

// wave asks the next donors. was is the wave number that the caller has seen. It is compared
// inside the transaction, so two people who press the button together start one wave.
func (s *service) wave(id, was int64, auto bool) (int, error) {
	r, err := s.a.DB.One("SELECT * FROM requests WHERE id=? AND status='open' AND wave=?", id, was)
	if err != nil || r == nil {
		return 0, err
	}
	o, now := s.org(r.I("workspace_id")), platform.Now()
	if auto && r.S("urgency") != "critical" && quiet(hourOf(now), o.I("quiet_from"), o.I("quiet_to")) {
		_, err := s.a.DB.Run("UPDATE requests SET wave_at=? WHERE id=?", morning(now, o.I("quiet_to")), id)
		return 0, err
	}
	cands, _, err := s.candidates(r, o)
	if err != nil {
		return 0, err
	}
	asked, dry := 0, false
	err = s.atomic(func(t tx) error {
		cur, err := t.one("SELECT r.*,"+counts+" FROM requests r WHERE r.id=? AND r.status='open' AND r.wave=?", id, was)
		if err != nil || cur == nil {
			return err
		}
		size := waveSize(cur.I("bags")+cur.I("reserve")-cur.I("gave")-cur.I("accepted"), o.I("per_bag"))
		for _, k := range cands {
			if int64(asked) >= size {
				break
			}
			d := k.D
			if t.num("SELECT COUNT(*) FROM donors WHERE id=? AND status='active' AND last_asked=?", d.I("id"), d.I("last_asked")) == 0 {
				continue // asked for another patient a moment ago
			}
			tok := platform.Token(12)
			ask, err := t.insert("asks", Row{"workspace_id": r.I("workspace_id"), "request_id": id, "donor_id": d.I("id"), "wave": r.I("wave") + 1, "km": int64(k.Km + .5), "exact": k.Exact, "token": tok, "asked_at": now})
			if err != nil {
				return err
			}
			if _, err := t.run("UPDATE donors SET last_asked=? WHERE id=?", now, d.I("id")); err != nil {
				return err
			}
			if err := s.send(t, o, d, id, ask, "ask", s.askText(d.S("lang"), o, r, tok), 0); err != nil {
				return err
			}
			asked++
		}
		dry = size > 0 && asked == 0 && !r.B("exhausted")
		if asked == 0 {
			_, err = t.run("UPDATE requests SET wave_at=?,exhausted=? WHERE id=?", now+waveWait(o, r.S("urgency")), size > 0, id)
			return err
		}
		_, err = t.run("UPDATE requests SET wave=wave+1,wave_at=?,exhausted=0 WHERE id=?", now+waveWait(o, r.S("urgency")), id)
		return err
	})
	if err != nil {
		return 0, err
	}
	if dry {
		s.tell(r.I("workspace_id"), r, fmt.Sprintf("/app/requests/%d", id), "%s: nobody is left to ask within reach", r.S("code"))
	}
	s.publish(r.I("workspace_id"), "board")
	return asked, nil
}

func (s *service) askText(lang string, o, r Row, token string) string {
	return platform.T(lang, "%s: %s (%s) is needed at %s, %s, by %s. Can you help? Answer here: %s You may say no. We never ask for money.",
		pick(lang, o, "name"), r.S("grp"), label(lang, r.S("component")), pick(lang, r, "hospital"), placeName(lang, r.I("place")), when2(lang, r.I("needed_at")), s.a.Cfg.BaseURL+"/a/"+token)
}

// answer stores what a donor said. An acceptance counts inside the transaction, so there are never
// more donors on their way than bags plus reserve.
func (s *service) answer(ask int64, what string, hours int64, why, via string) error {
	k, err := s.a.DB.One("SELECT * FROM asks WHERE id=?", ask)
	if err != nil || k == nil {
		return platform.ErrNotFound
	}
	o, now := s.org(k.I("workspace_id")), platform.Now()
	rules := rulesOf(o)
	var r, d Row
	changed := false
	err = s.atomic(func(t tx) error {
		if k, err = t.one("SELECT * FROM asks WHERE id=?", ask); err != nil {
			return err
		}
		if r, err = t.one("SELECT r.*,"+counts+" FROM requests r WHERE r.id=?", k.I("request_id")); err != nil {
			return err
		}
		if d, err = t.one("SELECT * FROM donors WHERE id=?", k.I("donor_id")); err != nil {
			return err
		}
		was := k.S("status")
		if r.S("status") != "open" || d == nil || d.S("status") == "blocked" || was == "gave" || was == "released" || was == "noshow" {
			return platform.UserError("This request is closed. Thank you for looking.")
		}
		switch what {
		case "accept":
			if was == "accepted" {
				return nil
			}
			if r.I("accepted")+r.I("gave") >= r.I("bags")+r.I("reserve") {
				return errEnough
			}
			if t.num("SELECT COUNT(*) FROM asks WHERE donor_id=? AND status='accepted'", d.I("id")) > 0 {
				return platform.UserError("You are already on the way for another patient. Finish or withdraw that first.")
			}
			defs, err := platform.Rows(t.Tx, "SELECT * FROM deferrals WHERE donor_id=?", d.I("id"))
			if err != nil {
				return err
			}
			free := Row{}
			for c, v := range d {
				free[c] = v
			}
			free["pause_until"] = "" // saying yes counts more than an old pause
			if !rules.check(free, defs, dayOf(r.I("needed_at"))).OK {
				return platform.UserError("By the rules of this group you are still in a waiting period on that day. Please look at your donor page.")
			}
			if _, err := t.run("UPDATE requests SET first_accept_at=? WHERE id=? AND first_accept_at=0", now, r.I("id")); err != nil {
				return err
			}
			changed = true
			_, err = t.run("UPDATE asks SET status='accepted',answered_at=?,via=?,reason='',call_by=0,call_until=0 WHERE id=?", now, via, ask)
			return err
		case "no":
			if was == "declined" {
				return nil
			}
			changed = true
			if was == "accepted" { // a place is free again, so do not wait for the next wave
				if _, err := t.run("UPDATE requests SET wave_at=MIN(wave_at,?) WHERE id=?", now, r.I("id")); err != nil {
					return err
				}
			}
			_, err := t.run("UPDATE asks SET status='declined',answered_at=?,via=?,reason=?,call_by=0,call_until=0 WHERE id=?", now, via, platform.Trunc(200, why), ask)
			return err
		case "later":
			if was != "asked" && was != "later" {
				return platform.UserError("You have already answered. Withdraw first if you cannot come.")
			}
			until := min(now+max(1, min(hours, 72))*3600, r.I("needed_at"))
			changed = true
			_, err := t.run("UPDATE asks SET status='later',answered_at=?,later_until=?,via=?,call_by=0,call_until=0 WHERE id=?", now, until, via, ask)
			return err
		}
		return platform.UserError("Choose an answer.")
	})
	if err != nil || !changed {
		return err
	}
	href := fmt.Sprintf("/app/requests/%d", r.I("id"))
	if what == "accept" {
		s.tell(k.I("workspace_id"), r, href, "%s: %s said yes", r.S("code"), firstName(d.S("name")))
		if r.S("contact_email") != "" {
			s.a.MailPrivate(r.S("contact_email"), platform.T(r.S("lang"), "A donor has accepted"), platform.T(r.S("lang"), "A donor has accepted your request %s. Name and number are on your private page: %s", r.S("code"), s.a.Cfg.BaseURL+"/n/"+s.a.Open(r.S("secret"))))
		}
	} else if k.S("status") == "accepted" {
		s.tell(k.I("workspace_id"), r, href, "%s: %s cannot come after all", r.S("code"), firstName(d.S("name")))
	}
	s.publish(k.I("workspace_id"), "board")
	return nil
}

// donate records a confirmed donation. It moves the donor's next date and may complete the request.
func (s *service) donate(ask int64, day string, by int64, role string) error {
	k, err := s.a.DB.One("SELECT * FROM asks WHERE id=?", ask)
	if err != nil || k == nil {
		return platform.ErrNotFound
	}
	if t, ok := parseDay(day); !ok || day > today() || t.Before(at(k.I("asked_at")).AddDate(0, 0, -2)) {
		return platform.UserError("Enter the day of the donation, not later than today.")
	}
	o := s.org(k.I("workspace_id"))
	done := false
	var r Row
	err = s.atomic(func(t tx) error {
		n, err := t.run("UPDATE asks SET status='gave' WHERE id=? AND status='accepted'", ask)
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.UserError("Only an accepted donor can be confirmed, and only once.")
		}
		if r, err = t.one("SELECT r.*,"+counts+" FROM requests r WHERE r.id=?", k.I("request_id")); err != nil {
			return err
		}
		d, err := t.one("SELECT * FROM donors WHERE id=?", k.I("donor_id"))
		if err != nil || d == nil {
			return platform.ErrNotFound
		}
		if err := s.record(t, o, d, Row{"request_id": r.I("id"), "ask_id": ask, "day": day, "component": r.S("component"), "place": r.I("place"), "at_name": r.S("hospital"), "confirmed_by": by, "confirmed_role": role}); err != nil {
			return err
		}
		if r.I("gave") < r.I("bags") || r.S("status") != "open" {
			return nil
		}
		done = true
		if _, err := t.run("UPDATE requests SET status='fulfilled',closed_at=? WHERE id=?", platform.Now(), r.I("id")); err != nil {
			return err
		}
		return s.release(t, o, r)
	})
	if err != nil {
		return err
	}
	if done {
		s.tell(k.I("workspace_id"), r, fmt.Sprintf("/app/requests/%d", r.I("id")), "%s: all bags are there. Thank you!", r.S("code"))
	}
	s.publish(k.I("workspace_id"), "board")
	return nil
}

// record writes one donation inside a transaction and thanks the donor.
func (s *service) record(t tx, o, d, g Row) error {
	card := platform.Token(10)
	g["workspace_id"], g["donor_id"], g["grp"], g["card"], g["created_at"] = d.I("workspace_id"), d.I("id"), d.S("grp"), card, platform.Now()
	if _, err := t.insert("donations", g); err != nil {
		return err
	}
	if g.S("day") >= d.S("last_day") {
		if _, err := t.run("UPDATE donors SET last_day=?,last_comp=?,checked=1 WHERE id=?", g.S("day"), g.S("component"), d.I("id")); err != nil {
			return err
		}
	}
	next, _ := parseDay(rulesOf(o).nextAfter(g.S("day"), g.S("component"), d.S("sex")))
	l := d.S("lang")
	return s.send(t, o, d, g.I("request_id"), g.I("ask_id"), "thanks", platform.T(l, "%s thanks you for your donation. By our rules you can give again from %s. Your card: %s", pick(l, o, "name"), platform.Date(l, next), s.a.Cfg.BaseURL+"/card/"+card), 0)
}

// tick runs often: next waves, answers that were postponed, and requests whose time is over.
func (s *service) tick(now int64) {
	db := s.a.DB
	rs, _ := db.All("SELECT id,wave FROM requests WHERE status='open' AND auto=1 AND wave_at<=? AND needed_at>? ORDER BY needed_at", now, now)
	for _, r := range rs {
		_, _ = s.wave(r.I("id"), r.I("wave"), true)
	}
	late, _ := db.All("SELECT a.id,a.token,a.request_id,a.donor_id,a.workspace_id FROM asks a JOIN requests r ON r.id=a.request_id WHERE a.status='later' AND a.later_until<=? AND r.status='open'", now)
	for _, k := range late {
		o := s.org(k.I("workspace_id"))
		r, _ := db.One("SELECT * FROM requests WHERE id=?", k.I("request_id"))
		_ = s.atomic(func(t tx) error {
			n, err := t.run("UPDATE asks SET status='asked',asked_at=? WHERE id=? AND status='later'", now, k.I("id"))
			if err != nil || n == 0 {
				return err
			}
			d, err := t.one("SELECT * FROM donors WHERE id=?", k.I("donor_id"))
			if err != nil || d == nil {
				return err
			}
			return s.send(t, o, d, k.I("request_id"), k.I("id"), "ask", s.askText(d.S("lang"), o, r, k.S("token")), 0)
		})
		s.publish(k.I("workspace_id"), "board")
	}
	old, _ := db.All("SELECT id,workspace_id,code,place,hospital_id FROM requests WHERE status IN('new','open') AND needed_at<?", now-12*3600)
	for _, r := range old {
		if s.close(r.I("id"), "expired", "") == nil {
			s.tell(r.I("workspace_id"), r, fmt.Sprintf("/app/requests/%d", r.I("id")), "%s: the time is over. Extend it if blood is still needed.", r.S("code"))
		}
	}
}

// open shows a number to a person or a family and writes it into the access log.
func (s *service) open(ask Row, user int64, who, reason, ip string) error {
	_, err := s.a.DB.Insert("reveals", Row{"workspace_id": ask.I("workspace_id"), "donor_id": ask.I("donor_id"), "ask_id": ask.I("id"), "request_id": ask.I("request_id"), "user_id": user, "who": who, "reason": reason, "ip": ip, "created_at": platform.Now()})
	return err
}

func (s *service) ask(c *ctx, id int64) (Row, Row, error) {
	k, err := s.a.DB.One("SELECT a.*,d.contact_by,d.name,d.lang FROM asks a LEFT JOIN donors d ON d.id=a.donor_id WHERE a.id=? AND a.workspace_id=?", id, c.WSID())
	if err != nil || k == nil {
		return nil, nil, platform.ErrNotFound
	}
	r, _, err := s.request(c, k.I("request_id"))
	return k, r, err
}

var results = []string{"agreed", "no_answer", "busy", "call_back", "declined", "wrong"}

func (s *service) askRoutes() {
	a := s.a
	back := func(c *ctx, r Row) string {
		if c.F("from") == "calls" {
			return "/app/calls"
		}
		return fmt.Sprintf("/app/requests/%d", r.I("id"))
	}
	a.Member("POST /app/asks/{id}/open", "viewer", func(c *ctx) error {
		k, r, err := s.ask(c, c.ID("id"))
		if err != nil {
			return err
		}
		if !s.mayOpen(c, r, k) {
			return c.Oops("This number stays private until the donor accepts.")
		}
		if !a.Allow(fmt.Sprintf("open:%d", c.UID()), 60, time.Hour) {
			return c.Oops("You have opened many numbers in one hour. Please wait a little.")
		}
		if k.S("status") == "asked" || k.S("status") == "later" { // one caller at a time
			n, err := a.DB.Changed("UPDATE asks SET call_by=?,call_until=? WHERE id=? AND (call_by=? OR call_until<?)", c.UID(), platform.Now()+900, k.I("id"), c.UID(), platform.Now())
			if err != nil {
				return err
			}
			if n == 0 {
				return c.Oops("Somebody else is calling this donor right now.")
			}
		}
		if err := s.open(k, c.UID(), c.User.S("name"), r.S("code"), c.IP()); err != nil {
			return err
		}
		s.publish(c.WSID(), "board")
		return c.Go(back(c, r), "")
	})
	a.Member("POST /app/asks/{id}/call", "editor", func(c *ctx) error {
		k, r, err := s.ask(c, c.ID("id"))
		if err != nil {
			return err
		}
		res := c.F("result")
		if !in(results, res) {
			return c.Oops("Choose the result of the call.")
		}
		if k.S("status") != "asked" && k.S("status") != "later" {
			return c.Oops("This donor has already answered.")
		}
		switch res {
		case "agreed":
			err = s.answer(k.I("id"), "accept", 0, "", "call")
		case "declined":
			err = s.answer(k.I("id"), "no", 0, c.F("note"), "call")
		case "call_back":
			err = s.answer(k.I("id"), "later", max(1, num(c.F("hours"))), "", "call")
		case "wrong":
			if err = s.answer(k.I("id"), "no", 0, "", "call"); err == nil {
				_, err = a.DB.Run("UPDATE donors SET status='unreachable',checked=0 WHERE id=? AND workspace_id=?", k.I("donor_id"), c.WSID())
			}
		default:
			_, err = a.DB.Run("UPDATE asks SET call_by=0,call_until=0 WHERE id=?", k.I("id"))
		}
		if errors.Is(err, errEnough) {
			return c.Oops("Enough donors have accepted in the meantime. Thank the donor and let them go.")
		}
		if err != nil {
			return err
		}
		if res != "wrong" && res != "no_answer" {
			_, _ = a.DB.Run("UPDATE donors SET checked=1 WHERE id=? AND workspace_id=?", k.I("donor_id"), c.WSID())
		}
		if _, err := a.DB.Insert("calls", Row{"workspace_id": c.WSID(), "ask_id": k.I("id"), "request_id": r.I("id"), "donor_id": k.I("donor_id"), "user_id": c.UID(), "result": res, "note": platform.Trunc(300, c.F("note")), "created_at": platform.Now()}); err != nil {
			return err
		}
		s.publish(c.WSID(), "board")
		return c.Go(back(c, r), "The result was saved.")
	})
	a.Member("POST /app/asks/{id}/gave", "viewer", func(c *ctx) error {
		k, r, err := s.ask(c, c.ID("id"))
		if err != nil {
			return err
		}
		if err := s.donate(k.I("id"), c.F("day"), c.UID(), c.Role); err != nil {
			return err
		}
		c.Audit("donation.confirm", r.S("code"))
		return c.Go(back(c, r), "The donation is confirmed. The donor gets a thank-you card.")
	})
	a.Member("POST /app/asks/{id}/noshow", "viewer", func(c *ctx) error {
		k, r, err := s.ask(c, c.ID("id"))
		if err != nil {
			return err
		}
		err = s.atomic(func(t tx) error {
			n, err := t.run("UPDATE asks SET status='noshow' WHERE id=? AND status='accepted'", k.I("id"))
			if err != nil || n == 0 {
				return err
			}
			_, err = t.run("UPDATE requests SET wave_at=MIN(wave_at,?) WHERE id=?", platform.Now(), r.I("id"))
			return err
		})
		if err != nil {
			return err
		}
		s.publish(c.WSID(), "board")
		return c.Go(back(c, r), "Saved. The place is open again.")
	})
	a.Member("GET /app/calls", "editor", func(c *ctx) error {
		x := s.scope(c)
		rows, err := a.DB.All(`SELECT a.*,d.name,d.phone,d.grp,d.place AS home,d.contact_by,d.lang AS dlang,r.code,r.grp AS need,r.component,r.hospital,r.hospital_bn,r.place,r.needed_at,r.urgency,r.status AS rstatus,u.name AS caller,
 (SELECT COUNT(*) FROM reveals v WHERE v.ask_id=a.id AND v.user_id=?1) AS seen,
 (SELECT COUNT(*) FROM calls k WHERE k.ask_id=a.id) AS tries,
 (SELECT result||'|'||created_at FROM calls k WHERE k.ask_id=a.id ORDER BY k.id DESC LIMIT 1) AS last_call
 FROM asks a JOIN donors d ON d.id=a.donor_id JOIN requests r ON r.id=a.request_id LEFT JOIN users u ON u.id=a.call_by AND a.call_until>?2
 WHERE a.workspace_id=?3 AND r.status='open' AND a.status='asked' AND d.contact_by<>'message' AND `+x.requests()+`
 ORDER BY CASE WHEN a.call_by=?1 AND a.call_until>?2 THEN 0 ELSE 1 END,CASE r.urgency WHEN 'critical' THEN 0 WHEN 'urgent' THEN 1 ELSE 2 END,tries,a.wave,a.exact DESC,a.km LIMIT 60`, c.UID(), platform.Now(), x.ws)
		if err != nil {
			return err
		}
		o := s.org(x.ws)
		for _, k := range rows {
			s.shield(c, Row{"status": k.S("rstatus")}, k)
			if res, t, ok := strings.Cut(k.S("last_call"), "|"); ok {
				k["call_result"], k["call_at"] = res, num(t)
			}
			l := k.S("dlang")
			k["script"] = strings.NewReplacer("{volunteer}", c.User.S("name"), "{group}", pick(l, o, "name"), "{hospital}", pick(l, k, "hospital"), "{blood}", k.S("need")+" "+label(l, k.S("component")), "{when}", when2(l, k.I("needed_at"))).Replace(pick(l, o, "script"))
		}
		done, _ := a.DB.All("SELECT k.*,r.code,d.name FROM calls k JOIN requests r ON r.id=k.request_id LEFT JOIN donors d ON d.id=k.donor_id WHERE k.workspace_id=? AND k.user_id=? ORDER BY k.id DESC LIMIT 12", x.ws, c.UID())
		return c.Render("calls", Row{"Title": "Call list", "Rows": rows, "Results": results, "Done": done, "Me": c.UID(), "X": x})
	})
}

func in(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
