package platform

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Zone is the local time of the product. Bangladesh has no daylight saving time.
var Zone = time.FixedZone("Asia/Dhaka", 6*3600)

// Langs lists the languages of the interface.
var Langs = []string{"en", "bn"}

// Dict maps an English phrase to Bangla. The product fills it.
var Dict = map[string]string{}

// T translates a phrase and fills in values. Numbers get the digits of the language.
func T(lang, s string, args ...any) string {
	s = Phrase(s)
	if lang == "bn" {
		if v := Dict[s]; v != "" {
			s = v
		}
	}
	if len(args) == 0 {
		return s
	}
	out := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case int, int64, float64:
			out[i] = Digits(lang, Row{"n": v}.S("n"))
		case nil:
			out[i] = ""
		default:
			out[i] = v
		}
	}
	s = fmt.Sprintf(s, out...)
	if lang != "bn" {
		s = oneOf.ReplaceAllString(s, "$1$2")
	}
	return s
}

// oneOf finds "1 bags" and the like, to write "1 bag".
var oneOf = regexp.MustCompile(`(^|[^0-9.,:-])(1 (?:bag|donor|day|message|person|open request))s\b`)

// Phrase is the dictionary form of a text: single spaces, no space around it.
func Phrase(s string) string { return strings.Join(strings.Fields(s), " ") }

var bnDigits = strings.NewReplacer("0", "০", "1", "১", "2", "২", "3", "৩", "4", "৪", "5", "৫", "6", "৬", "7", "৭", "8", "৮", "9", "৯")

// Digits writes a number with the digits of the language.
func Digits(lang, s string) string {
	if lang == "bn" {
		return bnDigits.Replace(s)
	}
	return s
}

var (
	bnMonths = []string{"জানুয়ারি", "ফেব্রুয়ারি", "মার্চ", "এপ্রিল", "মে", "জুন", "জুলাই", "আগস্ট", "সেপ্টেম্বর", "অক্টোবর", "নভেম্বর", "ডিসেম্বর"}
	bnWeek   = []string{"রবি", "সোম", "মঙ্গল", "বুধ", "বৃহস্পতি", "শুক্র", "শনি"}
)

// Date writes a day.
func Date(lang string, t time.Time) string {
	if lang == "bn" {
		return Digits(lang, strconv.Itoa(t.Day())) + " " + bnMonths[t.Month()-1] + " " + Digits(lang, strconv.Itoa(t.Year()))
	}
	return t.Format("2 Jan 2006")
}

// Day writes a weekday with its date.
func Day(lang string, t time.Time) string {
	if lang == "bn" {
		return bnWeek[t.Weekday()] + ", " + Digits(lang, strconv.Itoa(t.Day())) + " " + bnMonths[t.Month()-1]
	}
	return t.Format("Mon 2 Jan")
}

// Clock writes a time of day.
func Clock(lang string, t time.Time) string {
	if lang == "bn" {
		h, part := t.Hour(), "রাত"
		switch {
		case h >= 4 && h < 6:
			part = "ভোর"
		case h >= 6 && h < 12:
			part = "সকাল"
		case h >= 12 && h < 15:
			part = "দুপুর"
		case h >= 15 && h < 18:
			part = "বিকাল"
		case h >= 18 && h < 20:
			part = "সন্ধ্যা"
		}
		return part + " " + Digits(lang, t.Format("3:04"))
	}
	return t.Format("3:04 pm")
}

// Ago formats a unix time relative to now in the language of the reader.
func Ago(lang string, n any) string {
	v := Row{"n": n}.I("n")
	if v == 0 {
		return T(lang, "never")
	}
	d := Now() - v
	past := d >= 0
	if !past {
		d = -d
	}
	pick := func(a, b string, n int64) string {
		if past {
			return T(lang, a, n)
		}
		return T(lang, b, n)
	}
	switch {
	case d < 60:
		return T(lang, "just now")
	case d < 3600:
		return pick("%s min ago", "in %s min", d/60)
	case d < 86400:
		return pick("%s h ago", "in %s h", d/3600)
	case d < 60*86400:
		return pick("%s days ago", "in %s days", d/86400)
	}
	return Date(lang, time.Unix(v, 0).In(Zone))
}

