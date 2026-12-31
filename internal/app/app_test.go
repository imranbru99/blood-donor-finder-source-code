package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

type env struct {
	t    *testing.T
	a    *platform.App
	s    *service
	h    http.Handler
	jars map[string]string
	ws   int64
}

// start runs the whole product with its real templates and the demo data.
func start(t *testing.T) *env {
	t.Helper()
	a, err := platform.New(platform.Config{DataDir: t.TempDir(), BaseURL: "http://127.0.0.1", Secret: "test-secret-test-secret-test-secret", Demo: true}, Brand, os.DirFS("../../web"))
	if err != nil {
		t.Fatal(err)
	}
	bg, stop := context.WithCancel(context.Background())
	stop() // the timers stay off, the tests call the steps themselves
	if err := Setup(bg, a); err != nil {
		t.Fatal(err)
	}
	if err := a.SeedDemo(Seed); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	e := &env{t: t, a: a, s: &service{a: a}, h: a.Handler(), jars: map[string]string{}}
	e.ws = a.DB.Int("SELECT workspace_id FROM org WHERE slug='shurjo'")
	return e
}

func (e *env) do(user, method, path string, f url.Values) *httptest.ResponseRecorder {
	e.t.Helper()
	if user != "" && e.jars[user] == "" {
		w := e.do("", "POST", "/login", url.Values{"email": {user + "@demo.test"}, "password": {"demo-pass-2026"}})
		for _, c := range w.Result().Cookies() {
			if c.Name == "sid" {
				e.jars[user] = c.Value
			}
		}
		if e.jars[user] == "" {
			e.t.Fatal("no login for", user, w.Code)
		}
	}
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(f.Encode()))
	r.Header.Set("Origin", "http://127.0.0.1")
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if user != "" {
		r.AddCookie(&http.Cookie{Name: "sid", Value: e.jars[user]})
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func (e *env) get(user, path string, want int) string {
	e.t.Helper()
	w := e.do(user, "GET", path, nil)
	if w.Code != want {
		e.t.Errorf("%s GET %s: %d, want %d", user, path, w.Code, want)
	}
	return w.Body.String()
}

// flash is the message a form answered with.
func flash(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == "flash" {
			v, _ := url.QueryUnescape(c.Value)
			return v
		}
	}
	return ""
}

func (e *env) post(user, path string, f url.Values) string {
	e.t.Helper()
	w := e.do(user, "POST", path, f)
	if w.Code != 303 && w.Code != 422 && w.Code != 200 {
		e.t.Errorf("%s POST %s: %d %s", user, path, w.Code, platform.Trunc(200, w.Body.String()))
	}
	return flash(w)
}

func (e *env) one(q string, args ...any) Row {
	e.t.Helper()
	r, err := e.a.DB.One(q, args...)
	if err != nil || r == nil {
		e.t.Fatal(q, err)
	}
	return r
}

// other makes a second group with one hospital, one donor and one open request.
func (e *env) other() (ws, donor, request int64) {
	db := e.a.DB
	uid, _ := db.Insert("users", Row{"email": "else@example.com", "name": "Else Where", "password": "x", "role": "user", "status": "active", "created_at": platform.Now()})
	ws, err := db.Insert("workspaces", Row{"name": "Another group", "plan": "free", "status": "active", "created_at": platform.Now()})
	if err != nil {
		e.t.Fatal(err)
	}
	_, _ = db.Insert("members", Row{"workspace_id": ws, "user_id": uid, "role": "owner"})
	if err := e.s.starter(ws, uid); err != nil {
		e.t.Fatal(err)
	}
	return ws, e.donor(ws, "O+", 106, 1), e.need(ws, Row{"grp": "O+"})
}

