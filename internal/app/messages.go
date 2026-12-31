package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

// channelOf decides how a message reaches a donor: the wished way when it is connected, and by hand otherwise.
func channelOf(o, d Row) string {
	sms, mail := o.S("sms_url") != "", d.S("email") != ""
	switch {
	case d.S("contact_by") == "email" && mail:
		return "email"
	case d.S("contact_by") == "whatsapp":
		return "copy"
	case sms:
		return "sms"
	case mail:
		return "email"
	}
	return "copy"
}

// send puts a message in the outbox inside the caller's transaction.
func (s *service) send(t tx, o, d Row, req, ask int64, kind, body string, by int64) error {
	ch, st := channelOf(o, d), "queued"
	if ch == "copy" {
		st = "copy"
	}
	_, err := t.insert("messages", Row{"workspace_id": o.I("workspace_id"), "donor_id": d.I("id"), "request_id": req, "ask_id": ask, "kind": kind, "channel": ch, "body": body, "status": st, "by_user": by, "created_at": platform.Now()})
	return err
}

// deliver sends what is waiting. Each message is claimed first, so it goes out once.
func (s *service) deliver(bg context.Context) {
	rs, _ := s.a.DB.All("SELECT m.*,d.phone,d.email,d.lang FROM messages m LEFT JOIN donors d ON d.id=m.donor_id WHERE m.status='queued' AND m.next_at<=? ORDER BY m.id LIMIT 20", platform.Now())
	for _, m := range rs {
		if n, err := s.a.DB.Changed("UPDATE messages SET status='sending' WHERE id=? AND status='queued'", m.I("id")); err != nil || n == 0 {
			continue
		}
		var err error
		if m.S("phone") == "" {
			err = errors.New("the donor was erased")
			m["tries"] = int64(9)
		} else if m.S("channel") == "email" {
			s.a.MailPrivate(m.S("email"), platform.T(m.S("lang"), subjects[m.S("kind")]), m.S("body"))
		} else {
			err = s.sms(bg, s.org(m.I("workspace_id")), m.S("phone"), m.S("body"), m.S("id"))
		}
		body := m.S("body")
		if m.S("kind") == "link" {
			body = "" // a private link is not kept in the log
		}
		switch {
		case err == nil:
			_, _ = s.a.DB.Run("UPDATE messages SET status='sent',error='',body=?,tries=tries+1,done_at=? WHERE id=?", body, platform.Now(), m.I("id"))
		case m.I("tries") >= 2:
			_, _ = s.a.DB.Run("UPDATE messages SET status='failed',error=?,body=?,tries=tries+1,done_at=? WHERE id=?", platform.Trunc(200, err.Error()), body, platform.Now(), m.I("id"))
		default:
			_, _ = s.a.DB.Run("UPDATE messages SET status='queued',error=?,tries=tries+1,next_at=? WHERE id=?", platform.Trunc(200, err.Error()), platform.Now()+30*(m.I("tries")+1), m.I("id"))
		}
		s.publish(m.I("workspace_id"), "messages")
	}
}

var subjects = map[string]string{"ask": "Blood is needed near you", "link": "Your donor page", "thanks": "Thank you for your donation", "again": "You can give blood again", "enough": "You are no longer needed today", "camp": "Your place at the blood camp", "donor_yes": "A donor has accepted"}

// public addresses only, unless the installation allows private ones
func (s *service) client() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, addr string, _ syscall.RawConn) error {
		h, _, err := net.SplitHostPort(addr)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(h)
		if err != nil {
			return err
		}
		if ip = ip.Unmap(); !s.allow && (!ip.IsGlobalUnicast() || ip.IsPrivate()) {
			return errors.New("private network addresses are not allowed")
		}
		return nil
	}}
	return &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, Proxy: nil, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// smsRequest builds the call to the gateway of a group.
