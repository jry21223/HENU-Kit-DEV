package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	quizcraft "henukit.dev/quizcraft"
)

func TestNodePrecheckOptIn(t *testing.T) {
	var cfg quizcraft.PracticeHTTPConfig
	env := map[string]string{}
	get := func(k string) string { return env["QUIZCRAFT_NODE_PRECHECK_"+k] }
	for _, v := range []string{"", "0", "false"} {
		env["QUIZCRAFT_NODE_PRECHECK_ENABLED"] = v
		if configureNodePrecheck(&cfg, get) != nil || cfg.NodePrecheckEnabled {
			t.Fatal("default must be local")
		}
	}
	env["QUIZCRAFT_NODE_PRECHECK_ENABLED"] = "typo"
	if configureNodePrecheck(&cfg, get) == nil {
		t.Fatal("invalid flag")
	}
	env["QUIZCRAFT_NODE_PRECHECK_ENABLED"] = "true"
	if configureNodePrecheck(&cfg, get) == nil {
		t.Fatal("missing credentials")
	}
	key := strings.Repeat("a", 32)
	token := strings.Repeat("b", 32)
	id := "00000000-0000-4000-8000-000000000001"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/internal/platform-nodes/"+id+"/eligibility" || r.URL.Query().Get("capability") != quizcraft.NodePrecheckCapability || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("incorrect eligibility request")
		}
		fmt.Fprint(w, `{"data":{"eligible":true,"revoked":false,"reason":"online"}}`)
	}))
	defer s.Close()
	env = map[string]string{"QUIZCRAFT_NODE_PRECHECK_ENABLED": "1", "QUIZCRAFT_NODE_PRECHECK_CLIENT_ID": "only-precheck", "QUIZCRAFT_NODE_PRECHECK_KEY_ID": "worker", "QUIZCRAFT_NODE_PRECHECK_SECRET": key, "QUIZCRAFT_NODE_PRECHECK_ELIGIBILITY_URL": s.URL, "QUIZCRAFT_NODE_PRECHECK_ELIGIBILITY_TOKEN": token, "QUIZCRAFT_NODE_PRECHECK_ALLOWED_BANKS": "real-bank"}
	if configureNodePrecheck(&cfg, get) == nil {
		t.Fatal("accepted real bank")
	}
	env["QUIZCRAFT_NODE_PRECHECK_ALLOWED_BANKS"] = "synthetic-demo"
	if err := configureNodePrecheck(&cfg, get); err != nil || !cfg.NodePrecheckEnabled {
		t.Fatalf("opt-in: %v", err)
	}
	state, err := cfg.NodePrecheckEligibility.CheckNodeEligibility(context.Background(), id, quizcraft.NodePrecheckCapability)
	if err != nil || !state.Eligible {
		t.Fatal("eligibility lookup failed")
	}
}