func (e *env) donor(ws int64, grp string, place int64, i int) int64 {
	e.t.Helper()
	tok := platform.Token(18)
	id, err := e.a.DB.Insert("donors", Row{"workspace_id": ws, "code": fmt.Sprintf("T-%04d", i), "name": fmt.Sprintf("Test Person%d", i), "phone": fmt.Sprintf("01799%06d", i), "grp": grp, "sex": "male", "birth": "1995-05-05", "weight_ok": 1, "place": place, "travel_km": 15, "last_comp": "whole", "contact_by": "call", "lang": "en", "checked": 1, "token": e.a.Seal(tok), "token_hash": platform.Hash(tok), "consent_at": platform.Now(), "created_at": platform.Now()})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) need(ws int64, over Row) int64 {
	e.t.Helper()
	sec := platform.Token(18)
	r := Row{"workspace_id": ws, "code": "X-1", "patient": "Secret Patient", "hospital": "Test Hospital", "place": 106, "grp": "AB-", "component": "red", "bags": 1, "reserve": 0, "needed_at": platform.Now() + 86400, "urgency": "urgent", "contact_name": "Family Member", "contact_phone": "01798000001", "status": "open", "source": "team", "token": platform.Token(8), "secret": e.a.Seal(sec), "secret_hash": platform.Hash(sec), "auto": 1, "verified_at": platform.Now(), "created_at": platform.Now()}
	for k, v := range over {
		r[k] = v
	}
	id, err := e.a.DB.Insert("requests", r)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func together(n int, fn func(i int)) {
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() { defer wg.Done(); <-gate; fn(i) }()
	}
	close(gate)
	wg.Wait()
}

func TestNeverTooManyAccept(t *testing.T) {
	e := start(t)
	db := e.a.DB
	id := e.need(e.ws, Row{"bags": 2, "reserve": 1})
	asks := []int64{}
	for i := range 20 {
		d := e.donor(e.ws, "AB-", 106, 100+i)
		k, err := db.Insert("asks", Row{"workspace_id": e.ws, "request_id": id, "donor_id": d, "wave": 1, "status": "asked", "token": platform.Token(12), "asked_at": platform.Now()})
		if err != nil {
			t.Fatal(err)
		}
		asks = append(asks, k)
	}
	together(20, func(i int) { _ = e.s.answer(asks[i], "accept", 0, "", "link") })
	if n := db.Int("SELECT COUNT(*) FROM asks WHERE request_id=? AND status='accepted'", id); n != 3 {
		t.Fatalf("%d accepted, want 3", n)
	}
	// one withdraws, and only one can take the place
	k := e.one("SELECT id FROM asks WHERE request_id=? AND status='accepted' LIMIT 1", id).I("id")
	if err := e.s.answer(k, "no", 0, "", "link"); err != nil {
		t.Fatal(err)
	}
	together(20, func(i int) {
		if asks[i] != k {
			_ = e.s.answer(asks[i], "accept", 0, "", "link")
		}
	})
	if n := db.Int("SELECT COUNT(*) FROM asks WHERE request_id=? AND status='accepted'", id); n != 3 {
		t.Fatalf("%d accepted after a withdrawal, want 3", n)
	}
	// the same donation confirmed by many people at once counts once
	k = e.one("SELECT id FROM asks WHERE request_id=? AND status='accepted' LIMIT 1", id).I("id")
	together(8, func(int) { _ = e.s.donate(k, today(), 1, "viewer") })
	if n := db.Int("SELECT COUNT(*) FROM donations WHERE request_id=?", id); n != 1 {
		t.Fatalf("%d donations, want 1", n)
	}
	// the last bag closes the request and frees the donor in reserve
	k = e.one("SELECT id FROM asks WHERE request_id=? AND status='accepted' LIMIT 1", id).I("id")
	if err := e.s.donate(k, today(), 1, "viewer"); err != nil {
		t.Fatal(err)
	}
	r := e.one("SELECT * FROM requests WHERE id=?", id)
	if r.S("status") != "fulfilled" || db.Int("SELECT COUNT(*) FROM asks WHERE request_id=? AND status IN('accepted','asked')", id) != 0 {
		t.Errorf("after the last bag: %s", r.S("status"))
	}
	d := e.one("SELECT d.* FROM donors d JOIN asks a ON a.donor_id=d.id WHERE a.id=?", k)
	if v := rulesOf(e.s.org(e.ws)).check(d, nil, today()); v.OK || v.From <= today() {
		t.Error("a donor who has just given can be asked again")
	}
}

func TestOneDonorHelpsOnePatient(t *testing.T) {
	e := start(t)
	d := e.donor(e.ws, "AB-", 106, 1)
	asks := []int64{}
	for range 6 {
		id := e.need(e.ws, nil)
		k, _ := e.a.DB.Insert("asks", Row{"workspace_id": e.ws, "request_id": id, "donor_id": d, "wave": 1, "status": "asked", "token": platform.Token(12), "asked_at": platform.Now()})
		asks = append(asks, k)
	}
	together(6, func(i int) { _ = e.s.answer(asks[i], "accept", 0, "", "link") })
	if n := e.a.DB.Int("SELECT COUNT(*) FROM asks WHERE donor_id=? AND status='accepted'", d); n != 1 {
		t.Errorf("promised to %d patients", n)
	}
}

