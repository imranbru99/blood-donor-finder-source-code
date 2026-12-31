package app

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

var urgencies = []string{"critical", "urgent", "normal"}

// Input is a new request from any door: public page, panel or API.
type Input struct {
	Patient, Hospital, Ward, Group, Component, Urgency string
	ContactName, ContactPhone, ContactEmail, Note      string
	HospitalID, Place, Bags, NeededAt                  int64
	Allow                                              bool
	Lang, Source                                       string
	User                                               int64
	Checked                                            string // how a volunteer checked it; empty means not yet
	Proof                                              []byte
	ProofName, ProofType                               string
}

func num(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(toASCII.Replace(s)), 10, 64)
	return n
}

func inputOf(c *ctx, f func(string) string) Input {
	in := Input{Patient: f("patient"), Hospital: f("hospital"), Ward: f("ward"), Group: f("grp"), Component: f("component"), Urgency: f("urgency"), ContactName: f("contact_name"), ContactPhone: f("contact_phone"), ContactEmail: f("contact_email"), Note: f("note"), HospitalID: num(f("hospital_id")), Place: num(f("place")), Bags: num(f("bags")), NeededAt: when(f("needed_at")), Allow: f("allow") == "1" || f("allow") == "true", Lang: c.Lang, User: c.UID()}
	return in
}

// proofOf reads the optional document of a form.
func proofOf(c *ctx, in *Input) error {
	f, h, err := c.R.FormFile("proof")
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 3<<20+1))
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	t := http.DetectContentType(b)
	if len(b) > 3<<20 || !slices.Contains([]string{"image/jpeg", "image/png", "application/pdf"}, t) {
		return c.Oops("The document must be a JPG, PNG or PDF of at most 3 MB.")
	}
	in.Proof, in.ProofType, in.ProofName = b, t, platform.Trunc(80, h.Filename)
	return nil
}

// create checks and stores a request. It returns its id and the private link of the family.
func (s *service) create(c *ctx, o Row, in Input) (int64, string, error) {
	ws := o.I("workspace_id")
	var hos Row
	if in.HospitalID > 0 {
		hos, _ = s.a.DB.One("SELECT * FROM hospitals WHERE id=? AND workspace_id=?", in.HospitalID, ws)
		if hos == nil {
			return 0, "", c.Oops("Choose a hospital.")
		}
		in.Hospital, in.Place = hos.S("name"), hos.I("place")
	}
	phone, ok := cleanPhone(in.ContactPhone)
	switch _, place := upazilas[in.Place]; {
	case strings.TrimSpace(in.Patient) == "":
		return 0, "", c.Oops("Enter the name of the patient. Public pages show only initials.")
	case in.Hospital == "" || !place:
		return 0, "", c.Oops("Choose the hospital, or enter its name and upazila.")
	case !slices.Contains(groups, in.Group) || !slices.Contains(components, in.Component):
		return 0, "", c.Oops("Choose the blood group and what is needed.")
	case in.Bags < 1 || in.Bags > 20:
		return 0, "", c.Oops("Enter between 1 and 20 bags.")
	case !slices.Contains(urgencies, in.Urgency):
		return 0, "", c.Oops("Choose how urgent it is.")
	case in.NeededAt < platform.Now()-600 || in.NeededAt > platform.Now()+120*86400:
		return 0, "", c.Oops("Enter a time in the next 120 days.")
	case strings.TrimSpace(in.ContactName) == "" || !ok:
		return 0, "", c.Oops("Enter a contact person and a mobile number such as 01700-000000.")
	case in.ContactEmail != "" && !anEmail.MatchString(in.ContactEmail):
		return 0, "", c.Oops("Enter a valid email address or leave it empty.")
	}
	if s.blocked(ws, phone) {
		return 0, "", c.Oops("This request could not be accepted. Please call the group.")
	}
	if n := s.a.DB.Int("SELECT COUNT(*) FROM requests WHERE workspace_id=? AND contact_phone=? AND grp=? AND component=? AND hospital=? AND status IN('new','open') AND patient=?", ws, phone, in.Group, in.Component, in.Hospital, in.Patient); n > 0 {
		return 0, "", c.Oops("This request is already on the board.")
	}
	secret, now := platform.Token(18), platform.Now()
	rec := Row{"workspace_id": ws, "code": "", "patient": platform.Trunc(80, in.Patient), "hospital_id": in.HospitalID, "hospital": platform.Trunc(120, in.Hospital), "hospital_bn": hos.S("name_bn"), "ward": platform.Trunc(80, in.Ward), "place": in.Place, "grp": in.Group, "component": in.Component, "bags": in.Bags, "reserve": o.I("reserve"), "allow": in.Allow && in.Component != "whole", "needed_at": in.NeededAt, "urgency": in.Urgency, "contact_name": platform.Trunc(80, in.ContactName), "contact_phone": phone, "contact_email": in.ContactEmail, "note": platform.Trunc(600, in.Note), "proof_name": in.ProofName, "status": "new", "source": in.Source, "lang": in.Lang, "token": platform.Token(8), "secret": s.a.Seal(secret), "secret_hash": platform.Hash(secret), "created_by": in.User, "created_at": now}
	if in.Checked != "" {
		rec["status"], rec["verified_by"], rec["verified_at"], rec["verified_how"], rec["wave_at"] = "open", in.User, now, platform.Trunc(160, in.Checked), now
	}
	id := int64(0)
	err := s.atomic(func(t tx) error {
		var err error
		if id, err = t.insert("requests", rec); err != nil {
			return err
		}
		if _, err = t.run("UPDATE requests SET code=? WHERE id=?", fmt.Sprintf("R-%04d", id), id); err != nil {
			return err
		}
		if len(in.Proof) > 0 {
			_, err = t.insert("proofs", Row{"request_id": id, "workspace_id": ws, "type": in.ProofType, "data": in.Proof})
		}
		return err
	})
	if err != nil {
		return 0, "", err
	}
	if in.Checked == "" {
		s.tell(ws, rec, fmt.Sprintf("/app/requests/%d", id), "New request to check: %s, %s", in.Group, rec.S("hospital"))
	}
	s.publish(ws, "board")
	return id, secret, nil
}

