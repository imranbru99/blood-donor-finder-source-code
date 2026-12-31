package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// Slot is one arrival time of a camp.
type Slot struct {
	At, Taken, Free int64
	Regs            []Row
}

func slotsOf(k Row, regs []Row) []Slot {
	out := []Slot{}
	step := max(5, k.I("slot_min"))
	for m := k.I("start"); m < k.I("stop"); m += step {
		x := Slot{At: m}
		for _, r := range regs {
			if r.I("slot") == m && r.S("status") != "cancelled" {
				x.Taken++
				x.Regs = append(x.Regs, r)
			}
		}
		x.Free = max(0, k.I("per_slot")-x.Taken)
		out = append(out, x)
	}
	return out
}

func (s *service) register(c *ctx, k Row, name, phone, email, grp string, slot, donor int64) (string, error) {
	ph, ok := cleanPhone(phone)
	if strings.TrimSpace(name) == "" || !ok {
		return "", c.Oops("Enter a name and a mobile number such as 01700-000000.")
	}
	if email != "" && !anEmail.MatchString(email) {
		return "", c.Oops("Enter a valid email address or leave it empty.")
	}
	if grp != "" && !in(groups, grp) {
		return "", c.Oops("Choose a blood group.")
	}
	valid := false
	for _, x := range slotsOf(k, nil) {
		valid = valid || x.At == slot
	}
	if !valid {
		return "", c.Oops("Choose a time.")
	}
	if s.blocked(k.I("workspace_id"), ph) {
		return "", c.Oops("This registration could not be accepted. Please call the group.")
	}
	if donor == 0 {
		donor = s.a.DB.Int("SELECT id FROM donors WHERE workspace_id=? AND phone=? AND status='active'", k.I("workspace_id"), ph)
	}
	tok := platform.Token(12)
	err := s.atomic(func(t tx) error {
		cur, err := t.one("SELECT * FROM camps WHERE id=? AND status='open'", k.I("id"))
		if err != nil || cur == nil || cur.S("day") < today() {
			return platform.UserError("This camp no longer takes registrations.")
		}
		if t.num("SELECT COUNT(*) FROM camp_regs WHERE camp_id=? AND phone=? AND status<>'cancelled'", k.I("id"), ph) > 0 {
			return platform.UserError("This number is already registered for the camp.")
		}
		if t.num("SELECT COUNT(*) FROM camp_regs WHERE camp_id=? AND slot=? AND status<>'cancelled'", k.I("id"), slot) >= cur.I("per_slot") {
			return platform.UserError("This time is full. Please choose another one.")
		}
		_, err = t.insert("camp_regs", Row{"workspace_id": k.I("workspace_id"), "camp_id": k.I("id"), "donor_id": donor, "name": platform.Trunc(80, name), "phone": ph, "email": strings.ToLower(email), "grp": grp, "slot": slot, "token": tok, "created_at": platform.Now()})
		return err
	})
	if err == nil {
		s.publish(k.I("workspace_id"), "camp")
	}
	return tok, err
}