func TestWaves(t *testing.T) {
	e := start(t)
	db := e.a.DB
	db.Exec("UPDATE donors SET status='blocked'")
	for i := range 30 {
		e.donor(e.ws, "AB-", 106, 200+i)
	}
	id := e.need(e.ws, Row{"bags": 1, "reserve": 0})
	together(6, func(int) { _, _ = e.s.wave(id, 0, false) })
	if n := db.Int("SELECT COUNT(*) FROM asks WHERE request_id=?", id); n != 4 {
		t.Fatalf("six clicks at once asked %d donors, want one wave of 4", n)
	}
	if db.Int("SELECT COUNT(*) FROM messages WHERE request_id=?", id) != 4 {
		t.Error("each asked donor gets one message")
	}
	db.Exec("UPDATE requests SET wave_at=1 WHERE id=?", id)
	db.Exec("UPDATE org SET quiet_from=0,quiet_to=0")
	e.s.tick(platform.Now())
	if n := db.Int("SELECT COUNT(*) FROM asks WHERE request_id=?", id); n != 8 {
		t.Fatalf("after the second wave %d were asked, want 8", n)
	}
	if n := db.Int("SELECT COUNT(DISTINCT donor_id) FROM asks WHERE request_id=?", id); n != 8 {
		t.Error("somebody was asked twice")
	}
	k := e.one("SELECT id FROM asks WHERE request_id=? LIMIT 1", id).I("id")
	if err := e.s.answer(k, "accept", 0, "", "link"); err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE requests SET wave_at=1 WHERE id=?", id)
	e.s.tick(platform.Now())
	if n := db.Int("SELECT COUNT(*) FROM asks WHERE request_id=?", id); n != 8 {
		t.Error("asking goes on although enough donors have accepted")
	}
	db.Exec("UPDATE requests SET needed_at=? WHERE id=?", platform.Now()-13*3600, id)
	e.s.tick(platform.Now())
	if st := e.one("SELECT status FROM requests WHERE id=?", id).S("status"); st == "open" {
		t.Error("the request stays open after its time")
	}
}

func TestCampSlots(t *testing.T) {
	e := start(t)
	c := e.one("SELECT * FROM camps WHERE day>? LIMIT 1", today())
	slot := fmt.Sprint(c.I("start") + 2*c.I("slot_min"))
	e.a.DB.Exec("DELETE FROM camp_regs WHERE camp_id=?", c.I("id"))
	together(12, func(i int) {
		r := httptest.NewRequest("POST", "http://127.0.0.1/camp/"+c.S("token"), strings.NewReader(url.Values{"name": {"Visitor"}, "phone": {fmt.Sprintf("01797%06d", i)}, "slot": {slot}}.Encode()))
		r.Header.Set("Origin", "http://127.0.0.1")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:9", i+1)
		e.h.ServeHTTP(httptest.NewRecorder(), r)
	})
	if n := e.a.DB.Int("SELECT COUNT(*) FROM camp_regs WHERE camp_id=?", c.I("id")); n != c.I("per_slot") {
		t.Errorf("%d people in a slot for %d", n, c.I("per_slot"))
	}
}

var phoneLike = regexp.MustCompile(`01[79]\d{2}-?\d{6}`)

