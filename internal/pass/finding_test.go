package pass

import "testing"

func TestDeeplinkFinding(t *testing.T) {
	if _, ok := DeeplinkFinding("http://app.test/orders/1", "http://app.test/orders/2", "http://app.test/orders/1"); ok {
		t.Fatal("same route template must not be a deep-link finding")
	}
	f, ok := DeeplinkFinding("http://app.test/orders/1", "http://app.test/login", "http://app.test/orders/1")
	if !ok || f.Code != "E_NOT_DEEPLINKABLE" {
		t.Fatalf("different route template not reported: %+v ok=%v", f, ok)
	}
	if f.Detail["requested"] == nil || f.Detail["landed"] == nil {
		t.Fatalf("deep-link detail missing: %+v", f.Detail)
	}
}

func TestAuthRedirectFinding(t *testing.T) {
	patterns := []string{"login", "signin"}
	if _, ok := AuthRedirectFinding("http://app.test/login", "http://app.test/login", "http://app.test/login", 200, patterns); ok {
		t.Fatal("a login page loading itself is not an auth redirect")
	}
	if _, ok := AuthRedirectFinding("http://app.test/orders", "http://app.test/orders", "http://app.test/orders", 200, patterns); ok {
		t.Fatal("a normal page is not an auth redirect")
	}
	f, ok := AuthRedirectFinding("http://app.test/orders", "http://app.test/login", "http://app.test/orders", 303, patterns)
	if !ok || f.Code != "E_AUTH_REDIRECT" {
		t.Fatalf("login redirect not reported: %+v ok=%v", f, ok)
	}
	if f.Detail["redirected_to"] != "http://app.test/login" || f.Detail["status"] != 303 {
		t.Fatalf("redirect detail wrong: %+v", f.Detail)
	}
}
