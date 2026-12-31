package platform

import (
	"regexp"
	"strings"
	"time"
)

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// SeedDemo fills an empty database with demo accounts and sample records.
func (a *App) SeedDemo(domain func(a *App, ws, owner int64) error) error {
	if a.DB.Int("SELECT COUNT(*) FROM users WHERE email='owner@demo.test'") > 0 {
		return nil
	}
	const pass = "demo-pass-2026"
	ids := map[string]int64{}
	for _, u := range [][3]string{{"Admin Demo", "admin", "admin"}, {"Support Demo", "support", "support"}, {"Nusrat Jahan", "owner", "user"}, {"Mahin Chowdhury", "manager", "user"}, {"Sadia Karim", "editor", "user"}, {"Rafiq Hasan", "viewer", "user"}} {
		id, err := a.CreateUser(u[0], u[1]+"@demo.test", pass, u[2])
		if err != nil {
			return err
		}
		ids[u[1]] = id
	}
	starter := a.Starter
	a.Starter = nil // the demo workspace brings its own records
	ws, err := a.CreateWorkspace("Shurjo Donor Network", ids["owner"])
	a.Starter = starter
	if err != nil {
		return err
	}
	for _, r := range Roles[:3] {
		if err := a.AddMember(ws, ids[r], r); err != nil {
			return err
		}
	}
	p := a.Brand.Plans[1]
	inv, _ := a.DB.Insert("invoices", Row{"workspace_id": ws, "plan": p.Key, "amount": p.Price, "reference": "DEMO-TRANSFER-1", "created_at": Now() - 86400})
	if err := a.MarkPaid(inv, ""); err != nil {
		return err
	}
	_, _ = a.DB.Insert("invoices", Row{"workspace_id": ws, "plan": a.Brand.Plans[len(a.Brand.Plans)-1].Key, "amount": a.Brand.Plans[len(a.Brand.Plans)-1].Price, "created_at": Now() - 3600})
	t, _ := a.DB.Insert("tickets", Row{"workspace_id": ws, "user_id": ids["editor"], "subject": "Two more volunteers for our team", "priority": "normal", "status": "answered", "created_at": Now() - 9000, "updated_at": Now() - 4000})
	_, _ = a.DB.Insert("ticket_messages", Row{"ticket_id": t, "user_id": ids["editor"], "body": "Two students join the Mirpur team next week. How do they get a login?", "created_at": Now() - 9000})
	_, _ = a.DB.Insert("ticket_messages", Row{"ticket_id": t, "user_id": ids["support"], "staff": 1, "body": "A coordinator can invite them under Team. Then choose their volunteer team under Teams, so that they see the requests of their area.", "created_at": Now() - 4000})
	_, _ = a.DB.Insert("contacts", Row{"name": "Sample Visitor", "email": "visitor@demo.test", "subject": "Self-hosting question", "body": "Does the server need an external database?", "created_at": Now() - 7200})
	_, _ = a.DB.Insert("audit", Row{"workspace_id": ws, "user_id": ids["owner"], "action": "demo.seed", "detail": "Sample data loaded", "created_at": time.Now().Unix()})
	if err := domain(a, ws, ids["owner"]); err != nil {
		return err
	}
	if p := a.Brand.Post; p.Title != "" && a.DB.Int("SELECT COUNT(*) FROM posts") == 0 {
		if _, err := a.DB.Insert("posts", Row{"slug": strings.Trim(notSlug.ReplaceAllString(strings.ToLower(p.Title), "-"), "-"), "title": p.Title, "summary": p.Summary, "body": p.Body, "published": 1, "created_at": Now() - 5*86400}); err != nil {
			return err
		}
	}
	for _, r := range []string{"admin", "support"} {
		if _, err := a.CreateWorkspace(strings.ToUpper(r[:1])+r[1:]+" workspace", ids[r]); err != nil {
			return err
		}
	}
	return nil
}
