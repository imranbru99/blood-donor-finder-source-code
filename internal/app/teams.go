package app

import (
	"slices"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// board is the first page: open requests, what waits for a decision, and who is on duty.
func (s *service) board(c *ctx) (string, Row, error) {
	x, a := s.scope(c), s.a
	rows, err := a.DB.All("SELECT r.*,"+counts+",(SELECT MAX(answered_at) FROM asks a WHERE a.request_id=r.id) AS last_answer FROM requests r WHERE r.workspace_id=? AND r.status IN('new','open') AND "+x.requests()+" ORDER BY CASE r.urgency WHEN 'critical' THEN 0 WHEN 'urgent' THEN 1 ELSE 2 END,r.needed_at LIMIT 60", x.ws)
	if err != nil {
		return "", nil, err
	}
	d := Row{"Title": "Board", "X": x, "Today": today(), "Now": platform.Now()}
	open, check := []Row{}, []Row{}
	missing := int64(0)
	for _, r := range rows {
		if r.S("status") == "new" {
			check = append(check, r)
		} else {
			open = append(open, r)
			missing += max(0, r.I("bags")-r.I("gave")-r.I("accepted"))
		}
	}
	d["Open"], d["Check"], d["Missing"] = open, check, missing
	if c.Role == "viewer" {
		d["Hospital"], _ = a.DB.One("SELECT * FROM hospitals WHERE id=? AND workspace_id=?", x.hospital, x.ws)
		d["Stock"], _ = a.DB.All("SELECT * FROM stock WHERE hospital_id=? AND workspace_id=? AND component='red'", x.hospital, x.ws)
		d["Come"], _ = a.DB.All("SELECT a.*,d.name,r.code,r.grp,r.component FROM asks a JOIN donors d ON d.id=a.donor_id JOIN requests r ON r.id=a.request_id WHERE a.workspace_id=? AND a.status='accepted' AND r.status='open' AND "+x.requests()+" ORDER BY r.needed_at", x.ws)
		return "dash", d, nil
	}
	since := platform.Now() - 30*86400
	d["Calls"] = a.DB.Int("SELECT COUNT(*) FROM asks a JOIN donors d ON d.id=a.donor_id JOIN requests r ON r.id=a.request_id WHERE a.workspace_id=? AND a.status='asked' AND r.status='open' AND d.contact_by<>'message' AND "+x.requests(), x.ws)
	d["Copy"] = a.DB.Int("SELECT COUNT(*) FROM messages m WHERE m.workspace_id=? AND m.status='copy' AND (m.request_id=0 OR m.request_id IN(SELECT r.id FROM requests r WHERE "+x.requests()+"))", x.ws)
	d["Answers"], _ = a.DB.All("SELECT a.status,a.answered_at,a.via,a.km,d.name,d.grp,r.id AS rid,r.code FROM asks a JOIN donors d ON d.id=a.donor_id JOIN requests r ON r.id=a.request_id WHERE a.workspace_id=? AND a.answered_at>0 AND a.status<>'released' AND "+x.requests()+" ORDER BY a.answered_at DESC LIMIT 8", x.ws)
	d["Duty"], _ = a.DB.All("SELECT h.*,u.name,t.name AS team FROM shifts h JOIN teams t ON t.id=h.team_id LEFT JOIN users u ON u.id=h.user_id WHERE h.workspace_id=? AND h.day=? ORDER BY h.start", x.ws, today())
	low, _ := a.DB.All("SELECT k.*,h.name,h.name_bn FROM stock k JOIN hospitals h ON h.id=k.hospital_id WHERE k.workspace_id=? AND k.units<=k.low AND k.low>0 ORDER BY k.units LIMIT 6", x.ws)
	d["Low"] = low
	d["Done30"] = a.DB.Int("SELECT COUNT(*) FROM requests r WHERE r.workspace_id=? AND r.status='fulfilled' AND r.closed_at>? AND "+x.requests(), x.ws, since)
	d["Closed30"] = a.DB.Int("SELECT COUNT(*) FROM requests r WHERE r.workspace_id=? AND r.status IN('fulfilled','expired') AND r.closed_at>? AND "+x.requests(), x.ws, since)
	return "dash", d, nil
}

func (s *service) teamRoutes() {
	a := s.a
	a.Member("GET /app/teams", "manager", func(c *ctx) error {
		ts, err := a.DB.All("SELECT * FROM teams WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		ms, _ := a.DB.All("SELECT u.id,u.name,m.role,COALESCE(p.team_id,0) AS team_id,COALESCE(p.hospital_id,0) AS hospital_id FROM members m JOIN users u ON u.id=m.user_id LEFT JOIN placed p ON p.workspace_id=m.workspace_id AND p.user_id=m.user_id WHERE m.workspace_id=? ORDER BY u.name", c.WSID())
		for _, t := range ts {
			who := []Row{}
			for _, m := range ms {
				if m.I("team_id") == t.I("id") && m.S("role") == "editor" {
					who = append(who, m)
				}
			}
			t["who"] = who
			ar := areaSQL("place", ids(t.S("areas")))
			t["donors"] = a.DB.Int("SELECT COUNT(*) FROM donors WHERE workspace_id=? AND status='active' AND "+ar, c.WSID())
			t["open"] = a.DB.Int("SELECT COUNT(*) FROM requests WHERE workspace_id=? AND status='open' AND "+ar, c.WSID())
		}
		hs, _ := a.DB.All("SELECT id,name,name_bn FROM hospitals WHERE workspace_id=? ORDER BY name", c.WSID())
		return c.Render("teams", Row{"Title": "Teams and areas", "Teams": ts, "People": ms, "Hospitals": hs})
	})
	a.Member("POST /app/teams", "manager", func(c *ctx) error {
		if c.F("name") == "" {
			return c.Oops("Enter a name.")
		}
		if _, err := a.DB.Insert("teams", Row{"workspace_id": c.WSID(), "name": platform.Trunc(60, c.F("name")), "created_at": platform.Now()}); err != nil {
			return err
		}
		c.Audit("team.create", c.F("name"))
		return c.Go("/app/teams", "Saved. Now add the areas of the team.")
	})
	a.Member("POST /app/teams/{id}", "manager", func(c *ctx) error {
		t, err := a.Record("teams", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		l := ids(t.S("areas"))
		switch c.F("do") {
		case "add":
			n := num(c.F("area"))
			if !validArea(n) {
				return c.Oops("Choose an area.")
			}
			if !slices.Contains(l, n) {
				l = append(l, n)
			}
			_, err = a.DB.Run("UPDATE teams SET areas=? WHERE id=?", joinIDs(l), t.I("id"))
		case "remove":
			l = slices.DeleteFunc(l, func(n int64) bool { return n == num(c.F("area")) })
			_, err = a.DB.Run("UPDATE teams SET areas=? WHERE id=?", joinIDs(l), t.I("id"))
		case "delete":
			err = s.atomic(func(q tx) error {
				for _, x := range []string{"DELETE FROM shifts WHERE team_id=? AND day>=date('now')", "UPDATE placed SET team_id=0 WHERE team_id=?", "DELETE FROM teams WHERE id=?"} {
					if _, err := q.run(x, t.I("id")); err != nil {
						return err
					}
				}
				return nil
			})
		default:
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		c.Audit("team."+c.F("do"), t.S("name"))
		return c.Go("/app/teams", "Saved.")
	})
	a.Member("POST /app/place/{user}", "manager", func(c *ctx) error {
		m, _ := a.DB.One("SELECT role FROM members WHERE workspace_id=? AND user_id=?", c.WSID(), c.ID("user"))
		if m == nil {
			return platform.ErrNotFound
		}
		team, hos := num(c.F("team")), num(c.F("hospital"))
		if team > 0 {
			if _, err := a.Record("teams", c.WSID(), team); err != nil {
				return err
			}
		}
		if hos > 0 {
			if _, err := a.Record("hospitals", c.WSID(), hos); err != nil {
				return err
			}
		}
		if _, err := a.DB.Run("INSERT INTO placed(workspace_id,user_id,team_id,hospital_id) VALUES(?,?,?,?) ON CONFLICT(workspace_id,user_id) DO UPDATE SET team_id=excluded.team_id,hospital_id=excluded.hospital_id", c.WSID(), c.ID("user"), team, hos); err != nil {
			return err
		}
		c.Audit("team.place", c.R.PathValue("user"))
		return c.Go("/app/teams", "Saved.")
	})

	// shifts
	a.Member("GET /app/roster", "editor", func(c *ctx) error {
		start := c.F("week")
		t, ok := parseDay(start)
		if !ok {
			t, _ = parseDay(today())
		}
		t = t.AddDate(0, 0, -(int(t.Weekday())+1)%7) // the week starts on Saturday
		days := []string{}
		for i := range 7 {
			days = append(days, t.AddDate(0, 0, i).Format(dayForm))
		}
		rows, err := a.DB.All("SELECT h.*,u.name FROM shifts h LEFT JOIN users u ON u.id=h.user_id WHERE h.workspace_id=? AND h.day BETWEEN ? AND ? ORDER BY h.start", c.WSID(), days[0], days[6])
		if err != nil {
			return err
		}
		by := map[string][]Row{}
		for _, r := range rows {
			k := r.S("team_id") + "|" + r.S("day")
			by[k] = append(by[k], r)
		}
		ts, _ := a.DB.All("SELECT * FROM teams WHERE workspace_id=? ORDER BY name", c.WSID())
		vs, _ := a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role<>'viewer' ORDER BY u.name", c.WSID())
		return c.Render("roster", Row{"Title": "Shifts", "Days": days, "Teams": ts, "By": by, "People": vs, "Me": c.UID(), "Today": today(), "Prev": t.AddDate(0, 0, -7).Format(dayForm), "Next": t.AddDate(0, 0, 7).Format(dayForm)})
	})
	a.Member("POST /app/roster", "manager", func(c *ctx) error {
		t, err := a.Record("teams", c.WSID(), num(c.F("team")))
		if err != nil {
			return c.Oops("Choose a team.")
		}
		from, ok1 := minuteOf(c.F("start"))
		to, ok2 := minuteOf(c.F("stop"))
		day, ok := parseDay(c.F("day"))
		if !ok || !ok1 || !ok2 || from == to {
			return c.Oops("Enter the day, the start and the end.")
		}
		who := num(c.F("user"))
		if who > 0 && a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role<>'viewer'", c.WSID(), who) == 0 {
			return platform.ErrNotFound
		}
		n := 1
		if c.F("weeks") != "" {
			n = int(max(1, min(12, num(c.F("weeks")))))
		}
		for i := range n {
			if _, err := a.DB.Insert("shifts", Row{"workspace_id": c.WSID(), "team_id": t.I("id"), "user_id": who, "day": day.AddDate(0, 0, 7*i).Format(dayForm), "start": from, "stop": to, "created_at": platform.Now()}); err != nil {
				return err
			}
		}
		s.publish(c.WSID(), "roster")
		return c.Go("/app/roster?week="+c.F("day"), "Saved.")
	})
	a.Member("POST /app/roster/{id}", "editor", func(c *ctx) error {
		h, err := a.Record("shifts", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		n := int64(0)
		switch c.F("do") {
		case "take":
			n, err = a.DB.Changed("UPDATE shifts SET user_id=? WHERE id=? AND user_id=0", c.UID(), h.I("id"))
			if err == nil && n == 0 {
				err = c.Oops("Somebody else has just taken this shift.")
			}
		case "leave":
			_, err = a.DB.Run("UPDATE shifts SET user_id=0 WHERE id=? AND (user_id=? OR ?)", h.I("id"), c.UID(), c.Can("manager"))
		case "delete":
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			_, err = a.DB.Run("DELETE FROM shifts WHERE id=?", h.I("id"))
		default:
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		s.publish(c.WSID(), "roster")
		return c.Go("/app/roster?week="+h.S("day"), "Saved.")
	})
}

// daily reminds donors who may give again and people registered for tomorrow, and removes old personal data.
func (s *service) daily(now int64) {
	db := s.a.DB
	if quiet(hourOf(now), 21, 9) {
		return
	}
	orgs, _ := db.All("SELECT workspace_id FROM org")
	for _, w := range orgs {
		ws := w.I("workspace_id")
		o := s.org(ws)
		rules := rulesOf(o)
		ds, _ := db.All("SELECT * FROM donors WHERE workspace_id=? AND status='active' AND last_day<>'' AND reminded_for<>last_day AND pause_until<>'always'", ws)
		for _, d := range ds {
			if next := rules.nextAfter(d.S("last_day"), d.S("last_comp"), d.S("sex")); next > dayOf(now) || next < addDays(dayOf(now), -14) {
				continue // not yet, or so long ago that a reminder would only surprise
			}
			if !rules.check(d, s.deferralsOf(d.I("id")), dayOf(now)).OK {
				continue
			}
			l := d.S("lang")
			_ = s.atomic(func(t tx) error {
				if n, err := t.run("UPDATE donors SET reminded_for=last_day WHERE id=? AND reminded_for<>last_day", d.I("id")); err != nil || n == 0 {
					return err
				}
				return s.send(t, o, d, 0, 0, "again", platform.T(l, "%s: you can give blood again. We write when somebody near you needs it. If something has changed, please update your donor page.", pick(l, o, "name")), 0)
			})
		}
		limit := now - o.I("keep_days")*86400
		old, _ := db.All("SELECT id FROM requests WHERE workspace_id=? AND erased=0 AND closed_at>0 AND closed_at<? AND status NOT IN('new','open')", ws, limit)
		for _, r := range old {
			_ = s.forget(r.I("id"))
		}
		_, _ = db.Run("DELETE FROM reveals WHERE workspace_id=? AND created_at<?", ws, now-365*86400)
		_, _ = db.Run("UPDATE messages SET body='' WHERE workspace_id=? AND body<>'' AND created_at<? AND status IN('sent','failed','copy')", ws, limit)
		_, _ = db.Run("UPDATE camp_regs SET name='',phone='',email='' WHERE workspace_id=? AND phone<>'' AND camp_id IN(SELECT id FROM camps WHERE day<?)", ws, dayOf(limit))
	}
	regs, _ := db.All("SELECT g.*,c.name AS camp,c.name_bn AS camp_bn,c.venue,c.day FROM camp_regs g JOIN camps c ON c.id=g.camp_id WHERE c.day=? AND c.status='open' AND g.status='registered' AND g.reminded=0", addDays(dayOf(now), 1))
	for _, g := range regs {
		if n, err := db.Changed("UPDATE camp_regs SET reminded=1 WHERE id=? AND reminded=0", g.I("id")); err != nil || n == 0 || g.S("email") == "" {
			continue
		}
		t, _ := parseDay(g.S("day"))
		s.a.MailPrivate(g.S("email"), platform.T("bn", subjects["camp"]), platform.T("bn", "Tomorrow is the blood camp %s, %s, %s. Your time: %s. Your pass: %s", pick("bn", Row{"name": g["camp"], "name_bn": g["camp_bn"]}, "name"), g.S("venue"), platform.Day("bn", t), clockOf("bn", g.I("slot")), s.a.Cfg.BaseURL+"/pass/"+g.S("token")))
	}
}

// forget removes the people from a closed request. Group, place, times and counts stay for the reports.
func (s *service) forget(id int64) error {
	return s.atomic(func(t tx) error {
		if _, err := t.run("UPDATE requests SET patient='',contact_name='',contact_phone='',contact_email='',ward='',note='',proof_name='',close_note='',erased=1 WHERE id=? AND status NOT IN('new','open')", id); err != nil {
			return err
		}
		_, err := t.run("DELETE FROM proofs WHERE request_id=?", id)
		return err
	})
}