// tell notifies coordinators and the volunteers whose area covers the request.
// Each of them reads it in the language of the account.
func (s *service) tell(ws int64, r Row, href, text string, args ...any) {
	ms, _ := s.a.DB.All("SELECT m.user_id,m.role,u.lang,p.hospital_id,t.areas FROM members m JOIN users u ON u.id=m.user_id LEFT JOIN placed p ON p.workspace_id=m.workspace_id AND p.user_id=m.user_id LEFT JOIN teams t ON t.id=p.team_id WHERE m.workspace_id=?", ws)
	open := s.a.DB.Int("SELECT COUNT(*) FROM teams WHERE workspace_id=?", ws) == 0
	for _, m := range ms {
		ok := m.S("role") == "owner" || m.S("role") == "manager"
		switch m.S("role") {
		case "editor":
			ok = open || covers(ids(m.S("areas")), r.I("place"))
		case "viewer":
			ok = m.I("hospital_id") > 0 && m.I("hospital_id") == r.I("hospital_id")
		}
		if ok {
			s.a.Notify(m.I("user_id"), platform.T(m.S("lang"), text, args...), href)
		}
	}
}

const counts = `(SELECT COUNT(*) FROM asks a WHERE a.request_id=r.id AND a.status='gave') AS gave,(SELECT COUNT(*) FROM asks a WHERE a.request_id=r.id AND a.status='accepted') AS accepted,(SELECT COUNT(*) FROM asks a WHERE a.request_id=r.id) AS asked,(SELECT COUNT(*) FROM asks a WHERE a.request_id=r.id AND a.status='asked') AS waiting`