// Say translates for the person who made this request.
func (c *Ctx) Say(s string, args ...any) string { return T(c.Lang, s, args...) }

// Oops is an error message in the language of the reader.
func (c *Ctx) Oops(s string, args ...any) error { return UserError(c.Say(s, args...)) }

func (c *Ctx) pickLang() {
	c.Lang = "en"
	if strings.HasPrefix(strings.ToLower(c.R.Header.Get("Accept-Language")), "bn") {
		c.Lang = "bn"
	}
	if ck, err := c.R.Cookie("lang"); err == nil && (ck.Value == "en" || ck.Value == "bn") {
		c.Lang = ck.Value
	} else if l := c.User.S("lang"); l != "" {
		c.Lang = l
	}
	if l := c.R.URL.Query().Get("lang"); (l == "en" || l == "bn") && l != c.Lang {
		c.setLang(l)
	}
}

func (c *Ctx) setLang(l string) {
	c.Lang = l
	http.SetCookie(c.W, &http.Cookie{Name: "lang", Value: l, Path: "/", MaxAge: 365 * 86400, SameSite: http.SameSiteLaxMode, HttpOnly: true})
}

func (a *App) langRoute() {
	a.Public("POST /lang", func(c *Ctx) error {
		l := c.F("l")
		if l != "bn" {
			l = "en"
		}
		c.setLang(l)
		if c.User != nil {
			_, _ = a.DB.Run("UPDATE users SET lang=? WHERE id=?", l, c.UID())
		}
		back := c.F("back")
		if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.Contains(back, "\\") {
			back = "/"
		}
		return c.Go(back, "")
	})
}

var (
	letters  = regexp.MustCompile(`[A-Za-z]{2,}`)
	attrs    = regexp.MustCompile(` (placeholder|aria-label|title|data-confirm|alt|data-done)="([^"{}]+)"`)
	rawStart = regexp.MustCompile(`^<(pre|code|script|style)\b`)
	rawEnd   = regexp.MustCompile(`^</(pre|code|script|style)\b`)
)

// Localize passes every visible text of a template source through fn.
// Text inside code samples and inside template actions stays as it is.
func Localize(src string, fn func(string) string) string {
	var b strings.Builder
	raw := false
	word := func(s string) string {
		if raw || !letters.MatchString(s) || strings.HasPrefix(strings.TrimSpace(s), "<!") {
			return s
		}
		core := strings.TrimSpace(s)
		i := strings.Index(s, core)
		return s[:i] + fn(Phrase(core)) + s[i+len(core):]
	}
	for len(src) > 0 {
		switch {
		case strings.HasPrefix(src, "{{"):
			n := strings.Index(src, "}}")
			if n < 0 {
				return b.String() + src
			}
			b.WriteString(src[:n+2])
			src = src[n+2:]
		case src[0] == '<':
			n := 1
			for n < len(src) && src[n] != '>' {
				if strings.HasPrefix(src[n:], "{{") {
					if k := strings.Index(src[n:], "}}"); k > 0 {
						n += k + 1
					}
				}
				n++
			}
			tag := src[:min(n+1, len(src))]
			if rawStart.MatchString(tag) {
				raw = true
			}
			if rawEnd.MatchString(tag) {
				raw = false
			}
			b.WriteString(attrs.ReplaceAllStringFunc(tag, func(m string) string {
				p := attrs.FindStringSubmatch(m)
				if !letters.MatchString(p[2]) {
					return m
				}
				return ` ` + p[1] + `="` + fn(Phrase(p[2])) + `"`
			}))
			src = src[len(tag):]
		default:
			n := strings.IndexAny(src, "<{")
			if n == 0 {
				n = 1
			}
			if n < 0 {
				n = len(src)
			}
			b.WriteString(word(src[:n]))
			src = src[n:]
		}
	}
	return b.String()
}

// English reports templates that stay in English: administration and developer documentation.
func English(name string) bool {
	return strings.HasPrefix(name, "admin_") || name == "docs.html" || name == "_docs.html"
}
