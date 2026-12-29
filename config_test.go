package main

import (
	"strings"
	"testing"
	"time"
)

const validConfig = `{
  "gatus": {"url": "http://monitor:8080", "token": "secret"},
  "disk": {"endpoint": "backups_macbook-disk"},
  "backup": {"endpoint": "backups_macbook-freshness", "maxAge": "24h"}
}`

func TestParseConfig(t *testing.T) {
	c, err := parseConfig([]byte(validConfig))
	if err != nil {
		t.Fatal(err)
	}
	if c.Backup.maxAge != 24*time.Hour || c.Gatus.Token != "secret" {
		t.Errorf("got %+v", c)
	}
}

func TestParseConfigAcceptsBaseURLVariants(t *testing.T) {
	for _, u := range []string{"http://monitor:8080/", "https://status.example.com", "https://example.com/gatus", "https://example.com/apiary"} {
		if _, err := parseConfig([]byte(strings.Replace(validConfig, "http://monitor:8080", u, 1))); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
}

func TestParseConfigErrors(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"not json", "nope", "invalid JSON"},
		{"unknown field", strings.Replace(validConfig, `"disk"`, `"dsik"`, 1), "unknown field"},
		{"missing url", strings.Replace(validConfig, "http://monitor:8080", "", 1), "gatus.url is required"},
		{"bad url", strings.Replace(validConfig, "http://monitor:8080", "monitor:8080", 1), "http(s) URL"},
		{"full API url", strings.Replace(validConfig, "http://monitor:8080", "http://monitor:8080/api/v1/endpoints/x/external", 1), "base URL only"},
		{"url with query", strings.Replace(validConfig, "http://monitor:8080", "http://monitor:8080/?a=b", 1), "base URL only"},
		{"missing token", strings.Replace(validConfig, `"secret"`, `""`, 1), "gatus.token"},
		{"missing disk endpoint", strings.Replace(validConfig, "backups_macbook-disk", "", 1), "disk.endpoint"},
		{"missing backup endpoint", strings.Replace(validConfig, "backups_macbook-freshness", "", 1), "backup.endpoint"},
		{"missing maxAge", strings.Replace(validConfig, `"24h"`, `""`, 1), "backup.maxAge is required"},
		{"bad maxAge", strings.Replace(validConfig, `"24h"`, `"1 day"`, 1), "backup.maxAge"},
		{"negative maxAge", strings.Replace(validConfig, `"24h"`, `"-1h"`, 1), "must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseConfig([]byte(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