func (s *service) requestRoutes() {
	a := s.a
	a.Member("GET /app/requests", "viewer", func(c *ctx) error {
		x, args, where := s.scope(c), []any{c.WSID()}, "r.workspace_id=?"
		st := c.F("status")
		switch {
		case st == "" || st == "live":
			st, where = "live", where+" AND r.status IN('new','open')"
		case st != "all":
			where, args = where+" AND r.status=?", append(args, st)
		}
		if g := c.F("grp"); g != "" {
			where, args = where+" AND r.grp=?", append(args, g)
		}
		if q := c.F("q"); q != "" {
			where, args = where+" AND (r.hospital LIKE ? OR r.code LIKE ?)", append(args, "%"+q+"%", "%"+q+"%")
		}
		rows, err := a.DB.All("SELECT r.*,"+counts+" FROM requests r WHERE "+where+" AND "+x.requests()+" ORDER BY CASE WHEN r.status IN('new','open') THEN 0 ELSE 1 END, CASE WHEN r.status IN('new','open') THEN r.needed_at ELSE -r.id END LIMIT 200", args...)
		if err != nil {
			return err
		}
		return c.Render("requests", Row{"Title": "Requests", "Rows": rows, "Status": st, "Grp": c.F("grp"), "Q": c.F("q"), "X": x, "States": []string{"live", "new", "open", "fulfilled", "expired", "cancelled", "rejected", "all"}})
	})
	a.Member("GET /app/requests/new", "viewer", func(c *ctx) error {
		x := s.scope(c)
		hs, err := s.hospitals(x)
		if err != nil {
			return err
		}
		return c.Render("request_new", Row{"Title": "New request", "Hospitals": hs, "Own": x.hospital, "Staff": c.Can("editor"), "Soon": at(platform.Now() + 6*3600).Format("2006-01-02T15:00"), "Org": s.org(x.ws)})
	})
	a.Member("POST /app/requests", "viewer", func(c *ctx) error {
		x := s.scope(c)
		in := inputOf(c, c.F)
		in.Source = "team"
		if c.Role == "viewer" {
			if x.hospital == 0 {
				return platform.ErrForbidden
			}
			in.HospitalID, in.Source = x.hospital, "hospital"
		} else if in.Checked = c.F("checked"); in.Checked == "" && c.F("is_checked") == "1" {
			return c.Oops("Write how you checked the request.")
		}
		if err := proofOf(c, &in); err != nil {
			return err
		}
		id, _, err := s.create(c, s.org(x.ws), in)
		if err != nil {
			return err
		}
		c.Audit("request.create", fmt.Sprintf("R-%04d", id))
		if in.Checked != "" {
			_, _ = s.wave(id, 0, false)
		}
		return c.Go(fmt.Sprintf("/app/requests/%d", id), "The request is on the board.")
	})
	a.Member("GET /app/requests/{id}", "viewer", s.requestPage)
	a.Member("GET /app/requests/{id}/proof", "viewer", func(c *ctx) error {
		r, _, err := s.request(c, c.ID("id"))
		if err != nil {
			return err
		}
		p, _ := a.DB.One("SELECT * FROM proofs WHERE request_id=? AND workspace_id=?", r.I("id"), c.WSID())
		if p == nil {
			return platform.ErrNotFound
		}
		c.Audit("request.proof", r.S("code"))
		c.W.Header().Set("Content-Type", p.S("type"))
		c.W.Header().Set("Content-Disposition", "inline")
		_, err = c.W.Write([]byte(p.S("data")))
		return err
	})
	act := func(path, min string, fn func(*ctx, Row) (string, error)) {
		a.Member("POST /app/requests/{id}/"+path, min, func(c *ctx) error {
			r, _, err := s.request(c, c.ID("id"))
			if err != nil {
				return err
			}
			msg, err := fn(c, r)
			if err != nil {
				return err
			}
			c.Audit("request."+path, r.S("code"))
			s.publish(c.WSID(), "board")
			return c.Go(fmt.Sprintf("/app/requests/%d", r.I("id")), msg)
		})
	}
	act("verify", "editor", func(c *ctx, r Row) (string, error) {
		how := c.F("how")
		if how == "" {
			return "", c.Oops("Write how you checked the request.")
		}
		n, err := a.DB.Changed("UPDATE requests SET status='open',verified_by=?,verified_at=?,verified_how=?,wave_at=? WHERE id=? AND status='new'", c.UID(), platform.Now(), platform.Trunc(160, how), platform.Now(), r.I("id"))
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", c.Oops("Somebody else has already decided about this request.")
		}
		k, err := s.wave(r.I("id"), r.I("wave"), false)
		return c.Say("Checked and public. %s donors were asked.", k), err
	})
	act("reject", "editor", func(c *ctx, r Row) (string, error) {
		n, err := a.DB.Changed("UPDATE requests SET status='rejected',closed_at=?,close_note=? WHERE id=? AND status='new'", platform.Now(), platform.Trunc(200, c.F("why")), r.I("id"))
		if err == nil && n == 0 {
			err = c.Oops("Somebody else has already decided about this request.")
		}
		return "The request was rejected.", err
	})
	act("wave", "editor", func(c *ctx, r Row) (string, error) {
		if r.S("status") != "open" {
			return "", c.Oops("Only an open request can ask donors.")
		}
		if num(c.F("wave")) != r.I("wave") {
			return "", c.Oops("Another wave has just started. Look at the new answers first.")
		}
		k, err := s.wave(r.I("id"), r.I("wave"), false)
		if err == nil && k == 0 {
			return "", c.Oops("There is nobody left to ask within reach, or enough donors have accepted.")
		}
		return c.Say("%s donors were asked.", k), err
	})
	act("settings", "editor", func(c *ctx, r Row) (string, error) {
		res := num(c.F("reserve"))
		if res < 0 || res > 10 {
			return "", c.Oops("Choose a reserve between 0 and 10.")
		}
		_, err := a.DB.Run("UPDATE requests SET auto=?,reserve=?,allow=?,wave_at=MAX(wave_at,?),exhausted=0 WHERE id=?", c.F("auto") == "1", res, c.F("allow") == "1" && r.S("component") != "whole", platform.Now(), r.I("id"))
		return "Saved.", err
	})
	act("close", "viewer", func(c *ctx, r Row) (string, error) {
		to := c.F("as")
		if to != "fulfilled" && to != "cancelled" {
			return "", c.Oops("Choose how the request ended.")
		}
		return "The request is closed.", s.close(r.I("id"), to, c.F("why"))
	})
	act("extend", "editor", func(c *ctx, r Row) (string, error) {
		n := when(c.F("needed_at"))
		if n < platform.Now() || n > platform.Now()+120*86400 {
			return "", c.Oops("Enter a time in the next 120 days.")
		}
		if !slices.Contains([]string{"open", "new", "expired"}, r.S("status")) || r.B("erased") {
			return "", c.Oops("This request is closed.")
		}
		_, err := a.DB.Run("UPDATE requests SET needed_at=?,status=CASE WHEN status='expired' THEN 'open' ELSE status END,closed_at=0,wave_at=?,exhausted=0 WHERE id=?", n, platform.Now(), r.I("id"))
		return "Saved.", err
	})
}

