package app

import (
	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

func (s *service) safetyRoutes() {
	a := s.a
	a.Public("GET /report/thanks", func(c *ctx) error { return c.Render("report", Row{"Title": "Thank you", "Done": true}) })
	a.Member("GET /app/safety", "manager", func(c *ctx) error {
		ws := c.WSID()
		rep, err := a.DB.All("SELECT b.*,r.code,r.status AS rstatus,d.code AS dcode FROM abuse b LEFT JOIN requests r ON r.id=b.request_id LEFT JOIN asks k ON k.id=b.ask_id LEFT JOIN donors d ON d.id=k.donor_id WHERE b.workspace_id=? ORDER BY b.status='new' DESC,b.id DESC LIMIT 60", ws)
		if err != nil {
			return err
		}
		bl, _ := a.DB.All("SELECT b.*,u.name FROM blocks b LEFT JOIN users u ON u.id=b.created_by WHERE b.workspace_id=? ORDER BY b.id DESC", ws)
		log, _ := a.DB.All("SELECT v.*,r.code,d.code AS dcode,d.name FROM reveals v LEFT JOIN requests r ON r.id=v.request_id LEFT JOIN donors d ON d.id=v.donor_id WHERE v.workspace_id=? ORDER BY v.created_at DESC LIMIT 100", ws)
		busy, _ := a.DB.All("SELECT who,COUNT(*) AS n FROM reveals WHERE workspace_id=? AND user_id>0 AND created_at>? GROUP BY user_id ORDER BY n DESC LIMIT 6", ws, platform.Now()-7*86400)
		return c.Render("safety", Row{"Title": "Protection", "Reports": rep, "Blocks": bl, "Log": log, "Busy": busy})
	})
	a.Member("POST /app/safety", "manager", func(c *ctx) error {
		ws := c.WSID()
		switch c.F("do") {
		case "handle":
			b, _ := a.DB.One("SELECT * FROM abuse WHERE id=? AND workspace_id=?", num(c.F("id")), ws)
			if b == nil {
				return platform.ErrNotFound
			}
			if c.F("result") == "" {
				return c.Oops("Write what you did.")
			}
			if c.F("stop") == "1" && b.I("request_id") > 0 {
				r, _ := a.DB.One("SELECT contact_phone FROM requests WHERE id=? AND workspace_id=?", b.I("request_id"), ws)
				if p := r.S("contact_phone"); p != "" {
					if err := s.block(c, p, "Report about a request"); err != nil {
						return err
					}
				}
				if err := s.close(b.I("request_id"), "cancelled", "closed after a report"); err != nil {
					return err
				}
			}
			if _, err := a.DB.Run("UPDATE abuse SET status='handled',result=?,handled_by=? WHERE id=?", platform.Trunc(300, c.F("result")), c.UID(), b.I("id")); err != nil {
				return err
			}
			c.Audit("safety.handle", b.S("kind"))
		case "block":
			p, ok := cleanPhone(c.F("phone"))
			if !ok || c.F("reason") == "" {
				return c.Oops("Enter a mobile number and a reason.")
			}
			if err := s.block(c, p, c.F("reason")); err != nil {
				return err
			}
			if _, err := a.DB.Run("UPDATE donors SET status='blocked' WHERE workspace_id=? AND phone=?", ws, p); err != nil {
				return err
			}
		case "unblock":
			if _, err := a.DB.Run("DELETE FROM blocks WHERE id=? AND workspace_id=?", num(c.F("id")), ws); err != nil {
				return err
			}
			c.Audit("safety.unblock", c.F("id"))
		default:
			return platform.ErrNotFound
		}
		s.publish(ws, "safety")
		return c.Go("/app/safety", "Saved.")
	})
}

func (s *service) block(c *ctx, phone, reason string) error {
	_, err := s.a.DB.Run("INSERT INTO blocks(workspace_id,hash,hint,reason,created_by,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING", c.WSID(), s.phoneHash(phone), "•••"+phone[8:], platform.Trunc(200, reason), c.UID(), platform.Now())
	if err == nil {
		c.Audit("safety.block", "•••"+phone[8:])
	}
	return err
}
