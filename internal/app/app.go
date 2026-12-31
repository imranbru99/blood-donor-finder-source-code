package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const schema = `
CREATE TABLE IF NOT EXISTS org(workspace_id INTEGER PRIMARY KEY, slug TEXT NOT NULL UNIQUE, name_bn TEXT NOT NULL DEFAULT '', about TEXT NOT NULL DEFAULT '', about_bn TEXT NOT NULL DEFAULT '', phone TEXT NOT NULL DEFAULT '', place INTEGER NOT NULL DEFAULT 1, listed INTEGER NOT NULL DEFAULT 1,
 min_age INTEGER NOT NULL DEFAULT 18, max_age INTEGER NOT NULL DEFAULT 60, min_weight INTEGER NOT NULL DEFAULT 50,
 gap_whole_m INTEGER NOT NULL DEFAULT 90, gap_whole_f INTEGER NOT NULL DEFAULT 120, gap_red_m INTEGER NOT NULL DEFAULT 120, gap_red_f INTEGER NOT NULL DEFAULT 180, gap_platelets_m INTEGER NOT NULL DEFAULT 14, gap_platelets_f INTEGER NOT NULL DEFAULT 14, gap_plasma_m INTEGER NOT NULL DEFAULT 28, gap_plasma_f INTEGER NOT NULL DEFAULT 28,
 per_bag INTEGER NOT NULL DEFAULT 4, wait_critical INTEGER NOT NULL DEFAULT 10, wait_urgent INTEGER NOT NULL DEFAULT 30, wait_normal INTEGER NOT NULL DEFAULT 180, rest_days INTEGER NOT NULL DEFAULT 7, reserve INTEGER NOT NULL DEFAULT 1, quiet_from INTEGER NOT NULL DEFAULT 22, quiet_to INTEGER NOT NULL DEFAULT 7, keep_days INTEGER NOT NULL DEFAULT 30,
 script TEXT NOT NULL DEFAULT '', script_bn TEXT NOT NULL DEFAULT '',
 sms_url TEXT NOT NULL DEFAULT '', sms_format TEXT NOT NULL DEFAULT 'json', sms_to TEXT NOT NULL DEFAULT 'to', sms_text TEXT NOT NULL DEFAULT 'text', sms_field TEXT NOT NULL DEFAULT '', sms_key TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS donors(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, code TEXT NOT NULL, name TEXT NOT NULL, phone TEXT NOT NULL, email TEXT NOT NULL DEFAULT '', pass TEXT NOT NULL DEFAULT '', grp TEXT NOT NULL, sex TEXT NOT NULL, birth TEXT NOT NULL, weight_ok INTEGER NOT NULL DEFAULT 1, place INTEGER NOT NULL, travel_km INTEGER NOT NULL DEFAULT 15, reach TEXT NOT NULL DEFAULT '', last_day TEXT NOT NULL DEFAULT '', last_comp TEXT NOT NULL DEFAULT 'whole', pause_until TEXT NOT NULL DEFAULT '', contact_by TEXT NOT NULL DEFAULT 'call', lang TEXT NOT NULL DEFAULT 'bn', status TEXT NOT NULL DEFAULT 'active', checked INTEGER NOT NULL DEFAULT 0, token TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE, last_asked INTEGER NOT NULL DEFAULT 0, reminded_for TEXT NOT NULL DEFAULT '', consent_at INTEGER NOT NULL, consent_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(workspace_id,phone));
CREATE INDEX IF NOT EXISTS ix_donors_grp ON donors(workspace_id,grp,status);
CREATE TABLE IF NOT EXISTS deferrals(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, donor_id INTEGER NOT NULL, reason TEXT NOT NULL, reason_bn TEXT NOT NULL DEFAULT '', since TEXT NOT NULL, until TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_deferrals ON deferrals(donor_id);
CREATE TABLE IF NOT EXISTS requests(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, code TEXT NOT NULL, patient TEXT NOT NULL, hospital_id INTEGER NOT NULL DEFAULT 0, hospital TEXT NOT NULL, hospital_bn TEXT NOT NULL DEFAULT '', ward TEXT NOT NULL DEFAULT '', place INTEGER NOT NULL, grp TEXT NOT NULL, component TEXT NOT NULL, bags INTEGER NOT NULL, reserve INTEGER NOT NULL DEFAULT 1, allow INTEGER NOT NULL DEFAULT 0, needed_at INTEGER NOT NULL, urgency TEXT NOT NULL, contact_name TEXT NOT NULL, contact_phone TEXT NOT NULL, contact_email TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', proof_name TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, source TEXT NOT NULL, lang TEXT NOT NULL DEFAULT 'bn', token TEXT NOT NULL UNIQUE, secret TEXT NOT NULL, secret_hash TEXT NOT NULL UNIQUE, verified_by INTEGER NOT NULL DEFAULT 0, verified_at INTEGER NOT NULL DEFAULT 0, verified_how TEXT NOT NULL DEFAULT '', auto INTEGER NOT NULL DEFAULT 1, wave INTEGER NOT NULL DEFAULT 0, wave_at INTEGER NOT NULL DEFAULT 0, exhausted INTEGER NOT NULL DEFAULT 0, first_accept_at INTEGER NOT NULL DEFAULT 0, created_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, closed_at INTEGER NOT NULL DEFAULT 0, close_note TEXT NOT NULL DEFAULT '', erased INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_requests ON requests(workspace_id,status,needed_at);
CREATE TABLE IF NOT EXISTS proofs(request_id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, type TEXT NOT NULL, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS asks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, request_id INTEGER NOT NULL, donor_id INTEGER NOT NULL, wave INTEGER NOT NULL, km INTEGER NOT NULL DEFAULT 0, exact INTEGER NOT NULL DEFAULT 1, status TEXT NOT NULL DEFAULT 'asked', token TEXT NOT NULL UNIQUE, asked_at INTEGER NOT NULL, answered_at INTEGER NOT NULL DEFAULT 0, later_until INTEGER NOT NULL DEFAULT 0, via TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '', call_by INTEGER NOT NULL DEFAULT 0, call_until INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ix_asks_once ON asks(request_id,donor_id) WHERE donor_id>0;
CREATE INDEX IF NOT EXISTS ix_asks_donor ON asks(donor_id,status);
CREATE TABLE IF NOT EXISTS donations(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, donor_id INTEGER NOT NULL, request_id INTEGER NOT NULL DEFAULT 0, ask_id INTEGER NOT NULL DEFAULT 0, camp_id INTEGER NOT NULL DEFAULT 0, day TEXT NOT NULL, component TEXT NOT NULL, grp TEXT NOT NULL, place INTEGER NOT NULL DEFAULT 0, at_name TEXT NOT NULL DEFAULT '', confirmed_by INTEGER NOT NULL, confirmed_role TEXT NOT NULL, card TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL);
CREATE UNIQUE INDEX IF NOT EXISTS ix_donations_ask ON donations(ask_id) WHERE ask_id>0;
CREATE INDEX IF NOT EXISTS ix_donations ON donations(workspace_id,donor_id);
CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, donor_id INTEGER NOT NULL DEFAULT 0, request_id INTEGER NOT NULL DEFAULT 0, ask_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, channel TEXT NOT NULL, body TEXT NOT NULL, status TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', tries INTEGER NOT NULL DEFAULT 0, next_at INTEGER NOT NULL DEFAULT 0, by_user INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, done_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_messages ON messages(status,next_at);
CREATE INDEX IF NOT EXISTS ix_messages_ws ON messages(workspace_id,id);
CREATE TABLE IF NOT EXISTS calls(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, ask_id INTEGER NOT NULL, request_id INTEGER NOT NULL, donor_id INTEGER NOT NULL, user_id INTEGER NOT NULL, result TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS reveals(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, donor_id INTEGER NOT NULL, ask_id INTEGER NOT NULL DEFAULT 0, request_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL DEFAULT 0, who TEXT NOT NULL, reason TEXT NOT NULL, ip TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_reveals ON reveals(workspace_id,donor_id);
CREATE TABLE IF NOT EXISTS teams(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, areas TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS placed(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, team_id INTEGER NOT NULL DEFAULT 0, hospital_id INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(workspace_id,user_id));
CREATE TABLE IF NOT EXISTS shifts(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, team_id INTEGER NOT NULL, user_id INTEGER NOT NULL DEFAULT 0, day TEXT NOT NULL, start INTEGER NOT NULL, stop INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_shifts ON shifts(workspace_id,day);
CREATE TABLE IF NOT EXISTS camps(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, name_bn TEXT NOT NULL DEFAULT '', venue TEXT NOT NULL, place INTEGER NOT NULL, day TEXT NOT NULL, start INTEGER NOT NULL, stop INTEGER NOT NULL, slot_min INTEGER NOT NULL, per_slot INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'open', token TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS camp_regs(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, camp_id INTEGER NOT NULL, donor_id INTEGER NOT NULL DEFAULT 0, name TEXT NOT NULL, phone TEXT NOT NULL, grp TEXT NOT NULL DEFAULT '', slot INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'registered', token TEXT NOT NULL UNIQUE, email TEXT NOT NULL DEFAULT '', reminded INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, arrived_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ix_camp_once ON camp_regs(camp_id,phone) WHERE status<>'cancelled' AND phone<>'';
CREATE TABLE IF NOT EXISTS stock(workspace_id INTEGER NOT NULL, hospital_id INTEGER NOT NULL, component TEXT NOT NULL, grp TEXT NOT NULL, units INTEGER NOT NULL DEFAULT 0, low INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL, updated_by INTEGER NOT NULL, PRIMARY KEY(hospital_id,component,grp));
CREATE TABLE IF NOT EXISTS stock_log(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, hospital_id INTEGER NOT NULL, component TEXT NOT NULL, grp TEXT NOT NULL, was INTEGER NOT NULL, units INTEGER NOT NULL, user_id INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS appeals(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, hospital_id INTEGER NOT NULL, component TEXT NOT NULL, grps TEXT NOT NULL, until TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'open', created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS abuse(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, request_id INTEGER NOT NULL DEFAULT 0, ask_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, body TEXT NOT NULL, contact TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'new', result TEXT NOT NULL DEFAULT '', handled_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS blocks(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, hash TEXT NOT NULL, hint TEXT NOT NULL, reason TEXT NOT NULL, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL, UNIQUE(workspace_id,hash));
`

