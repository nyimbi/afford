package browser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/audit"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/model"
)

func testPage(t *testing.T) (playwright.BrowserContext, func()) {
	t.Helper()
	cfg := config.Default()
	cfg.Run.BaseURL = "http://app.test/"
	host, err := New(cfg)
	if err != nil {
		t.Skipf("playwright unavailable: %v", err)
	}
	ctx, err := host.NewContext("", nil, nil)
	if err != nil {
		host.Close()
		t.Fatal(err)
	}
	return ctx, func() {
		_ = ctx.Close()
		host.Close()
	}
}

func TestKeyboardDialogCycleIsNotAPageTrap(t *testing.T) {
	ctx, cleanup := testPage(t)
	defer cleanup()
	page, err := ctx.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = page.Close() }()
	if err := page.SetContent(`<html><body><div role="dialog">
		<button id="a">A</button><button id="b">B</button>
	</div><script>
		document.addEventListener('keydown', function (e) {
			if (e.key === 'Tab') { e.preventDefault(); document.getElementById('b').focus(); }
		});
	</script></body></html>`); err != nil {
		t.Fatal(err)
	}
	wanted := []model.Element{
		{Tag: "button", Name: "A", Visible: true},
		{Tag: "button", Name: "B", Visible: true},
	}
	findings, _ := audit.Keyboard(page, "http://app.test/dialog", wanted, 10)
	for _, f := range findings {
		if f.Code == "E_KEYBOARD_TRAP" {
			t.Fatalf("a modal dialog cycle must not be a page trap: %+v", f)
		}
	}
}

func TestKeyboardOpaqueFrameProducesNote(t *testing.T) {
	frameServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><button>inner</button></body></html>`)
	}))
	defer frameServer.Close()
	ctx, cleanup := testPage(t)
	defer cleanup()
	page, err := ctx.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = page.Close() }()
	if err := page.SetContent(fmt.Sprintf(`<html><body>
		<iframe src="%s"></iframe>
		<button id="outside">outside</button>
	</body></html>`, frameServer.URL)); err != nil {
		t.Fatal(err)
	}
	wanted := []model.Element{{Tag: "button", Name: "outside", Visible: true}}
	_, notes := audit.Keyboard(page, "http://app.test/frame", wanted, 5)
	found := false
	for _, note := range notes {
		if note == "keyboard_audit_opaque_frame" {
			found = true
		}
	}
	if !found {
		t.Fatalf("opaque frame did not produce a note: %v", notes)
	}
}
