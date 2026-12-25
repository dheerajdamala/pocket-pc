package updater

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	CurrentVersion = "1.0.0"
	ReleasesAPIURL = "https://api.github.com/repos/dheerajdamala/pocket-pc/releases/latest"
)

type CheckResult struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	ReleaseURL      string `json:"release_url,omitempty"`
	SetupAssetURL   string `json:"setup_asset_url,omitempty"`
	Notes           string `json:"notes,omitempty"`
}

func CheckLatest(apiURL, current string) (*CheckResult, error) {
	if apiURL == "" {
		apiURL = ReleasesAPIURL
	}
	if current == "" {
		current = CurrentVersion
	}

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PocketPC-Agent/"+current)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("update check failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return &CheckResult{
			CurrentVersion:  current,
			LatestVersion:   current,
			UpdateAvailable: false,
			Notes:           "No published GitHub releases yet.",
		}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api returned HTTP %d", resp.StatusCode)
	}

	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("parse release json: %w", err)
	}

	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	var setupURL string
	for _, a := range rel.Assets {
		if strings.Contains(strings.ToLower(a.Name), "setup") && strings.HasSuffix(strings.ToLower(a.Name), ".exe") {
			setupURL = a.BrowserDownloadURL
			break
		}
	}

	notes := rel.Body
	if len(notes) > 300 {
		notes = notes[:300] + "..."
	}

	return &CheckResult{
		CurrentVersion:  strings.TrimPrefix(current, "v"),
		LatestVersion:   latest,
		UpdateAvailable: IsNewer(latest, current),
		ReleaseURL:      rel.HTMLURL,
		SetupAssetURL:   setupURL,
		Notes:           notes,
	}, nil
}

// IsNewer returns true if latest semver (e.g. "1.1.0") is strictly greater than current (e.g. "1.0.0").
func IsNewer(latest, current string) bool {
	l := parseSemver(latest)
	c := parseSemver(current)
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func parseSemver(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out
}
