package master

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDownloadBlockedResourceRoutesValidatesChecksumAndCIDRs(t *testing.T) {
	feed := []byte("# routes\n203.0.113.1/24\n10.0.0.0/8\n2001:db8::1/64\n")
	sum := sha256.Sum256(feed)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rkn-ipsets.lst" {
			_, _ = w.Write(feed)
			return
		}
		_, _ = fmt.Fprintf(w, "%x  rkn-ipsets.lst\n", sum)
	}))
	defer server.Close()
	routes, got, err := downloadBlockedResourceRoutesFrom(context.Background(), server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got != fmt.Sprintf("%x", sum) {
		t.Fatalf("unexpected checksum %s", got)
	}
	if len(routes) != 2 || routes[0] != "203.0.113.0/24" || routes[1] != "2001:db8::/64" {
		t.Fatalf("unexpected validated routes %#v", routes)
	}
}