func TestNumbersStayPrivate(t *testing.T) {
	e := start(t)
	db := e.a.DB
	donorPhones := map[string]bool{}
	rs, _ := db.All("SELECT phone FROM donors")
	for _, r := range rs {
		donorPhones[r.S("phone")] = true
	}
	leak := func(where, body string) {
		t.Helper()
		for _, p := range phoneLike.FindAllString(body, -1) {
			if donorPhones[strings.ReplaceAll(p, "-", "")] {
				t.Errorf("%s shows the number of a donor: %s", where, p)
			}
		}
	}
	db.Exec("DELETE FROM reveals") // nobody has opened anything
	open := e.one("SELECT r.* FROM requests r JOIN asks a ON a.request_id=r.id AND a.status='accepted' WHERE r.status='open' AND r.hospital_id=(SELECT hospital_id FROM placed WHERE hospital_id>0 LIMIT 1) LIMIT 1")
	paths := []string{"/app", "/app/requests", fmt.Sprintf("/app/requests/%d", open.I("id")), "/app/calls", "/app/donors", "/app/messages", "/app/reports", "/app/reports/requests.csv", "/app/reports/donors.csv", "/app/stock", "/app/camps", "/app/safety"}
	for _, u := range []string{"owner", "manager", "editor", "viewer"} {
		for _, p := range paths {
			w := e.do(u, "GET", p, nil)
			if w.Code != 200 && w.Code != 403 && w.Code != 404 {
				t.Errorf("%s %s: %d", u, p, w.Code)
			}
			leak(u+" "+p, w.Body.String())
		}
	}
	ds, _ := db.All("SELECT id FROM donors WHERE workspace_id=? LIMIT 8", e.ws)
	for _, d := range ds {
		leak("donor page", e.get("manager", fmt.Sprintf("/app/donors/%d", d.I("id")), 200))
	}
	pub := []string{"/", "/find", "/g/shurjo", "/r/" + open.S("token"), "/n/" + e.a.Open(open.S("secret"))}
	for _, p := range pub {
		b := e.get("", p, 200)
		leak(p, b)
		if !strings.HasPrefix(p, "/n/") && (strings.Contains(b, open.S("patient")) || strings.Contains(b, open.S("contact_phone")) || strings.Contains(b, showPhone(open.S("contact_phone")))) {
			t.Errorf("%s shows the patient or the contact", p)
		}
	}

	// the hospital opens the number of the donor who accepted, and only that one
	yes := e.one("SELECT a.id,a.donor_id,d.phone FROM asks a JOIN donors d ON d.id=a.donor_id WHERE a.request_id=? AND a.status='accepted'", open.I("id"))
	wait := e.one("SELECT a.id,d.phone FROM asks a JOIN donors d ON d.id=a.donor_id WHERE a.request_id=? AND a.status='asked' AND d.contact_by<>'message' LIMIT 1", open.I("id"))
	e.post("viewer", fmt.Sprintf("/app/asks/%d/open", wait.I("id")), nil)
	if db.Int("SELECT COUNT(*) FROM reveals") != 0 {
		t.Error("a hospital opened the number of a donor who has not answered")
	}
	e.post("viewer", fmt.Sprintf("/app/asks/%d/open", yes.I("id")), nil)
	b := e.get("viewer", fmt.Sprintf("/app/requests/%d", open.I("id")), 200)
	if !strings.Contains(b, showPhone(yes.S("phone"))) || strings.Contains(b, showPhone(wait.S("phone"))) {
		t.Error("the hospital sees the wrong numbers")
	}
	leak("coordinator after somebody else opened a number", e.get("manager", fmt.Sprintf("/app/requests/%d", open.I("id")), 200))
	if db.Int("SELECT COUNT(*) FROM reveals WHERE ask_id=? AND who<>''", yes.I("id")) != 1 {
		t.Error("the opening was not recorded")
	}
	// donors who only want messages are not called
	db.Exec("UPDATE donors SET contact_by='message' WHERE id=(SELECT donor_id FROM asks WHERE id=?)", wait.I("id"))
	e.post("editor", fmt.Sprintf("/app/asks/%d/open", wait.I("id")), nil)
	if db.Int("SELECT COUNT(*) FROM reveals WHERE ask_id=?", wait.I("id")) != 0 {
		t.Error("a volunteer opened the number of a donor who wants messages only")
	}
	// a private link opens the donor page with the number, so volunteers cannot make one
	if w := e.do("editor", "POST", fmt.Sprintf("/app/donors/%d", yes.I("donor_id")), url.Values{"do": {"link"}}); w.Code != 403 && w.Code != 404 {
		t.Errorf("a volunteer made a private link: %d", w.Code)
	}
	e.post("manager", fmt.Sprintf("/app/donors/%d", yes.I("donor_id")), url.Values{"do": {"link"}})
	if strings.Contains(e.get("owner", "/app/messages", 200), "/d/") {
		t.Error("another person can read a private link")
	}
}