type service struct {
	a     *platform.App
	allow bool // private addresses for the SMS webhook
}

// Setup adds the product to the platform.
func Setup(bg context.Context, a *platform.App) error {
	s := &service{a: a, allow: a.Cfg.AllowPrivateNet}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	for _, m := range s.modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	// a restart may have interrupted a delivery
	if _, err := a.DB.Exec("UPDATE messages SET status='queued' WHERE status='sending'"); err != nil {
		return err
	}
	s.publicRoutes()
	s.donorRoutes()
	s.requestRoutes()
	s.askRoutes()
	s.teamRoutes()
	s.campRoutes()
	s.stockRoutes()
	s.safetyRoutes()
	s.messageRoutes()
	s.reportRoutes()
	s.settingRoutes()
	s.apiRoutes()
	a.KeyOwner = "manager" // keys see the whole group, so they need a coordinator behind them
	a.Dashboard = s.board
	a.Starter = s.starter
	a.Addresses = s.addresses
	a.Home = s.home
	a.Meters = s.meters
	a.Every(bg, 15*time.Second, func(context.Context) { s.tick(platform.Now()) })
	a.Every(bg, 3*time.Second, s.deliver)
	a.Every(bg, 10*time.Minute, func(context.Context) { s.daily(platform.Now()) })
	return nil
}

