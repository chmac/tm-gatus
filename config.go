package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

type config struct {
	Gatus struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	} `json:"gatus"`
	Disk struct {
		Endpoint string `json:"endpoint"`
	} `json:"disk"`
	Backup struct {
		Endpoint string `json:"endpoint"`
		MaxAge   string `json:"maxAge"`
		maxAge   time.Duration
	} `json:"backup"`
}

func loadConfig(path string) (*config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseConfig(data)
}

func parseConfig(data []byte) (*config, error) {
	var c config
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	u, err := url.Parse(c.Gatus.URL)
	switch {
	case c.Gatus.URL == "":
		return nil, fmt.Errorf("gatus.url is required")
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return nil, fmt.Errorf("gatus.url %q must be an http(s) URL", c.Gatus.URL)
	case c.Gatus.Token == "":
		return nil, fmt.Errorf("gatus.token is required")
	case c.Disk.Endpoint == "":
		return nil, fmt.Errorf("disk.endpoint is required")
	case c.Backup.Endpoint == "":
		return nil, fmt.Errorf("backup.endpoint is required")
	case c.Backup.MaxAge == "":
		return nil, fmt.Errorf("backup.maxAge is required")
	}

	c.Backup.maxAge, err = time.ParseDuration(c.Backup.MaxAge)
	if err != nil {
		return nil, fmt.Errorf("backup.maxAge: %w", err)
	}
	if c.Backup.maxAge <= 0 {
		return nil, fmt.Errorf("backup.maxAge must be positive, got %q", c.Backup.MaxAge)
	}
	return &c, nil
}