func (s *service) hospitals(x scope) ([]Row, error) {
	if x.role == "viewer" && !x.key {
		return s.a.DB.All("SELECT * FROM hospitals WHERE workspace_id=? AND id=?", x.ws, x.hospital)
	}
	return s.a.DB.All("SELECT * FROM hospitals WHERE workspace_id=? ORDER BY name", x.ws)
}

// close ends a request and lets the remaining donors go.
func (s *service) close(id int64, to, why string) error {
	r, err := s.a.DB.One("SELECT * FROM requests WHERE id=?", id)
	if err != nil || r == nil {
		return err
	}
	o := s.org(r.I("workspace_id"))
	err = s.atomic(func(t tx) error {
		n, err := t.run("UPDATE requests SET status=?,closed_at=?,close_note=? WHERE id=? AND status IN('new','open')", to, platform.Now(), platform.Trunc(200, why), id)
		if err != nil || n == 0 {
			return err
		}
		return s.release(t, o, r)
	})
	if err == nil {
		s.publish(r.I("workspace_id"), "board")
	}
	return err
}

// release tells donors who said yes that they need not come, and frees everybody else quietly.
func (s *service) release(t tx, o, r Row) error {
	ds, err := platform.Rows(t.Tx, "SELECT d.*,a.id AS ask FROM asks a JOIN donors d ON d.id=a.donor_id WHERE a.request_id=? AND a.status='accepted'", r.I("id"))
	if err != nil {
		return err
	}
	for _, d := range ds {
		body := platform.T(d.S("lang"), "%s: request %s no longer needs you. Thank you for being ready. We will not count this as a donation, so you can help somebody else.", pick(d.S("lang"), o, "name"), r.S("code"))
		if err := s.send(t, o, d, r.I("id"), d.I("ask"), "enough", body, 0); err != nil {
			return err
		}
	}
	_, err = t.run("UPDATE asks SET status='released',answered_at=CASE WHEN answered_at=0 THEN ? ELSE answered_at END WHERE request_id=? AND status IN('asked','later','accepted')", platform.Now(), r.I("id"))
	return err
}

