package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testConfig(url string) *config {
	c, err := parseConfig([]byte(strings.Replace(validConfig, "http://monitor:8080", url, 1)))
	if err != nil {
		panic(err)
	}
	return c
}

func TestReportSuccess(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r }))
	defer srv.Close()

	err := report(context.Background(), srv.Client(), testConfig(srv.URL+"/"), "backups_macbook-disk", result{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/api/v1/endpoints/backups_macbook-disk/external" {
		t.Errorf("got %s %s", got.Method, got.URL)
	}
	if got.URL.Query().Get("success") != "true" || got.URL.Query().Has("error") {
		t.Errorf("query = %v", got.URL.Query())
	}
	if got.Header.Get("Authorization") != "Bearer secret" {
		t.Errorf("Authorization = %q", got.Header.Get("Authorization"))
	}
}

func TestReportFailureEncodesError(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r }))
	defer srv.Close()

	msg := "latest backup on tb was 2026-12-27 14:32:00 CET & old? 100% #x"
	if err := report(context.Background(), srv.Client(), testConfig(srv.URL), "e", result{Err: msg}); err != nil {
		t.Fatal(err)
	}
	q := got.URL.Query()
	if q.Get("success") != "false" || q.Get("error") != msg {
		t.Errorf("query = %v", q)
	}
}

func TestReportHTTPErrorDoesNotLeakToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()

	err := report(context.Background(), srv.Client(), testConfig(srv.URL), "e", result{OK: true})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want a 401 error", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("error leaks token: %v", err)
	}
}

func TestReportTimeoutAndConnectionErrorsDoNotLeakToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()

	err := report(context.Background(), &http.Client{Timeout: 50 * time.Millisecond}, testConfig(srv.URL), "e", result{OK: true})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("timeout: err = %v", err)
	}

	url := srv.URL
	srv.CloseClientConnections()
	srv.Close()
	err = report(context.Background(), srv.Client(), testConfig(url), "e", result{OK: true})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("connection refused: err = %v", err)
	}
}
