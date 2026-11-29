package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// ComponentVersion represents release status of a cluster tool.
type ComponentVersion struct {
	Name            string `json:"name"`
	Installed       string `json:"installed"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	Repo            string `json:"repo"`
}

// GitHubRelease represents minimal GitHub release response.
type GitHubRelease struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
}

// Checker queries latest versions of core binaries.
type Checker struct {
	client *http.Client
}

// NewChecker creates a version checker with a reasonable timeout.
func NewChecker() *Checker {
	return &Checker{
		client: &http.Client{Timeout: 5 * time.Second},
	}
}

// CheckAll audits standard components used in Avari cluster.
func (c *Checker) CheckAll(ctx context.Context) ([]ComponentVersion, error) {
	repos := []struct {
		Name         string
		Repo         string
		LocalCommand string
	}{
		{Name: "avari-keys", Repo: "ostkost/avari-keys", LocalCommand: "avari-master -version"},
		{Name: "mieru", Repo: "enfein/mieru", LocalCommand: "mieru version"},
		{Name: "hysteria2", Repo: "apernet/hysteria", LocalCommand: "hysteria version"},
		{Name: "xray-core", Repo: "XTLS/Xray-core", LocalCommand: "xray version"},
	}

	results := make([]ComponentVersion, 0, len(repos))
	for _, r := range repos {
		installed := c.detectLocalVersion(r.LocalCommand)
		latest, err := c.fetchLatestGitHubRelease(ctx, r.Repo)
		if err != nil {
			latest = "unknown"
		}

		cleanInstalled := strings.TrimPrefix(strings.TrimSpace(installed), "v")
		cleanLatest := strings.TrimPrefix(strings.TrimSpace(latest), "v")

		updateAvail := false
		if cleanLatest != "" && cleanLatest != "unknown" && cleanInstalled != "not installed" && cleanInstalled != "unknown" {
			updateAvail = cleanInstalled != cleanLatest
		}

		results = append(results, ComponentVersion{
			Name:            r.Name,
			Installed:       installed,
			Latest:          latest,
			UpdateAvailable: updateAvail,
			Repo:            r.Repo,
		})
	}

	return results, nil
}

func (c *Checker) detectLocalVersion(cmdStr string) string {
	parts := strings.Fields(cmdStr)
	if len(parts) == 0 {
		return "unknown"
	}

	cmd := exec.Command(parts[0], parts[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "not installed"
	}

	lines := strings.Split(string(out), "\n")
	if len(lines) > 0 && lines[0] != "" {
		return strings.TrimSpace(lines[0])
	}
	return "installed"
}

func (c *Checker) fetchLatestGitHubRelease(ctx context.Context, repo string) (string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "avari-cluster-ctl")

	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github api status: %d", resp.StatusCode)
	}

	var rel GitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", err
	}

	return rel.TagName, nil
}
