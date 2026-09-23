package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type config struct{ env, addr, baseURL, dataDir, oauthFile, clientID, clientSecret string }

func loadConfig() (config, error) {
	c, err := loadBaseConfig()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(c.oauthFile)
	if err != nil {
		return c, fmt.Errorf("read Google OAuth file: %w", err)
	}
	var v struct {
		Web struct {
			ClientID     string   `json:"client_id"`
			ClientSecret string   `json:"client_secret"`
			RedirectURIs []string `json:"redirect_uris"`
		} `json:"web"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return c, errors.New("invalid Google OAuth file")
	}
	c.clientID, c.clientSecret = v.Web.ClientID, v.Web.ClientSecret
	if c.clientID == "" || c.clientSecret == "" {
		return c, errors.New("Google OAuth client id or secret missing")
	}
	redirect := c.baseURL + "/auth/google/callback"
	found := false
	for _, uri := range v.Web.RedirectURIs {
		if uri == redirect {
			found = true
		}
	}
	if !found {
		return c, errors.New("Google OAuth callback URI is not registered")
	}
	return c, nil
}

func loadBaseConfig() (config, error) {
	c := config{env: os.Getenv("PUDDLE_ENV"), addr: os.Getenv("PUDDLE_ADDR"), baseURL: os.Getenv("PUDDLE_BASE_URL"), dataDir: os.Getenv("PUDDLE_DATA_DIR"), oauthFile: os.Getenv("PUDDLE_GOOGLE_OAUTH_FILE")}
	if c.addr == "" {
		c.addr = "127.0.0.1:8080"
	}
	if c.env != "dev" && c.env != "prod" {
		return c, errors.New("PUDDLE_ENV must be dev or prod")
	}
	if c.baseURL == "" || c.dataDir == "" || c.oauthFile == "" {
		return c, errors.New("PUDDLE_BASE_URL, PUDDLE_DATA_DIR and PUDDLE_GOOGLE_OAUTH_FILE are required")
	}
	u, err := url.Parse(c.baseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return c, errors.New("invalid PUDDLE_BASE_URL")
	}
	if c.env == "prod" && u.Scheme != "https" {
		return c, errors.New("production requires https PUDDLE_BASE_URL")
	}
	if strings.TrimSpace(c.dataDir) == "" || !filepath.IsAbs(c.dataDir) {
		return c, errors.New("PUDDLE_DATA_DIR must be absolute")
	}
	return c, nil
}