func (s *service) campRoutes() {
	a := s.a
	a.Member("GET /app/camps", "editor", func(c *ctx) error {
		rows, err := a.DB.All("SELECT c.*,(SELECT COUNT(*) FROM camp_regs g WHERE g.camp_id=c.id AND g.status<>'cancelled') AS taken,(SELECT COUNT(*) FROM camp_regs g WHERE g.camp_id=c.id AND g.status='gave') AS gave FROM camps c WHERE workspace_id=? ORDER BY day DESC LIMIT 100", c.WSID())
		if err != nil {
			return err
		}
		for _, k := range rows {
			k["places"] = int64(len(slotsOf(k, nil))) * k.I("per_slot")
		}
		return c.Render("camps", Row{"Title": "Blood camps", "Rows": rows, "Today": today()})
	})
	a.Member("POST /app/camps", "manager", func(c *ctx) error {
		from, ok1 := minuteOf(c.F("start"))
		to, ok2 := minuteOf(c.F("stop"))
		_, ok := parseDay(c.F("day"))
		_, place := upazilas[num(c.F("place"))]
		step, per := num(c.F("slot_min")), num(c.F("per_slot"))
		if c.F("name") == "" || c.F("venue") == "" || !place || !ok || c.F("day") < today() || !ok1 || !ok2 || to <= from || step < 5 || step > 240 || per < 1 || per > 100 {
			return c.Oops("Fill in every field. The end must be after the start.")
		}
		id, err := a.DB.Insert("camps", Row{"workspace_id": c.WSID(), "name": platform.Trunc(100, c.F("name")), "name_bn": platform.Trunc(100, c.F("name_bn")), "venue": platform.Trunc(160, c.F("venue")), "place": num(c.F("place")), "day": c.F("day"), "start": from, "stop": to, "slot_min": step, "per_slot": per, "note": platform.Trunc(600, c.F("note")), "token": platform.Token(8), "created_at": platform.Now()})
		if err != nil {
			return err
		}
		c.Audit("camp.create", c.F("name"))
		return c.Go(fmt.Sprintf("/app/camps/%d", id), "The camp is public. Share its address.")
	})
	a.Member("GET /app/camps/{id}", "editor", func(c *ctx) error {
		k, err := a.Record("camps", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		regs, err := a.DB.All("SELECT * FROM camp_regs WHERE camp_id=? ORDER BY slot,id", k.I("id"))
		if err != nil {
			return err
		}
		n := map[string]int64{}
		for _, r := range regs {
			n[r.S("status")]++
			if p := r.S("phone"); len(p) == 11 {
				r["phone"] = "•••" + p[8:] // the last digits are enough to find somebody at the desk
			}
		}
		o := s.org(c.WSID())
		return c.Render("camp", Row{"Title": pick(c.Lang, k, "name"), "K": k, "Slots": slotsOf(k, regs), "N": n, "Total": int64(len(regs)) - n["cancelled"], "Link": a.Cfg.BaseURL + "/camp/" + k.S("token"), "Share": c.Say("Blood camp: %s, %s, %s. Register for a time here: %s", pick(c.Lang, k, "name"), k.S("venue"), dayText(c.Lang, k.S("day")), a.Cfg.BaseURL+"/camp/"+k.S("token")), "O": o})
	})
	a.Member("POST /app/camps/{id}", "editor", func(c *ctx) error {
		k, err := a.Record("camps", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		self := fmt.Sprintf("/app/camps/%d", k.I("id"))
		switch c.F("do") {
		case "close", "open":
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			st := map[string]string{"close": "closed", "open": "open"}[c.F("do")]
			_, err = a.DB.Run("UPDATE camps SET status=? WHERE id=?", st, k.I("id"))
		case "add":
			_, err = s.register(c, k, c.F("name"), c.F("phone"), "", c.F("grp"), num(c.F("slot")), 0)
		case "arrived", "gave", "deferred":
			err = s.checkIn(c, k, num(c.F("reg")), c.F("do"))
		default:
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		s.publish(c.WSID(), "camp")
		return c.Go(self, "Saved.")
	})

	public := func(c *ctx) (Row, Row, error) {
		k, _ := a.DB.One("SELECT * FROM camps WHERE token=?", c.R.PathValue("token"))
		if k == nil {
			return nil, nil, platform.ErrNotFound
		}
		return k, s.org(k.I("workspace_id")), nil
	}
	a.Public("GET /camp/{token}", func(c *ctx) error {
		k, o, err := public(c)
		if err != nil {
			return err
		}
		regs, _ := a.DB.All("SELECT slot,status FROM camp_regs WHERE camp_id=?", k.I("id"))
		return c.Render("camp_public", Row{"Title": pick(c.Lang, k, "name"), "K": k, "O": o, "Slots": slotsOf(k, regs), "Open": k.S("status") == "open" && k.S("day") >= today()})
	})
	a.Public("POST /camp/{token}", func(c *ctx) error {
		k, _, err := public(c)
		if err != nil {
			return err
		}
		if c.F("website") != "" {
			return c.Go("/camp/"+k.S("token"), "Thank you.")
		}
		if !a.Allow("camp:"+c.IP(), 8, time.Hour) {
			return c.Oops("Too many sign-ups from this address. Please try again later.")
		}
		tok, err := s.register(c, k, c.F("name"), c.F("phone"), c.F("email"), c.F("grp"), num(c.F("slot")), 0)
		if err != nil {
			return err
		}
		return c.Go("/pass/"+tok, "You are registered. Show this page at the desk.")
	})
	a.Public("GET /pass/{token}", func(c *ctx) error {
		g, _ := a.DB.One("SELECT g.*,c.name AS camp,c.name_bn AS camp_bn,c.venue,c.place,c.day,c.token AS ct FROM camp_regs g JOIN camps c ON c.id=g.camp_id WHERE g.token=?", c.R.PathValue("token"))
		if g == nil {
			return platform.ErrNotFound
		}
		return c.Render("pass", Row{"Title": "Your place at the blood camp", "G": g, "Token": c.R.PathValue("token")})
	})
	a.Public("POST /pass/{token}", func(c *ctx) error {
		g, _ := a.DB.One("SELECT * FROM camp_regs WHERE token=?", c.R.PathValue("token"))
		if g == nil {
			return platform.ErrNotFound
		}
		if _, err := a.DB.Run("UPDATE camp_regs SET status='cancelled',name='',phone='',email='' WHERE id=? AND status='registered'", g.I("id")); err != nil {
			return err
		}
		s.publish(g.I("workspace_id"), "camp")
		return c.Go("/pass/"+g.S("token"), "Your registration is cancelled. The place is free for somebody else.")
	})
}

// checkIn moves a registration forward. A donation of a known donor also goes into the donor's record.
func (s *service) checkIn(c *ctx, k Row, reg int64, to string) error {
	o := s.org(k.I("workspace_id"))
	from := map[string]string{"arrived": "registered", "gave": "arrived", "deferred": "arrived"}[to]
	return s.atomic(func(t tx) error {
		n, err := t.run("UPDATE camp_regs SET status=?,arrived_at=CASE WHEN arrived_at=0 THEN ? ELSE arrived_at END WHERE id=? AND camp_id=? AND status=?", to, platform.Now(), reg, k.I("id"), from)
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.UserError("Somebody else has already updated this person.")
		}
		if to != "gave" {
			return nil
		}
		g, err := t.one("SELECT * FROM camp_regs WHERE id=?", reg)
		if err != nil || g.I("donor_id") == 0 {
			return err
		}
		d, err := t.one("SELECT * FROM donors WHERE id=? AND workspace_id=?", g.I("donor_id"), k.I("workspace_id"))
		if err != nil || d == nil {
			return err
		}
		if t.num("SELECT COUNT(*) FROM donations WHERE donor_id=? AND day=?", d.I("id"), k.S("day")) > 0 {
			return nil
		}
		return s.record(t, o, d, Row{"camp_id": k.I("id"), "day": min(k.S("day"), today()), "component": "whole", "place": k.I("place"), "at_name": k.S("name"), "confirmed_by": c.UID(), "confirmed_role": c.Role})
	})
}

func dayText(lang, day string) string {
	t, ok := parseDay(day)
	if !ok {
		return day
	}
	return platform.Day(lang, t)
}
