package main

import "testing"

func TestServeTokenAndLoopbackValidation(t *testing.T) {
	token := newServeToken()
	if len(token) != 8 {
		t.Fatalf("token length = %d", len(token))
	}
	for _, addr := range []string{"127.0.0.1:0", "localhost:8080", "[::1]:9000"} {
		if ok, err := loopbackListen(addr); err != nil || !ok {
			t.Fatalf("loopback %q = %v %v", addr, ok, err)
		}
	}
	if ok, _ := loopbackListen("0.0.0.0:8080"); ok {
		t.Fatal("0.0.0.0 must not be loopback")
	}
	if ok, _ := loopbackListen("192.0.2.1:8080"); ok {
		t.Fatal("a public address must not be loopback")
	}
	if _, err := loopbackListen("not-an-address"); err == nil {
		t.Fatal("malformed listen address must fail")
	}
}

func TestServeRejectsSocketAndListenTogether(t *testing.T) {
	if code := cmdServe([]string{"--socket", "/tmp/a.sock", "--listen", "127.0.0.1:0"}); code != 2 {
		t.Fatalf("conflicting transports exit = %d", code)
	}
}