func (s *service) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "hospitals", Title: "Hospitals", Singular: "hospital", Write: "manager", Order: "name", Icon: "home", Desc: "Hospitals and blood banks of your area. Requests and stock refer to them.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "name_bn", Label: "Name in Bangla", Type: "text", List: true},
			{Name: "place", Label: "Upazila or thana", Type: "place", Required: true, List: true, Help: "Distances to donors are measured from here."},
			{Name: "address", Label: "Address", Type: "text"},
			{Name: "phone", Label: "Phone of the blood bank", Type: "text", Help: "Shown to signed-in people and, with an appeal, to the public."},
			{Name: "has_bank", Label: "Has its own blood bank", Type: "bool", List: true},
		}, Check: func(c *ctx, r Row) error {
			if _, ok := upazilas[r.I("place")]; !ok {
				return c.Oops("Choose an upazila or thana.")
			}
			return nil
		}, Keep: func(ws, id int64) error {
			if s.a.DB.Int("SELECT (SELECT COUNT(*) FROM requests WHERE workspace_id=?1 AND hospital_id=?2 AND status IN('new','open'))+(SELECT COUNT(*) FROM placed WHERE workspace_id=?1 AND hospital_id=?2)", ws, id) > 0 {
				return platform.UserError("This hospital has open requests or staff logins. Close or move them first.")
			}
			_, err := s.a.DB.Exec("DELETE FROM stock WHERE workspace_id=?1 AND hospital_id=?2", ws, id)
			return err
		}},
		{Key: "deferral_reasons", Title: "Waiting periods", Singular: "waiting period", Write: "manager", Order: "name", Icon: "clock", Desc: "Reasons why a donor waits for a while. Donors choose from this list on their own page.", Fields: []platform.Field{
			{Name: "name", Label: "Reason", Type: "text", Required: true, List: true},
			{Name: "name_bn", Label: "Reason in Bangla", Type: "text", List: true},
			{Name: "days", Label: "Days to wait", Type: "number", Required: true, List: true, Help: "Counted from the day it happened or ended."},
		}, Check: func(c *ctx, r Row) error {
			if r.I("days") < 1 || r.I("days") > 3650 {
				return c.Oops("Enter between 1 and 3650 days.")
			}
			return nil
		}},
	}
}