func TestRolesAndAreas(t *testing.T) {
	e := start(t)
	db := e.a.DB
	ws2, donor2, req2 := e.other()
	in := e.one("SELECT r.* FROM requests r WHERE r.workspace_id=? AND r.status='open' AND r.place=106", e.ws)
	out := e.one("SELECT r.* FROM requests r WHERE r.workspace_id=? AND r.status='open' AND r.place/100=18", e.ws)
	outDonor := e.one("SELECT * FROM donors WHERE workspace_id=? AND place/100=18", e.ws)
	page := func(id int64) string { return fmt.Sprintf("/app/requests/%d", id) }

	for _, u := range []string{"owner", "manager", "editor", "viewer"} { // another group does not exist
		e.get(u, page(req2), 404)
		if u != "viewer" {
			e.get(u, fmt.Sprintf("/app/donors/%d", donor2), 404)
		}
	}
	e.get("editor", page(in.I("id")), 200)
	e.get("editor", page(out.I("id")), 404)
	e.get("editor", fmt.Sprintf("/app/donors/%d", outDonor.I("id")), 404)
	if strings.Contains(e.get("editor", "/app/donors?q="+outDonor.S("code"), 200), outDonor.S("name")) {
		t.Error("the donor list goes beyond the area")
	}
	if b := e.get("editor", "/app/reports/requests.csv", 200); strings.Contains(b, "Chattogram") || !strings.Contains(b, "Dhaka") {
		t.Error("the file goes beyond the area")
	}
	if w := e.do("editor", "POST", page(out.I("id"))+"/close", url.Values{"as": {"cancelled"}}); w.Code != 404 {
		t.Errorf("a volunteer closed a request of another area: %d", w.Code)
	}

	mine := e.one("SELECT hospital_id FROM placed WHERE hospital_id>0").I("hospital_id")
	e.get("viewer", page(in.I("id")), 200)
	foreign := e.one("SELECT id FROM requests WHERE workspace_id=? AND status='open' AND hospital_id<>?", e.ws, mine).I("id")
	e.get("viewer", page(foreign), 404)
	for _, p := range []string{"/app/donors", "/app/calls", "/app/messages", "/app/teams", "/app/safety", "/app/rules", "/app/roster"} {
		if w := e.do("viewer", "GET", p, nil); w.Code != 403 {
			t.Errorf("hospital %s: %d", p, w.Code)
		}
	}
	for _, p := range []string{"/app/teams", "/app/safety", "/app/rules"} {
		if w := e.do("editor", "GET", p, nil); w.Code != 403 {
			t.Errorf("volunteer %s: %d", p, w.Code)
		}
	}
	before := db.Int("SELECT SUM(units) FROM stock WHERE hospital_id<>?", mine)
	e.do("viewer", "POST", "/app/stock", url.Values{"hospital": {fmt.Sprint(mine + 1)}, "red_O+": {"77"}, "units_red_O+": {"77"}})
	if db.Int("SELECT SUM(units) FROM stock WHERE hospital_id<>?", mine) != before {
		t.Error("a hospital changed the stock of another one")
	}
	if strings.Contains(e.get("viewer", "/app/reports/requests.csv", 200), "Chattogram") {
		t.Error("the file of the hospital holds foreign requests")
	}

	// keys of the API
	uid := db.Int("SELECT id FROM users WHERE email='manager@demo.test'")
	for k, ws := range map[string]int64{"one": e.ws, "two": ws2} {
		_, _ = db.Insert("api_keys", Row{"workspace_id": ws, "name": k, "prefix": k, "hash": platform.Hash(k), "role": "viewer", "created_by": uid, "created_at": platform.Now()})
	}
	call := func(key, method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if c, _ := call("nothing", "GET", "/api/v1/requests", ""); c != 401 {
		t.Error("wrong key", c)
	}
	if c, _ := call("two", "GET", "/api/v1/requests", ""); c != 401 {
		t.Error("a key for a group its maker does not belong to", c)
	}
	c, b := call("one", "GET", "/api/v1/requests", "")
	if c != 200 || strings.Contains(b, "Secret Patient") || phoneLike.MatchString(b) || strings.Contains(b, in.S("patient")) || !json.Valid([]byte(b)) {
		t.Error("the API", c, platform.Trunc(300, b))
	}
	if c, _ := call("one", "GET", fmt.Sprintf("/api/v1/requests/%d", req2), ""); c != 404 {
		t.Error("the API opens another group", c)
	}
	if c, _ := call("one", "GET", "/api/v1/donors", ""); c != 403 {
		t.Error("a read-only key lists donors", c)
	}
	if c, _ := call("one", "POST", "/api/v1/requests", "{}"); c != 403 {
		t.Error("a read-only key writes", c)
	}
	db.Exec("UPDATE api_keys SET role='editor'")
	c, b = call("one", "GET", "/api/v1/donors", "")
	if c != 200 || phoneLike.MatchString(b) || strings.Contains(b, outDonor.S("name")) {
		t.Error("the API shows who a donor is", c)
	}
	body := fmt.Sprintf(`{"patient":"Karim Ali","group":"B+","component":"red","bags":2,"hospital_id":%d,"needed_at":"%s","urgency":"urgent","contact_name":"Ali","contact_phone":"01700000955"}`, mine, time.Now().Add(9*time.Hour).Format(time.RFC3339))
	if c, b = call("one", "POST", "/api/v1/requests", body); c != 201 || !strings.Contains(b, `"status":"new"`) {
		t.Error("a request through the API", c, b)
	}
	if c, b = call("one", "PUT", fmt.Sprintf("/api/v1/stock/%d", mine), `{"units":{"red":{"O+":12}}}`); c != 200 {
		t.Error("stock through the API", c, b)
	}
	db.Exec("UPDATE members SET role='editor' WHERE user_id=?", uid)
	if c, _ := call("one", "GET", "/api/v1/requests", ""); c != 401 {
		t.Error("the key outlives the role of its maker", c)
	}
}

func TestWholeWay(t *testing.T) {
	e := start(t)
	db := e.a.DB
	db.Exec("UPDATE donors SET status='blocked'")
	h := e.one("SELECT hospital_id FROM placed WHERE hospital_id>0").I("hospital_id")
	d := e.donor(e.ws, "AB-", 106, 1)
	ask := url.Values{"patient": {"Amina Begum"}, "grp": {"AB-"}, "component": {"red"}, "bags": {"1"}, "hospital_id": {fmt.Sprint(h)}, "needed_at": {at(platform.Now() + 9*3600).Format("2006-01-02T15:04")}, "urgency": {"urgent"}, "contact_name": {"Kamal"}, "contact_phone": {"01700-000977"}}
	if m := e.post("", "/g/shurjo/request", ask); db.Int("SELECT COUNT(*) FROM requests WHERE patient='Amina Begum'") != 0 {
		t.Fatal("accepted without consent", m)
	}
	ask.Set("consent", "1")
	w := e.do("", "POST", "/g/shurjo/request", ask)
	family := w.Header().Get("Location")
	r := e.one("SELECT * FROM requests WHERE patient='Amina Begum'")
	if r.S("status") != "new" || !strings.HasPrefix(family, "/n/") {
		t.Fatal(r.S("status"), family)
	}
	if b := e.get("", "/r/"+r.S("token"), 404); strings.Contains(b, "AB-") {
		t.Error("an unchecked request is public")
	}
	e.do("viewer", "POST", fmt.Sprintf("/app/requests/%d/verify", r.I("id")), url.Values{"how": {"Myself"}})
	if e.one("SELECT status FROM requests WHERE id=?", r.I("id")).S("status") != "new" {
		t.Fatal("a hospital login checked a request")
	}
	e.post("editor", fmt.Sprintf("/app/requests/%d/verify", r.I("id")), url.Values{"how": {"Called the ward"}})
	k := e.one("SELECT * FROM asks WHERE request_id=?", r.I("id"))
	if k.I("donor_id") != d {
		t.Fatal("the wrong donor was asked")
	}
	b := e.get("", "/a/"+k.S("token"), 200)
	if strings.Contains(b, "01700-000977") || strings.Contains(b, "Amina") {
		t.Error("the donor sees the contact before accepting")
	}
	if !strings.Contains(e.get("", family, 200), "Nobody has accepted yet") {
		t.Error("page of the family")
	}
	e.post("", "/a/"+k.S("token"), url.Values{"do": {"accept"}})
	if b = e.get("", "/a/"+k.S("token"), 200); !strings.Contains(b, "01700-000977") || !strings.Contains(b, "Amina") {
		t.Error("the donor does not see the contact after accepting")
	}
	if b = e.get("", family, 200); strings.Contains(b, "01799-000001") || !strings.Contains(b, "Test P.") {
		t.Error("the family sees the number before opening it, or no name")
	}
	e.post("", family, url.Values{"do": {"show"}, "ask": {k.S("id")}})
	if b = e.get("", family, 200); !strings.Contains(b, "01799-000001") {
		t.Error("the family cannot open the number")
	}
	if db.Int("SELECT COUNT(*) FROM reveals WHERE donor_id=? AND who='family'", d) != 1 {
		t.Error("the opening by the family is not recorded")
	}
	e.post("viewer", fmt.Sprintf("/app/asks/%d/gave", k.I("id")), url.Values{"day": {today()}})
	g := e.one("SELECT * FROM donations WHERE ask_id=?", k.I("id"))
	if e.one("SELECT status FROM requests WHERE id=?", r.I("id")).S("status") != "fulfilled" {
		t.Error("the request is not fulfilled")
	}
	if b = e.get("", "/card/"+g.S("card"), 200); !strings.Contains(b, "Test P.") || strings.Contains(b, "Amina") || strings.Contains(b, "A. B.") || strings.Contains(b, "01799") {
		t.Error("the card tells too much or nothing")
	}
	// the donor takes everything along and leaves
	dl := "/d/" + e.a.Open(e.one("SELECT token FROM donors WHERE id=?", d).S("token"))
	if b = e.get("", dl+"/export.json", 200); !json.Valid([]byte(b)) || !strings.Contains(b, "01799000001") || strings.Contains(b, "Amina") {
		t.Error("export", platform.Trunc(300, b))
	}
	e.post("", dl, url.Values{"do": {"erase"}})
	if db.Int("SELECT COUNT(*) FROM donors WHERE id=?", d) != 1 {
		t.Error("erased without the tick")
	}
	e.post("", dl, url.Values{"do": {"erase"}, "sure": {"1"}})
	if db.Int("SELECT COUNT(*) FROM donors WHERE id=?", d)+db.Int("SELECT COUNT(*) FROM reveals WHERE donor_id=?", d)+db.Int("SELECT COUNT(*) FROM messages WHERE donor_id=?", d) != 0 {
		t.Error("something about the donor is left")
	}
	e.get("", dl, 404)
	e.get("editor", fmt.Sprintf("/app/requests/%d", r.I("id")), 200)
}

func TestEveryPageInEveryState(t *testing.T) {
	e := start(t)
	db := e.a.DB
	broken := regexp.MustCompile(`%!|<no value>|ZgotmplZ|&lt;nil&gt;|map\[|(viewBox|width|height|value|href|x|y)="[০-৯]`)
	see := func(user, path string) {
		t.Helper()
		for _, l := range []string{"en", "bn"} {
			sep := "?"
			if strings.Contains(path, "?") {
				sep = "&"
			}
			if b := e.get(user, path+sep+"lang="+l, 200); broken.MatchString(b) {
				t.Errorf("%s %s: %s", user, path, broken.FindString(b))
			}
		}
	}
	id := e.one("SELECT * FROM requests WHERE status='open' AND hospital_id=(SELECT hospital_id FROM placed WHERE hospital_id>0) AND place=106 LIMIT 1")
	donor := "/d/" + e.a.Open(e.one("SELECT token FROM donors WHERE id=(SELECT donor_id FROM asks WHERE status='gave' LIMIT 1)").S("token"))
	for _, st := range []string{"new", "open", "fulfilled", "cancelled", "expired", "rejected"} {
		db.Exec("UPDATE requests SET status=?,closed_at=CASE WHEN ? IN('new','open') THEN 0 ELSE ? END WHERE id=?", st, st, platform.Now(), id.I("id"))
		for _, u := range []string{"owner", "editor", "viewer"} {
			see(u, fmt.Sprintf("/app/requests/%d", id.I("id")))
		}
		see("", "/n/"+e.a.Open(id.S("secret")))
		if st != "new" && st != "rejected" {
			see("", "/r/"+id.S("token"))
		}
		ks, _ := db.All("SELECT token FROM asks WHERE request_id=? GROUP BY status", id.I("id"))
		for _, k := range ks {
			see("", "/a/"+k.S("token"))
		}
	}
	db.Exec("UPDATE requests SET status='open',closed_at=0 WHERE id=?", id.I("id"))
	k := e.one("SELECT * FROM asks WHERE request_id=? AND status='asked' LIMIT 1", id.I("id"))
	for _, st := range []string{"asked", "later", "declined", "accepted", "gave", "noshow", "released"} {
		db.Exec("UPDATE asks SET status=?,later_until=? WHERE id=?", st, platform.Now()+3600, k.I("id"))
		see("", "/a/"+k.S("token"))
		see("manager", fmt.Sprintf("/app/requests/%d", id.I("id")))
	}
	regs, _ := db.All("SELECT token FROM camp_regs GROUP BY status")
	for _, r := range regs {
		see("", "/pass/"+r.S("token"))
	}
	for _, st := range []string{"open", "closed"} {
		db.Exec("UPDATE camps SET status=?", st)
		cs, _ := db.All("SELECT id,token FROM camps")
		for _, c := range cs {
			see("", "/camp/"+c.S("token"))
			see("manager", fmt.Sprintf("/app/camps/%d", c.I("id")))
			see("editor", fmt.Sprintf("/app/camps/%d", c.I("id")))
		}
	}
	see("", donor)
	did := e.one("SELECT donor_id FROM asks WHERE status='gave' LIMIT 1").I("donor_id")
	for _, q := range []string{"pause_until='always'", "pause_until='2099-01-01'", "weight_ok=0,pause_until=''", "birth=''", "status='unreachable'", "status='blocked'"} {
		db.Exec("UPDATE donors SET "+q+" WHERE id=?", did)
		see("", donor)
		see("manager", fmt.Sprintf("/app/donors/%d", did))
	}
	for _, p := range []string{"/", "/find", "/find?grp=O-&district=1", "/g/shurjo", "/g/shurjo/donor", "/g/shurjo/request", "/compatibility", "/donor", "/report?g=shurjo", "/report/thanks", "/features", "/pricing", "/faq", "/about", "/privacy", "/terms", "/contact", "/blog", "/docs", "/status", "/register", "/login", "/forgot"} {
		see("", p)
	}
	for _, p := range []string{"/app", "/app/requests", "/app/requests/new", "/app/calls", "/app/donors", "/app/donors/new", "/app/stock", "/app/camps", "/app/messages", "/app/roster", "/app/reports?days=365", "/app/hospitals", "/app/deferral_reasons", "/app/teams", "/app/safety", "/app/rules", "/app/team", "/app/billing", "/app/api-keys", "/app/activity", "/app/settings", "/app/tickets", "/app/notifications"} {
		see("owner", p)
	}
	// a group without any data
	uid := db.Int("SELECT id FROM users WHERE email='owner@demo.test'")
	for _, q := range []string{"asks", "donations", "messages", "calls", "reveals", "requests", "donors", "shifts", "placed", "teams", "camp_regs", "camps", "stock", "stock_log", "appeals", "abuse", "blocks", "hospitals"} {
		if _, err := db.Exec("DELETE FROM " + q); err != nil {
			t.Fatal(q, err)
		}
	}
	_ = uid
	for _, p := range []string{"/app", "/app/requests", "/app/requests/new", "/app/calls", "/app/donors", "/app/stock", "/app/camps", "/app/messages", "/app/roster", "/app/reports", "/app/teams", "/app/safety"} {
		see("owner", p)
		if p == "/app" || p == "/app/stock" || p == "/app/requests" {
			see("viewer", p)
		}
	}
	see("", "/")
	see("", "/find")
	see("", "/g/shurjo")
}

func TestLanguageOfAPerson(t *testing.T) {
	e := start(t)
	if m := e.do("owner", "POST", "/lang", url.Values{"l": {"bn"}, "back": {"//evil.example.com"}}); m.Header().Get("Location") != "/" {
		t.Error("the way back leads outside:", m.Header().Get("Location"))
	}
	if b := e.get("owner", "/app", 200); !strings.Contains(b, "চলমান অনুরোধ") || !strings.Contains(b, `lang="bn"`) {
		t.Error("the choice of a person was not kept")
	}
	if b := e.get("manager", "/app", 200); strings.Contains(b, "চলমান অনুরোধ") {
		t.Error("the choice of one person changed the page of another")
	}
	if platform.T("bn", "%s donors asked", 12) != "১২ জন রক্তদাতাকে বলা হয়েছে" || platform.T("en", "%s bags", 1) != "1 bag" || platform.T("en", "%s bags", 21) != "21 bags" {
		t.Error("numbers in a sentence")
	}
}
