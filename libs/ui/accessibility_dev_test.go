//go:build dev

package ui

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// axeSource is the vendored npm-tarball build (032b §3 D6) — testdata/, never
// embedded and never served to a real client.
const axeSource = "testdata/axe.min.js"

// TestGalleryAxe is the S1b accessibility proof (§8 Q2: one recorded axe-core
// run against the rendered component gallery — CI wiring is M5.1's job). It
// serves the real gallery under the real CSP and drives installed headless
// Chrome to run vendored axe-core against it.
//
//	go test -tags dev -run TestGalleryAxe ./... -v
func TestGalleryAxe(t *testing.T) {
	axe, err := os.ReadFile(axeSource)
	if err != nil {
		t.Fatalf("vendored axe-core missing (%s): %v", axeSource, err)
	}
	chrome := findChrome()
	if chrome == "" {
		t.Skip("no Chrome/Chromium found — set CHROME_PATH to run the axe proof")
	}

	mux := http.NewServeMux()
	mux.Handle("/assets/", StaticHandler())
	mux.HandleFunc("/axe.min.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(axe)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		nonce := NonceFromContext(r.Context())
		var buf strings.Builder
		if err := Render(&buf, "shell-console", "gallery", withData(Page{
			Title:    "Component gallery — axe",
			Branding: DefaultBranding(),
			Nonce:    nonce,
			Nav:      NavState{Base: "/t/acme", Current: "/account"},
		})); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out := injectAxe(buf.String(), nonce)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, out)
	})
	srv := httptest.NewServer(SecurityHeaders(mux))
	defer srv.Close()

	raw := runChromeDOM(t, chrome, srv.URL+"/")
	results := extractAxeResults(t, raw)

	if results.Error != "" {
		t.Fatalf("axe.run failed in the browser: %s", results.Error)
	}
	for _, v := range results.Violations {
		t.Errorf("axe violation [%s] %s (impact=%s, %d nodes): %s\n  %s",
			v.ID, v.Help, v.Impact, v.Nodes, v.HelpURL,
			strings.Join(v.Targets, "\n  "))
	}
	t.Logf("axe-core %s: %d violation type(s) on the rendered gallery", axeVersion(axe), len(results.Violations))
}

type axeViolation struct {
	ID      string   `json:"id"`
	Impact  string   `json:"impact"`
	Nodes   int      `json:"nodes"`
	Targets []string `json:"targets"`
	Help    string   `json:"help"`
	HelpURL string   `json:"helpUrl"`
}

type axeResults struct {
	Violations []axeViolation `json:"violations"`
	Error      string         `json:"error"`
}

// injectAxe splices the runner in just before </body>, using the page's own
// CSP nonce so the run happens under the production header set.
func injectAxe(doc, nonce string) string {
	slot := `<pre id="axe-results">PENDING</pre>
<script src="/axe.min.js"></script>
<script nonce="` + nonce + `">
axe.run(document, {runOnly:{type:"tag",values:["wcag2a","wcag2aa","wcag21a","wcag21aa","wcag22aa"]}})
  .then(function (r) {
    document.getElementById("axe-results").textContent = JSON.stringify({
      violations: r.violations.map(function (v) {
        return {id: v.id, impact: v.impact, nodes: v.nodes.length,
                targets: v.nodes.slice(0, 40).map(function (n) { return n.target.join(" "); }),
                help: v.help, helpUrl: v.helpUrl};
      })
    });
  })
  .catch(function (e) {
    document.getElementById("axe-results").textContent = JSON.stringify({error: String(e)});
  });
</script>
</body>`
	if !strings.Contains(doc, "</body>") {
		return doc
	}
	return strings.Replace(doc, "</body>", slot, 1)
}

// runChromeDOM drives headless Chrome against the harness and returns the
// post-execution DOM. --virtual-time-budget lets axe.run's promises settle
// before the dump.
func runChromeDOM(t *testing.T, chrome, url string) string {
	t.Helper()
	args := []string{
		"--headless",
		"--disable-gpu",
		"--disable-dev-shm-usage",
		"--no-sandbox",
		"--no-first-run",
		"--disable-extensions",
		"--user-data-dir=" + t.TempDir(),
		"--virtual-time-budget=20000",
		"--dump-dom",
		url,
	}
	cmd := exec.Command(chrome, args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("chrome --dump-dom failed: %v\nstderr: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String()
}

var axeResultsRE = regexp.MustCompile(`(?s)<pre id="axe-results">(.*)</pre>`)

func extractAxeResults(t *testing.T, dom string) axeResults {
	t.Helper()
	m := axeResultsRE.FindStringSubmatch(dom)
	if m == nil {
		t.Fatalf("no #axe-results node in the dumped DOM — axe never ran\nDOM tail: %.600s", dom)
	}
	payload := strings.TrimSpace(html.UnescapeString(m[1]))
	if payload == "PENDING" || payload == "" {
		t.Fatal("axe.run did not finish within the virtual-time budget")
	}
	var out axeResults
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		t.Fatalf("axe results are not JSON (%q): %v", payload, err)
	}
	return out
}

func axeVersion(axe []byte) string {
	if m := regexp.MustCompile(`axe\.version\s*=\s*"([^"]+)"`).FindSubmatch(axe); m != nil {
		return string(m[1])
	}
	return "unknown"
}

func findChrome() string {
	if p := os.Getenv("CHROME_PATH"); p != "" {
		return p
	}
	candidates := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/usr/bin/google-chrome",
		"/usr/bin/google-chrome-stable",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath("google-chrome"); err == nil {
		return p
	}
	if p, err := exec.LookPath("chromium"); err == nil {
		return p
	}
	return ""
}
