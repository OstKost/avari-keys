package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/client"
)

func checkSlaves() error {
	if err := client.ConfigureSlaveRoutes(os.Getenv("SLAVE_ROUTES_JSON")); err != nil {
		return fmt.Errorf("invalid Slave routes")
	}
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "./data/avari-master.db"
	}
	absolute, err := filepath.Abs(dbPath)
	if err != nil {
		return fmt.Errorf("cannot resolve Master database")
	}
	dsn := url.URL{Scheme: "file", Path: absolute, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return fmt.Errorf("cannot open Master database")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	rows, err := db.QueryContext(ctx,
		"SELECT id, type, api_url, api_key FROM nodes WHERE is_active = 1 ORDER BY id")
	if err != nil {
		return fmt.Errorf("cannot query active nodes")
	}
	defer rows.Close()

	type nodeConfig struct {
		id                  int64
		kind, endpoint, key string
	}
	var nodes []nodeConfig
	for rows.Next() {
		var node nodeConfig
		if err := rows.Scan(&node.id, &node.kind, &node.endpoint, &node.key); err != nil {
			return fmt.Errorf("cannot read node configuration")
		}
		nodes = append(nodes, node)
	}
	if rows.Err() != nil || len(nodes) == 0 {
		return fmt.Errorf("cannot enumerate active nodes")
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("cannot close active node query")
	}

	failed := false
	for _, node := range nodes {
		id, kind, endpoint, key := node.id, node.kind, node.endpoint, node.key
		slave := client.NewSlaveClient(endpoint, key)
		health, err := slave.CheckHealth(ctx)
		if err == nil && (health.Status != "ok" || health.Service != "avari-slave") {
			err = fmt.Errorf("unexpected Slave health response")
		}
		if !reportSlaveCheck(id, "health", err) {
			failed = true
			continue
		}
		_, err = slave.GetStats(ctx)
		if !reportSlaveCheck(id, "stats", err) {
			failed = true
		}
		_, err = slave.GetFirewallStatus(ctx)
		if !reportSlaveCheck(id, "firewall", err) {
			failed = true
		}
		if kind == "cascade" {
			_, err = slave.GetCascadeEgress(ctx)
			if !reportSlaveCheck(id, "egress", err) {
				failed = true
			}
		}
	}
	if failed {
		return fmt.Errorf("Slave API check failed")
	}
	return nil
}

func reportSlaveCheck(id int64, stage string, err error) bool {
	if err != nil {
		status := "-"
		if code := client.ResponseStatus(err); code != 0 {
			status = strconv.Itoa(code)
		}
		fmt.Printf("stage=slave-%s method=GET node=%d status=%s result=%s\n", stage, id, status, client.HealthFailureCategory(err))
		return false
	}
	fmt.Printf("stage=slave-%s method=GET node=%d status=200 result=ok\n", stage, id)
	return true
}