var startReasons = []struct {
	En, Bn string
	Days   int64
}{
	{"New tattoo or piercing", "নতুন ট্যাটু বা শরীর ফোঁড়ানো", 180}, {"Fever, cold or infection", "জ্বর, সর্দি বা সংক্রমণ", 14}, {"Antibiotics", "অ্যান্টিবায়োটিক খাওয়া", 14},
	{"Dengue", "ডেঙ্গু", 180}, {"Malaria", "ম্যালেরিয়া", 365}, {"Surgery", "অস্ত্রোপচার", 180}, {"Tooth pulled", "দাঁত তোলা", 7}, {"Vaccination", "টিকা নেওয়া", 28}, {"Pregnancy or birth", "গর্ভাবস্থা বা সন্তান জন্ম", 365}, {"Received blood", "নিজে রক্ত নেওয়া", 365},
}

const (
	startScript   = "Assalamu alaikum, this is {volunteer} from {group}. Is this a good moment? You signed up as a blood donor. A patient at {hospital} needs {blood} by {when}. Do you feel well today, and could you come? Nobody will ask you for money, and you may say no."
	startScriptBn = "আসসালামু আলাইকুম, আমি {group} থেকে {volunteer} বলছি। এখন কি একটু কথা বলা যাবে? আপনি আমাদের সঙ্গে রক্তদাতা হিসেবে নাম লিখিয়েছেন। {hospital}-এ একজন রোগীর {when}-এর মধ্যে {blood} দরকার। আজ আপনার শরীর ভালো আছে তো? আপনি কি আসতে পারবেন? কেউ আপনার কাছে টাকা চাইবে না, আর না বলতেও কোনো অসুবিধা নেই।"
)

// starter gives a new group its page address, waiting periods and call script.
func (s *service) starter(ws, _ int64) error {
	w, err := s.a.DB.One("SELECT name FROM workspaces WHERE id=?", ws)
	if err != nil {
		return err
	}
	slug := slugOf(w.S("name"))
	if s.a.DB.Int("SELECT COUNT(*) FROM org WHERE slug=?", slug) > 0 {
		slug = fmt.Sprintf("%s-%d", slug, ws)
	}
	if _, err := s.a.DB.Insert("org", Row{"workspace_id": ws, "slug": slug, "script": startScript, "script_bn": startScriptBn}); err != nil {
		return err
	}
	for _, r := range startReasons {
		if _, err := s.a.DB.Insert("deferral_reasons", Row{"workspace_id": ws, "name": r.En, "name_bn": r.Bn, "days": r.Days, "created_at": platform.Now()}); err != nil {
			return err
		}
	}
	return nil
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugOf(s string) string {
	if s = strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-"); s == "" {
		s = "group-" + platform.Token(3)
	}
	return strings.Trim(s[:min(40, len(s))], "-")
}

