package master

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

func (s *Server) runBlockedRoutesUpdater(ctx context.Context) {
	refresh := func() {
		c, sha, err := downloadBlockedResourceRoutes(ctx, nil)
		if err != nil {
			slog.Warn("blocked resource route update failed; keeping previous snapshot", "error", err)
			return
		}
		raw := strings.Join(c, "\n")
		if err := s.storage.SaveBlockedResourceRoutes(ctx, raw, sha); err != nil {
			slog.Warn("blocked resource route snapshot save failed", "error", err)
			return
		}
		slog.Info("blocked resource routes refreshed", "prefixes", len(c), "sha256", sha)
	}
	_, _, _, err := s.storage.GetBlockedResourceRoutes(ctx)
	if err != nil {
		refresh()
	}
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			refresh()
		}
	}
}

const blockedRoutesRelease = "https://github.com/jutsu-dev/ru-route-lists/releases/download/latest"
const maxBlockedRouteFeed = 5 << 20

func downloadBlockedResourceRoutes(ctx context.Context, client *http.Client) ([]string, string, error) {
	return downloadBlockedResourceRoutesFrom(ctx, client, blockedRoutesRelease)
}

func downloadBlockedResourceRoutesFrom(ctx context.Context, client *http.Client, releaseURL string) ([]string, string, error) {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	fetch := func(url string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "AvariKeys-Master")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("feed returned HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, maxBlockedRouteFeed+1))
	}
	list, err := fetch(releaseURL + "/rkn-ipsets.lst")
	if err != nil {
		return nil, "", err
	}
	if len(list) == 0 || len(list) > maxBlockedRouteFeed {
		return nil, "", fmt.Errorf("invalid route feed size")
	}
	sums, err := fetch(releaseURL + "/SHA256SUMS")
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(list)
	got := hex.EncodeToString(sum[:])
	valid := false
	for _, line := range strings.Split(string(sums), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.TrimPrefix(f[1], "*") == "rkn-ipsets.lst" && strings.EqualFold(f[0], got) {
			valid = true
			break
		}
	}
	if !valid {
		return nil, "", fmt.Errorf("route feed checksum mismatch")
	}
	routes := []string{}
	for _, line := range strings.Split(string(list), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		p, e := netip.ParsePrefix(line)
		if e != nil {
			return nil, "", fmt.Errorf("invalid route prefix %q", line)
		}
		p = p.Masked()
		if p.Addr().IsPrivate() || p.Addr().IsLoopback() || p.Addr().IsLinkLocalUnicast() || p.Addr().IsLinkLocalMulticast() || p.Addr().IsUnspecified() {
			continue
		}
		routes = append(routes, p.String())
		if len(routes) > 50000 {
			return nil, "", fmt.Errorf("route feed exceeds prefix limit")
		}
	}
	normalized, err := normalizeCIDRs(routes)
	if err != nil || len(normalized) == 0 {
		return nil, "", fmt.Errorf("route feed has no usable prefixes")
	}
	return normalized, got, nil
}
