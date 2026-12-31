package app

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// apiRequest is a request without patient, contact, note or private links.
func (s *service) apiRequest(r Row) Row {
	stamp := func(n int64) any {
		if n == 0 {
			return nil
		}
		return at(n).Format(time.RFC3339)
	}
	out := Row{"id": r["id"], "code": r["code"], "patient_initials": initialsOf(r.S("patient")), "hospital": r["hospital"], "hospital_id": r["hospital_id"], "place_id": r["place"], "place": placeName("en", r.I("place")), "group": r["grp"], "component": r["component"], "bags": r["bags"], "reserve": r["reserve"], "allow_compatible": r.B("allow"), "needed_at": stamp(r.I("needed_at")), "urgency": r["urgency"], "status": r["status"], "wave": r["wave"], "asked": r["asked"], "accepted": r["accepted"], "gave": r["gave"], "created_at": stamp(r.I("created_at")), "checked_at": stamp(r.I("verified_at")), "first_acceptance_at": stamp(r.I("first_accept_at")), "public_url": nil}
	if st := r.S("status"); st != "new" && st != "rejected" {
		out["public_url"] = s.a.Cfg.BaseURL + "/r/" + r.S("token")
	}
	return out
}

func (s *service) apiRoutes() {
	a := s.a
	body := func(c *ctx) (Row, error) {
		in := Row{}
		d := json.NewDecoder(c.R.Body)
		if d.Decode(&in) != nil {
			return nil, platform.UserError("Send a JSON object.")
		}
		return in, nil
	}
	a.API("GET /api/v1/requests", "viewer", func(c *ctx) error {
		where, args := "", []any{c.WSID()}
		if st := c.F("status"); st != "" {
			where, args = " AND r.status=?", append(args, st)
		}
		rs, err := a.DB.All("SELECT r.*,"+counts+" FROM requests r WHERE r.workspace_id=?"+where+" ORDER BY r.id DESC LIMIT 100", args...)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			out = append(out, s.apiRequest(r))
		}
		return c.JSON(200, Row{"data": out})
	})
	one := func(c *ctx, id int64) (Row, error) {
		r, err := a.DB.One("SELECT r.*,"+counts+" FROM requests r WHERE r.workspace_id=? AND r.id=?", c.WSID(), id)
		if err == nil && r == nil {
			err = platform.ErrNotFound
		}
		return r, err
	}
	a.API("GET /api/v1/requests/{id}", "viewer", func(c *ctx) error {
		r, err := one(c, c.ID("id"))
		if err != nil {
			return err
		}
		return c.JSON(200, s.apiRequest(r))
	})
	a.API("POST /api/v1/requests", "editor", func(c *ctx) error {
		b, err := body(c)
		if err != nil {
			return err
		}
		names := map[string]string{"grp": "group", "allow": "allow_compatible", "place": "place_id"}
		in := inputOf(c, func(k string) string {
			if n := names[k]; n != "" {
				k = n
			}
			return strings.TrimSpace(b.S(k))
		})
		in.Source, in.Lang = "api", "bn"
		if t, err := time.Parse(time.RFC3339, b.S("needed_at")); err == nil {
			in.NeededAt = t.Unix()
		}
		id, _, err := s.create(c, s.org(c.WSID()), in)
		if err != nil {
			return err
		}
		r, err := one(c, id)
		if err != nil {
			return err
		}
		return c.JSON(201, s.apiRequest(r))
	})
	a.API("GET /api/v1/donors", "editor", func(c *ctx) error {
		rs, err := a.DB.All("SELECT d.*,(SELECT COUNT(*) FROM donations g WHERE g.donor_id=d.id) AS gave FROM donors d WHERE d.workspace_id=? ORDER BY d.id DESC LIMIT 500", c.WSID())
		if err != nil {
			return err
		}
		rules, out := rulesOf(s.org(c.WSID())), []Row{}
		for _, d := range rs {
			v := rules.check(d, s.deferralsOf(d.I("id")), today())
			out = append(out, Row{"code": d["code"], "group": d["grp"], "district": districtName("en", d.I("place")/100), "status": d["status"], "eligible": v.OK && d.S("status") == "active", "next_date": v.From, "donations": d["gave"]})
		}
		return c.JSON(200, Row{"data": out, "note": "Names and numbers are never part of the API."})
	})
	a.API("GET /api/v1/stock", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT k.hospital_id,h.name AS hospital,k.component,k.grp AS \"group\",k.units,k.low,k.updated_at FROM stock k JOIN hospitals h ON h.id=k.hospital_id WHERE k.workspace_id=? ORDER BY 1,3,4", c.WSID())
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"data": rs})
	})
	a.API("PUT /api/v1/stock/{hospital}", "editor", func(c *ctx) error {
		h, err := a.Record("hospitals", c.WSID(), c.ID("hospital"))
		if err != nil {
			return err
		}
		var in struct {
			Units map[string]map[string]int64 `json:"units"` // component, then group
		}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil || len(in.Units) == 0 {
			return platform.UserError(`Send units such as {"units":{"red":{"O+":12}}}.`)
		}
		for k, v := range in.Units {
			for g := range v {
				if !inStock(k) || !inGroups(g) {
					return platform.UserError("Unknown component or blood group.")
				}
			}
		}
		if err := s.setStock(c.WSID(), h.I("id"), c.UID(), func(comp, g, col string) (int64, bool) {
			n, ok := in.Units[comp][g]
			return n, ok && col == "units"
		}); err != nil {
			return err
		}
		s.publish(c.WSID(), "stock")
		return c.JSON(200, Row{"saved": true})
	})
	a.API("GET /api/v1/reports", "viewer", func(c *ctx) error {
		days := daysOf(c)
		all, ds, gs, _, err := s.summary(c, days)
		if err != nil {
			return err
		}
		line := func(l Slice) Row {
			return Row{"name": l.Name, "closed_requests": l.Requests, "fulfilled": l.Done, "fulfilled_percent": l.Share(), "bags": l.Bags, "donated": l.Gave, "median_first_acceptance_seconds": l.Median()}
		}
		d, g := []Row{}, []Row{}
		for _, l := range ds {
			d = append(d, line(l))
		}
		for _, l := range gs {
			g = append(g, line(l))
		}
		return c.JSON(200, Row{"days": days, "total": line(all), "districts": d, "groups": g})
	})
	a.Mux.HandleFunc("GET /api/v1/places", placesJSON)
}

func inStock(s string) bool  { return in(stocked, s) }
func inGroups(s string) bool { return in(groups, s) }
