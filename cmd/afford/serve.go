package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nyimbi/afford/internal/observe"
)

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var out, listen, token string
	var allowRemote, quiet bool
	fs.StringVar(&out, "out", ".afford", "artifact root to observe")
	fs.StringVar(&out, "o", ".afford", "alias for --out")
	fs.StringVar(&listen, "listen", "127.0.0.1:0", "address to serve on")
	fs.StringVar(&token, "token", "", "capability token (generated when empty)")
	fs.BoolVar(&allowRemote, "allow-remote", false, "allow a non-loopback listen address")
	fs.BoolVar(&quiet, "quiet", false, "suppress the startup banner")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	loopback, err := loopbackListen(listen)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: --listen: %v\n", err)
		return 2
	}
	if !loopback && !allowRemote {
		fmt.Fprintln(os.Stderr, "afford: refusing a non-loopback listen address without --allow-remote")
		return 2
	}
	if token == "" {
		token = newServeToken()
	}
	if len(token) < 6 {
		fmt.Fprintln(os.Stderr, "afford: --token must be at least 6 characters")
		return 2
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: serve: %v\n", err)
		return 3
	}
	addr := ln.Addr().String()
	scheme := "http://"
	srv := &http.Server{
		Handler:           observe.NewHandler(observe.Config{Out: out, Token: token, Version: version}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	if !quiet {
		fmt.Printf("afford serve: %s%s/%s/\n", scheme, addr, token)
		if !loopback {
			fmt.Fprintln(os.Stderr, "warning: listening beyond loopback; anyone who can reach this address and has the URL can read runs")
		}
		fmt.Fprintln(os.Stderr, "read-only; press Ctrl-C to stop")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "afford: serve: %v\n", err)
		return 3
	}
	return 0
}

func newServeToken() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%08x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(b[:])
}

func loopbackListen(addr string) (bool, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false, err
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false, nil
	}
	if strings.EqualFold(host, "localhost") {
		return true, nil
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback(), nil
	}
	return false, nil
}
