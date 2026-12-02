package masterclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRegisterNodeUsesAtomicEndpoint(t *testing.T) {
	var received RegisterNodePayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/admin/nodes/bootstrap" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(`{"id":42}`))
	}))
	defer srv.Close()
	p := RegisterNodePayload{Name: "node", APIURL: "https://node.example.test", APIKey: "key"}
	if id, err := NewClient(srv.URL, "secret").RegisterNode(context.Background(), p); err != nil || id != 42 {
		t.Fatal(err)
	}
	if received != p {
		t.Fatal("payload mismatch")
	}
}
func TestRegisterNodeRejectsUnsupportedMaster(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := NewClient(srv.URL, "").RegisterNode(context.Background(), RegisterNodePayload{Name: "node", APIURL: "https://node.example.test"}); err == nil {
		t.Fatal("unsupported Master must fail closed")
	}
}