func (s *service) requestPage(c *ctx) error {
	r, x, err := s.request(c, c.ID("id"))
	if err != nil {
		return err
	}
	a, id := s.a, r.I("id")
	full, err := a.DB.One("SELECT r.*,"+counts+",u.name AS verifier FROM requests r LEFT JOIN users u ON u.id=r.verified_by WHERE r.id=?", id)
	if err != nil {
		return err
	}
	asks, err := a.DB.All(`SELECT a.*,d.name,d.phone,d.grp,d.place,d.contact_by,d.code AS dcode,
 (SELECT COUNT(*) FROM reveals v WHERE v.ask_id=a.id AND v.user_id=?) AS seen,
 (SELECT result||'|'||created_at FROM calls k WHERE k.ask_id=a.id ORDER BY k.id DESC LIMIT 1) AS last_call,
 (SELECT card FROM donations o WHERE o.ask_id=a.id) AS card, cu.name AS caller
 FROM asks a LEFT JOIN donors d ON d.id=a.donor_id LEFT JOIN users cu ON cu.id=a.call_by AND a.call_until>?
 WHERE a.request_id=? ORDER BY CASE a.status WHEN 'gave' THEN 0 WHEN 'accepted' THEN 1 WHEN 'later' THEN 2 WHEN 'asked' THEN 3 ELSE 4 END, a.wave, a.id`, c.UID(), platform.Now(), id)
	if err != nil {
		return err
	}
	come, rest := []Row{}, []Row{}
	for _, k := range asks {
		s.shield(c, full, k)
		if k.S("last_call") != "" {
			res, t, _ := strings.Cut(k.S("last_call"), "|")
			k["call_result"], k["call_at"] = res, num(t)
		}
		if st := k.S("status"); st == "gave" || st == "accepted" || st == "noshow" {
			come = append(come, k)
		} else {
			rest = append(rest, k)
		}
	}
	d := Row{"Title": full.S("code"), "R": full, "Come": come, "Asks": rest, "Staff": c.Can("editor"), "X": x, "Base": a.Cfg.BaseURL, "Share": s.shareText(c.Lang, full), "Now": platform.Now(), "Today": today(), "Needed": at(full.I("needed_at")).Format("2006-01-02T15:04"), "Open": full.I("bags") + full.I("reserve") - full.I("gave") - full.I("accepted")}
	if c.Can("editor") {
		if full.S("status") == "open" {
			next, left, err := s.candidates(full, s.org(x.ws))
			if err != nil {
				return err
			}
			d["Total"], d["Left"] = len(next), left
			d["Next"] = next[:min(len(next), 6)]
			d["Size"] = min(int64(len(next)), waveSize(d["Open"].(int64), s.org(x.ws).I("per_bag")))
		}
		d["Msgs"], _ = a.DB.All("SELECT m.*,d.name FROM messages m LEFT JOIN donors d ON d.id=m.donor_id WHERE m.request_id=? AND m.workspace_id=? AND m.status='copy' ORDER BY m.id DESC LIMIT 30", id, x.ws)
		d["Private"] = a.Cfg.BaseURL + "/n/" + a.Open(full.S("secret"))
	}
	return c.Render("request", d)
}

// shield removes the number from a record unless this person has opened it and still may see it.
func (s *service) shield(c *ctx, r, k Row) {
	k["may"] = s.mayOpen(c, r, k)
	if !k.B("may") || k.I("seen") == 0 {
		k["phone"] = ""
	}
	if !c.Can("editor") && !slices.Contains([]string{"accepted", "gave"}, k.S("status")) {
		k["name"], k["dcode"] = "", ""
	}
}

// mayOpen is the rule for numbers: staff may call donors who allow calls while the request is open.
// Everybody else, and donors who only want messages, need an acceptance first.
func (s *service) mayOpen(c *ctx, r, k Row) bool {
	said := k.S("status") == "accepted" || k.S("status") == "gave"
	if r.S("status") != "open" && !(said && r.I("closed_at") > platform.Now()-3*86400) {
		return false
	}
	if said {
		return true
	}
	return c.Can("editor") && k.S("contact_by") != "message" && (k.S("status") == "asked" || k.S("status") == "later")
}

func (s *service) shareText(lang string, r Row) string {
	open := max(1, r.I("bags")-r.I("gave"))
	return platform.T(lang, "%s blood needed: %s, %s bags. %s, %s. Needed by %s. Volunteers have checked this request. Details: %s No money, please report anyone who asks for it.",
		r.S("grp"), label(lang, r.S("component")), open, pick(lang, r, "hospital"), placeName(lang, r.I("place")), when2(lang, r.I("needed_at")), s.a.Cfg.BaseURL+"/r/"+r.S("token"))
}

// waveWait is the time between two waves in seconds.
func waveWait(o Row, urgency string) int64 {
	return max(1, o.I("wait_"+urgency)) * 60
}

func hourOf(unix int64) int64 { return int64(at(unix).Hour()) }

// morning is the end of the quiet hours.
func morning(unix, to int64) int64 {
	t := at(unix)
	m := time.Date(t.Year(), t.Month(), t.Day(), int(to), 0, 0, 0, platform.Zone)
	if !m.After(t) {
		m = m.AddDate(0, 0, 1)
	}
	return m.Unix()
}
