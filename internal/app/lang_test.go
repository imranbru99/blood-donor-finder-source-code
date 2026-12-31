package app

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/imranbru99/blood-donor-finder-source-code/internal/platform"
)

var (
	inTemplate = regexp.MustCompile(`\bt "((?:[^"\\]|\\.)+)"`)
	inCode     = regexp.MustCompile(`(?:Say|Oops|UserError|platform\.T)\((?:[a-zA-Z0-9.()"]+, )?"((?:[^"\\]|\\.)+)"|"Title": +"((?:[^"\\]|\\.)+)"|(?:c\.Go|c\.Fail)\([^\n]*, "((?:[^"\\]|\\.)+)"\)|msg := "[^\n]*, "([^"]+)"|return "([A-Z][^"]+)", (?:s|err)|, "([A-Z][^"]+)"$|msg += "([^"]+)"|T\(lang, "([^"]+)"|stop\(.*?"([A-Z%][^"]+)"|s\.tell\(.*?"([A-Z%][^"]+)"|Reason\{+"([^"]+)"|left\["([^"]+)"\]|pick\("([^"]+)", "([^"]+)"`)
)

// phrases collects every English text that people can see.
func phrases(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	add := func(s, where string) {
		s = strings.ReplaceAll(platform.Phrase(s), `\"`, `"`)
		if s != "" && !strings.HasPrefix(s, "admin@") && regexp.MustCompile(`[A-Za-z]{2,}`).MatchString(s) {
			out[s] = where
		}
	}
	files, _ := filepath.Glob("../../web/templates/*.html")
	for _, f := range files {
		if platform.English(filepath.Base(f)) {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		platform.Localize(string(b), func(s string) string { add(s, f); return s })
		for _, m := range inTemplate.FindAllStringSubmatch(string(b), -1) {
			add(m[1], f)
		}
	}
	code, _ := filepath.Glob("*.go")
	more, _ := filepath.Glob("../platform/*.go")
	for _, f := range append(code, more...) {
		if strings.HasSuffix(f, "_test.go") || strings.HasSuffix(f, "seed.go") || strings.HasSuffix(f, "dict.go") || strings.HasSuffix(f, "admin.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, line := range strings.Split(string(b), "\n") {
			for _, m := range inCode.FindAllStringSubmatch(line, -1) {
				for _, g := range m[1:] {
					add(g, f)
				}
			}
		}
	}
	for _, w := range words {
		add(w, "words")
	}
	for _, w := range subjects {
		add(w, "subjects")
	}
	for _, l := range limits {
		add(l.Label, "limits")
	}
	for _, b := range badges {
		add(b.Name, "badges")
	}
	for _, r := range (&service{}).modules() {
		for _, w := range []string{r.Title, r.Desc, "New " + r.Singular, "Edit " + r.Singular} {
			add(w, r.Key)
		}
		for _, f := range r.Fields {
			add(f.Label, r.Key)
			add(f.Help, r.Key)
		}
	}
	b := Brand
	add(b.Tagline, "brand")
	add(b.Description, "brand")
	for _, x := range b.Features {
		add(x.Title, "brand")
		add(x.Text, "brand")
	}
	for _, l := range [][]platform.QA{b.FAQ, b.RoleInfo, b.Privacy} {
		for _, x := range l {
			add(x.Q, "brand")
			add(x.A, "brand")
		}
	}
	for _, x := range b.Plans {
		add(x.Name, "brand")
		add(x.Blurb, "brand")
		for _, p := range x.Perks {
			add(p, "brand")
		}
	}
	for _, x := range b.Nav {
		add(x.Label, "brand")
	}
	for _, x := range b.Roles {
		add(x, "brand")
	}
	for _, x := range b.About {
		add(x, "brand")
	}
	for _, w := range []string{"Donors", "Logins"} {
		add(w, "meters")
	}
	return out
}

// names that are the same in both languages
var same = map[string]bool{"English": true, "SMS": true, "WhatsApp": true, "API": true, "JSON": true, "OK": true, "Pashe": true, "Imran Ahmed": true,
	"/app/donors": true, "bn": true, "https://": true, "USD": true, "(support)": true}

func TestEveryPhraseExistsInBothLanguages(t *testing.T) {
	missing := []string{}
	for p, where := range phrases(t) {
		bn := platform.Dict[p]
		if bn == "" && !same[p] {
			missing = append(missing, p+"\t"+filepath.Base(where))
			continue
		}
		if strings.Count(p, "%s") != strings.Count(bn, "%s") && bn != "" {
			t.Errorf("the translation of %q has other values: %q", p, bn)
		}
	}
	sort.Strings(missing)
	if f := os.Getenv("MISSING"); f != "" {
		_ = os.WriteFile(f, []byte(strings.Join(missing, "\n")), 0o644)
	}
	if len(missing) > 0 {
		t.Errorf("%d phrases without Bangla, for example %q", len(missing), missing[:min(5, len(missing))])
	}
	for k, v := range platform.Dict {
		if !strings.ContainsFunc(v, func(r rune) bool { return unicode.Is(unicode.Bengali, r) }) {
			t.Errorf("%q has no Bangla text", k)
		}
	}
}