func (s *service) org(ws int64) Row {
	o, _ := s.a.DB.One("SELECT o.*,w.name FROM org o JOIN workspaces w ON w.id=o.workspace_id WHERE o.workspace_id=?", ws)
	return o
}

func (s *service) addresses() []string {
	out := []string{"/find", "/compatibility"}
	rs, _ := s.a.DB.All("SELECT slug FROM org o JOIN workspaces w ON w.id=o.workspace_id WHERE listed=1 AND w.status='active'")
	for _, r := range rs {
		out = append(out, "/g/"+r.S("slug"))
	}
	return out
}

// tx is a database transaction with the same small helpers as the pool.
type tx struct{ *sql.Tx }

func (t tx) one(q string, args ...any) (Row, error) {
	rs, err := platform.Rows(t.Tx, q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

func (t tx) num(q string, args ...any) int64 {
	var n sql.NullInt64
	_ = t.QueryRow(q, args...).Scan(&n)
	return n.Int64
}

func (t tx) run(q string, args ...any) (int64, error) {
	r, err := t.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func (t tx) insert(table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := t.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// atomic runs fn in one transaction. Transactions take the write lock at once, so they run one after the other.
func (s *service) atomic(fn func(tx) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	if err := fn(tx{t}); err != nil {
		return err
	}
	return t.Commit()
}

func (s *service) publish(ws int64, event string) {
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", ws), event, Row{})
}

// scope is what a signed-in person or an API key may see.
type scope struct {
	ws       int64
	role     string
	All, key bool
	hospital int64
	areas    []int64
	Team     string // shown to volunteers
}

func (s *service) scope(c *ctx) scope {
	x := scope{ws: c.WSID(), role: c.Role, All: c.Can("manager")}
	if strings.HasPrefix(c.R.Header.Get("Authorization"), "Bearer ") {
		x.key, x.All = true, true // keys are made by coordinators; the API never shows personal data
		return x
	}
	if x.All {
		return x
	}
	p, _ := s.a.DB.One("SELECT p.hospital_id,t.areas,t.name FROM placed p LEFT JOIN teams t ON t.id=p.team_id AND t.workspace_id=p.workspace_id WHERE p.workspace_id=? AND p.user_id=?", x.ws, c.UID())
	if c.Role == "viewer" {
		x.hospital = p.I("hospital_id")
		return x
	}
	x.areas, x.Team = ids(p.S("areas")), p.S("name")
	// a group without teams has not divided its area yet
	x.All = s.a.DB.Int("SELECT COUNT(*) FROM teams WHERE workspace_id=?", x.ws) == 0
	return x
}

// areaSQL limits a place column. The numbers come from the database, never from a visitor.
func areaSQL(col string, areas []int64) string {
	if len(areas) == 0 {
		return "1=0"
	}
	l := joinIDs(areas)
	return "(" + col + " IN(" + l + ") OR " + col + "/100 IN(" + l + "))"
}

// requests is the condition for the requests a person may see. The table is called r.
func (x scope) requests() string {
	switch {
	case x.All:
		return "1=1"
	case x.role == "viewer":
		return fmt.Sprintf("(r.hospital_id=%d AND r.hospital_id>0)", x.hospital)
	}
	return areaSQL("r.place", x.areas)
}

// donors is the condition for the donors a person may see. The table is called d.
func (x scope) donors() string {
	switch {
	case x.role == "viewer":
		return "1=0"
	case x.All:
		return "1=1"
	}
	return areaSQL("d.place", x.areas)
}

func (s *service) request(c *ctx, id int64) (Row, scope, error) {
	x := s.scope(c)
	r, err := s.a.DB.One("SELECT r.* FROM requests r WHERE r.id=? AND r.workspace_id=? AND "+x.requests(), id, x.ws)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, x, err
}

func (s *service) donor(c *ctx, id int64) (Row, scope, error) {
	x := s.scope(c)
	r, err := s.a.DB.One("SELECT d.* FROM donors d WHERE d.id=? AND d.workspace_id=? AND "+x.donors(), id, x.ws)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, x, err
}

var (
	bdPhone  = regexp.MustCompile(`^01[0-9]{9}$`)
	toASCII  = strings.NewReplacer("০", "0", "১", "1", "২", "2", "৩", "3", "৪", "4", "৫", "5", "৬", "6", "৭", "7", "৮", "8", "৯", "9")
	notDigit = regexp.MustCompile(`[^0-9]`)
	anEmail  = regexp.MustCompile(`^[^\s@<>"',;]+@[^\s@<>"',;]+\.[^\s@<>"',;]+$`)
)

// cleanPhone accepts 01700-000001, +880 1700 000001 and Bangla digits.
func cleanPhone(s string) (string, bool) {
	n := notDigit.ReplaceAllString(toASCII.Replace(s), "")
	n = strings.TrimPrefix(strings.TrimPrefix(n, "00"), "88")
	return n, bdPhone.MatchString(n)
}

func showPhone(s string) string {
	if len(s) != 11 {
		return s
	}
	return s[:5] + "-" + s[5:]
}

// initialsOf turns a name into "R. H." for public pages.
func initialsOf(name string) string {
	out := []string{}
	for _, w := range strings.Fields(name) {
		r := []rune(w)
		if len(r) == 0 || strings.ContainsRune(".-,()", r[0]) {
			continue
		}
		n := 1
		for n < len(r) && r[n] >= 0x0981 && r[n] <= 0x0983 || n < len(r) && r[n] >= 0x09BC && r[n] <= 0x09CD {
			n++ // keep Bangla vowel signs with their letter
		}
		out = append(out, strings.ToUpper(string(r[:n]))+".")
		if len(out) == 3 {
			break
		}
	}
	return strings.Join(out, " ")
}

// firstName hides the rest of a name in lists: "Tanvir A."
func firstName(name string) string {
	p := strings.Fields(name)
	if len(p) < 2 {
		return name
	}
	last := []rune(p[len(p)-1])
	return p[0] + " " + string(last[:1]) + "."
}

func at(unix int64) time.Time { return time.Unix(unix, 0).In(platform.Zone) }
func dayOf(unix int64) string { return at(unix).Format(dayForm) }
func today() string           { return dayOf(platform.Now()) }

func addDays(day string, n int) string {
	t, _ := time.Parse(dayForm, day)
	return t.AddDate(0, 0, n).Format(dayForm)
}

func when(s string) int64 {
	t, err := time.ParseInLocation("2006-01-02T15:04", s, platform.Zone)
	if err != nil {
		return 0
	}
	return t.Unix()
}

func minuteOf(s string) (int64, bool) {
	t, err := time.Parse("15:04", s)
	return int64(t.Hour()*60 + t.Minute()), err == nil
}

func clockOf(lang string, minute int64) string {
	return platform.Clock(lang, time.Date(2026, 1, 1, 0, int(minute), 0, 0, time.UTC))
}

func when2(lang string, unix int64) string {
	return platform.Day(lang, at(unix)) + ", " + platform.Clock(lang, at(unix))
}

func pick(lang string, r Row, col string) string {
	if v := r.S(col + "_bn"); lang == "bn" && v != "" {
		return v
	}
	return r.S(col)
}

// words are the short labels that templates look up by value.
var words = map[string]string{
	"asked": "Asked", "accepted": "Accepted", "declined": "Cannot", "later": "Asks later", "released": "Not needed any more", "gave": "Gave blood", "noshow": "Did not come",
	"new": "To be checked", "open": "Open", "fulfilled": "Fulfilled", "cancelled": "Cancelled", "expired": "Expired", "rejected": "Rejected",
	"critical": "Within hours", "urgent": "Today", "normal": "Planned",
	"active": "Active", "unreachable": "Wrong number", "blocked": "Blocked", "male": "Male", "female": "Female",
	"call": "Phone call", "sms": "SMS", "whatsapp": "WhatsApp", "email": "Email", "message": "Messages only, no calls", "copy": "By hand",
	"public": "Public page", "hospital": "Hospital", "team": "Volunteer", "api": "API",
	"registered": "Registered", "arrived": "Checked in", "deferred": "Turned away", "queued": "Waiting", "sending": "Sending", "sent": "Sent", "failed": "Failed", "closed": "Closed",
	"agreed": "Agreed", "no_answer": "No answer", "busy": "Busy", "call_back": "Call back later", "wrong": "Wrong number",
	"money": "Asked for money", "fake": "Not a real request", "rude": "Rude or threatening", "privacy": "Shared my number", "other": "Something else", "handled": "Handled",
	"whole": "Whole blood", "red": "Red cells", "platelets": "Platelets", "plasma": "Plasma", "not_configured": "Not configured", "answered": "Answered", "high": "High", "low": "Low", "pending": "Pending", "paid": "Paid", "void": "Void", "configured": "Configured", "running": "Running", "owner": "Owner",
	"ask": "Request to a donor", "link": "Private link", "thanks": "Thank you", "again": "Can give again", "donor_yes": "Donor found", "camp": "Blood camp", "enough": "No longer needed",
}

func label(lang, k string) string {
	if w, ok := words[k]; ok {
		return platform.T(lang, w)
	}
	return k
}

func groupClass(g string) string { return "g-" + strings.ToLower(strings.TrimRight(g, "+-")) }

func init() {
	f := func(name string, fn func(lang string) any) { platform.Funcs[name] = fn }
	f("place", func(l string) any { return func(v any) string { return placeName(l, Row{"v": v}.I("v")) } })
	f("dists", func(l string) any { return func() []District { return sortedDistricts(l) } })
	f("nm", func(l string) any {
		return func(en, bn string) string {
			if l == "bn" && bn != "" {
				return bn
			}
			return en
		}
	})
	f("word", func(l string) any { return func(v any) string { return label(l, Row{"v": v}.S("v")) } })
	f("gc", func(string) any { return groupClass })
	f("why", func(l string) any { return func(r Reason) string { return r.in(l) } })
	f("first", func(string) any { return firstName })
	f("inits", func(string) any { return initialsOf })
	f("phone", func(string) any { return showPhone })
	f("pick", func(l string) any { return func(r Row, k string) string { return pick(l, r, k) } })
	f("minute", func(l string) any { return func(v any) string { return clockOf(l, Row{"v": v}.I("v")) } })
	f("hm", func(string) any {
		return func(v any) string { n := Row{"v": v}.I("v"); return fmt.Sprintf("%02d:%02d", n/60, n%60) }
	})
	f("bags", func(string) any {
		return func(r Row) []string { // one entry for each bag: gave, accepted or open
			out := []string{}
			for i := int64(0); i < min(r.I("bags"), 12); i++ {
				k := ""
				if i < r.I("gave") {
					k = "gave"
				} else if i < r.I("gave")+r.I("accepted") {
					k = "yes"
				}
				out = append(out, k)
			}
			return out
		}
	})
	f("groups", func(string) any { return func() []string { return groups } })
	f("comps", func(string) any { return func() []string { return components } })
	f("among2", func(string) any { return func(v string, l ...string) bool { return slices.Contains(l, v) } })
	f("add", func(string) any { return func(a, b any) int64 { return Row{"a": a}.I("a") + Row{"b": b}.I("b") } })
	f("areas", func(string) any { return ids })
}

var errEnough = errors.New("enough donors")

// home shows what this installation is doing right now. Nothing on the page is invented.
func (s *service) home(*ctx) Row {
	rs, _ := s.publicRequests("r.status='open' AND o.listed=1 ORDER BY CASE r.urgency WHEN 'critical' THEN 0 WHEN 'urgent' THEN 1 ELSE 2 END,r.needed_at LIMIT 3")
	return Row{"Rows": rs}
}

func (s *service) meters(ws int64, p platform.Plan) []Row {
	return []Row{
		{"Label": "Donors", "Used": s.a.DB.Int("SELECT COUNT(*) FROM donors WHERE workspace_id=?", ws), "Limit": p.Limits["donors"]},
		{"Label": "Logins", "Used": s.a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=?", ws), "Limit": p.Limits["seats"]},
	}
}
