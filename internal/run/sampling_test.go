package run

import "testing"

func TestAuditSamplingIsPerTemplateAndStable(t *testing.T) {
	r := testRunner(t)
	r.cfg.Run.A11y = true
	r.cfg.Run.Keyboard = true
	r.cfg.Run.A11ySample = 1
	r.cfg.Run.KeyboardSample = 2

	if !r.auditOptions("http://app.test/a").A11y {
		t.Fatal("first a11y template should be sampled in")
	}
	first := r.auditOptions("http://app.test/a")
	if !first.A11y || !first.Keyboard {
		t.Fatalf("a sampled template must stay eligible: %+v", first)
	}
	if r.auditOptions("http://app.test/b").A11y {
		t.Fatal("second a11y template should be sampled out")
	}
	if !r.auditOptions("http://app.test/b").Keyboard {
		t.Fatal("second keyboard template is within its larger sample")
	}
	if r.auditOptions("http://app.test/c").Keyboard {
		t.Fatal("third keyboard template should be sampled out")
	}
	if !r.auditOptions("http://app.test/a").A11y {
		t.Fatal("a previously sampled template must remain eligible")
	}
}
