package app

import (
	"strings"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

var stocked = []string{"red", "platelets", "plasma"}

// setStock saves counts that somebody typed in, and writes each change into the log.
func (s *service) setStock(ws, hospital, user int64, get func(comp, grp, col string) (int64, bool)) error {
	now := platform.Now()
	return s.atomic(func(t tx) error {
		for _, comp := range stocked {
			for _, g := range groups {
				n, ok := get(comp, g, "units")
				low, okLow := get(comp, g, "low")
				if !ok && !okLow {
					continue
				}
				old, err := t.one("SELECT units,low FROM stock WHERE hospital_id=? AND component=? AND grp=?", hospital, comp, g)
				if err != nil {
					return err
				}
				if !ok {
					n = old.I("units")
				}
				if !okLow {
					low = old.I("low")
				}
				if n < 0 || n > 9999 || low < 0 || low > 9999 {
					return platform.UserError("Enter whole numbers between 0 and 9999.")
				}
				if old != nil && old.I("units") == n && old.I("low") == low {
					continue
				}
				if old == nil || old.I("units") != n {
					if _, err := t.insert("stock_log", Row{"workspace_id": ws, "hospital_id": hospital, "component": comp, "grp": g, "was": old.I("units"), "units": n, "user_id": user, "created_at": now}); err != nil {
						return err
					}
				}
				if _, err := t.run("INSERT INTO stock(workspace_id,hospital_id,component,grp,units,low,updated_at,updated_by) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(hospital_id,component,grp) DO UPDATE SET units=excluded.units,low=excluded.low,updated_at=excluded.updated_at,updated_by=excluded.updated_by", ws, hospital, comp, g, n, low, now, user); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (s *service) stockRoutes() {
	a := s.a
	// a hospital sees and changes its own stock, coordinators all, volunteers only look
	pickHos := func(c *ctx) (Row, []Row, bool, error) {
		x := s.scope(c)
		hs, err := s.hospitals(x)
		if err != nil {
			return nil, nil, false, err
		}
		var cur Row
		for _, h := range hs {
			if h.B("has_bank") && cur == nil || h.I("id") == num(c.F("hospital")) {
				cur = h
			}
		}
		return cur, hs, c.Can("manager") || (c.Role == "viewer" && cur != nil && cur.I("id") == x.hospital), nil
	}
	a.Member("GET /app/stock", "viewer", func(c *ctx) error {
		cur, hs, edit, err := pickHos(c)
		if err != nil {
			return err
		}
		d := Row{"Title": "Blood stock", "Hospitals": hs, "H": cur, "Edit": edit, "Stocked": stocked, "Today": today()}
		if cur != nil {
			rows, err := a.DB.All("SELECT * FROM stock WHERE hospital_id=? AND workspace_id=?", cur.I("id"), c.WSID())
			if err != nil {
				return err
			}
			by, low, last := map[string]Row{}, map[string][]string{}, int64(0)
			for _, r := range rows {
				r["is_low"] = r.I("low") > 0 && r.I("units") <= r.I("low")
				by[r.S("component")+r.S("grp")] = r
				last = max(last, r.I("updated_at"))
			}
			for _, k := range stocked {
				for _, g := range groups {
					if by[k+g].B("is_low") {
						low[k] = append(low[k], g)
					}
				}
			}
			d["By"], d["Low"], d["Last"] = by, low, last
			d["Log"], _ = a.DB.All("SELECT l.*,u.name FROM stock_log l LEFT JOIN users u ON u.id=l.user_id WHERE l.hospital_id=? AND l.workspace_id=? ORDER BY l.id DESC LIMIT 12", cur.I("id"), c.WSID())
			ap, _ := a.DB.All("SELECT * FROM appeals WHERE hospital_id=? AND workspace_id=? AND status='open' AND until>=? ORDER BY id DESC", cur.I("id"), c.WSID(), today())
			o := s.org(c.WSID())
			for _, x := range ap {
				x["share"] = c.Say("%s is short of %s (%s). If you belong to one of these groups and feel well, please give blood. %s", pick(c.Lang, cur, "name"), label(c.Lang, x.S("component")), strings.ReplaceAll(x.S("grps"), ",", ", "), a.Cfg.BaseURL+"/g/"+o.S("slug"))
			}
			d["Appeals"], d["Until"] = ap, addDays(today(), 7)
		}
		return c.Render("stock", d)
	})
	a.Member("POST /app/stock", "viewer", func(c *ctx) error {
		cur, _, edit, err := pickHos(c)
		if err != nil {
			return err
		}
		if cur == nil || !edit {
			return platform.ErrForbidden
		}
		self := "/app/stock?hospital=" + cur.S("id")
		switch c.F("do") {
		case "appeal":
			gs := []string{}
			for _, g := range groups {
				if c.R.FormValue("g"+g) == "1" {
					gs = append(gs, g)
				}
			}
			if _, ok := parseDay(c.F("until")); !ok || len(gs) == 0 || !in(stocked, c.F("component")) || c.F("until") < today() || c.F("until") > addDays(today(), 60) {
				return c.Oops("Choose at least one group and an end within 60 days.")
			}
			if _, err := a.DB.Insert("appeals", Row{"workspace_id": c.WSID(), "hospital_id": cur.I("id"), "component": c.F("component"), "grps": strings.Join(gs, ","), "until": c.F("until"), "created_by": c.UID(), "created_at": platform.Now()}); err != nil {
				return err
			}
			c.Audit("stock.appeal", cur.S("name"))
			a.NotifyWorkspace(c.WSID(), "manager", "Low stock appeal: "+cur.S("name"), self)
			s.publish(c.WSID(), "stock")
			return c.Go(self, "The appeal is on the public page of the group.")
		case "end":
			_, err = a.DB.Run("UPDATE appeals SET status='closed' WHERE id=? AND hospital_id=? AND workspace_id=?", num(c.F("id")), cur.I("id"), c.WSID())
			if err != nil {
				return err
			}
			s.publish(c.WSID(), "stock")
			return c.Go(self, "Saved.")
		}
		bad := false
		err = s.setStock(c.WSID(), cur.I("id"), c.UID(), func(comp, g, col string) (int64, bool) {
			v := c.F(col + "_" + comp + "_" + g)
			if v == "" {
				return 0, false
			}
			if notDigit.MatchString(toASCII.Replace(v)) {
				bad = true
				return -1, true
			}
			return num(v), true
		})
		if err != nil || bad {
			return c.Oops("Enter whole numbers between 0 and 9999.")
		}
		s.publish(c.WSID(), "stock")
		return c.Go(self, "The stock is saved.")
	})
}