func smsRequest(o Row, key, to, text, ref string) (*http.Request, error) {
	to = "88" + to
	var body []byte
	kind := "application/json"
	if o.S("sms_format") == "form" {
		f := url.Values{o.S("sms_to"): {to}, o.S("sms_text"): {text}}
		if n := o.S("sms_field"); n != "" {
			f.Set(n, key)
		}
		body, kind = []byte(f.Encode()), "application/x-www-form-urlencoded"
	} else {
		j := map[string]string{o.S("sms_to"): to, o.S("sms_text"): text, "ref": ref}
		if n := o.S("sms_field"); n != "" {
			j[n] = key
		}
		body, _ = json.Marshal(j)
	}
	r, err := http.NewRequest("POST", o.S("sms_url"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", kind)
	if key != "" && o.S("sms_field") == "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	m := hmac.New(sha256.New, []byte(key))
	m.Write(body)
	r.Header.Set("X-Signature", hex.EncodeToString(m.Sum(nil)))
	return r, nil
}

func (s *service) sms(bg context.Context, o Row, to, text, ref string) error {
	if o.S("sms_url") == "" {
		return errors.New("no SMS gateway is connected")
	}
	r, err := smsRequest(o, s.a.Open(o.S("sms_key")), to, text, ref)
	if err != nil {
		return err
	}
	res, err := s.client().Do(r.WithContext(bg))
	if err != nil {
		return errors.New("the gateway did not answer: " + strings.ReplaceAll(err.Error(), o.S("sms_url"), "address"))
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("the gateway answered %d: %s", res.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (s *service) messageRoutes() {
	a := s.a
	see := func(x scope) string { // volunteers see messages about requests of their area
		if x.All {
			return "1=1"
		}
		return "(m.request_id IN(SELECT r.id FROM requests r WHERE " + x.requests() + "))"
	}
	a.Member("GET /app/messages", "editor", func(c *ctx) error {
		x, st := s.scope(c), c.F("status")
		if !in([]string{"copy", "queued", "sent", "failed"}, st) {
			st = "all"
		}
		rows, err := a.DB.All("SELECT m.*,d.name,r.code FROM messages m LEFT JOIN donors d ON d.id=m.donor_id LEFT JOIN requests r ON r.id=m.request_id WHERE m.workspace_id=? AND (?='all' OR m.status=?) AND "+see(x)+" ORDER BY m.id DESC LIMIT 150", x.ws, st, st)
		if err != nil {
			return err
		}
		for _, m := range rows {
			if m.S("kind") == "link" && m.I("by_user") != c.UID() {
				m["body"] = "" // the private link opens the donor page with the number
			}
		}
		return c.Render("messages", Row{"Title": "Messages", "Rows": rows, "Status": st, "SMS": s.org(x.ws).S("sms_url") != "", "Mail": a.Cfg.SMTPHost != "", "States": []string{"all", "copy", "queued", "sent", "failed"}})
	})
	a.Member("POST /app/messages/{id}", "editor", func(c *ctx) error {
		x := s.scope(c)
		m, _ := a.DB.One("SELECT m.* FROM messages m WHERE m.id=? AND m.workspace_id=? AND "+see(x), c.ID("id"), x.ws)
		if m == nil {
			return platform.ErrNotFound
		}
		if c.F("do") == "retry" {
			if _, err := a.DB.Run("UPDATE messages SET status='queued',tries=0,next_at=0 WHERE id=? AND status='failed' AND body<>''", m.I("id")); err != nil {
				return err
			}
		} else if _, err := a.DB.Run("UPDATE messages SET status='sent',done_at=?,by_user=? WHERE id=? AND status='copy'", platform.Now(), c.UID(), m.I("id")); err != nil {
			return err
		}
		s.publish(x.ws, "messages")
		if c.F("from") == "request" {
			return c.Go(fmt.Sprintf("/app/requests/%d", m.I("request_id")), "")
		}
		return c.Go("/app/messages", "Saved.")
	})
}
