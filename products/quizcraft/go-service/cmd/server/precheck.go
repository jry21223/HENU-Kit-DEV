package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	quizcraft "henukit.dev/quizcraft"
)

func configureNodePrecheck(cfg *quizcraft.PracticeHTTPConfig, get func(string) string) error {
	switch get("ENABLED") {
	case "", "0", "false":
		return nil
	case "1", "true":
	default:
		return errors.New("invalid QUIZCRAFT_NODE_PRECHECK_ENABLED")
	}
	id, key, secret := strings.TrimSpace(get("CLIENT_ID")), strings.TrimSpace(get("KEY_ID")), get("SECRET")
	token := strings.TrimSpace(get("ELIGIBILITY_TOKEN"))
	u, err := url.Parse(get("ELIGIBILITY_URL"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "platform-core" || u.Hostname() == "127.0.0.1"))) {
		return errors.New("invalid precheck eligibility origin")
	}
	if id == "" || key == "" || len(strings.TrimSpace(secret)) < 32 || len(token) < 32 || token == secret {
		return errors.New("precheck requires independent worker and eligibility credentials")
	}
	banks := strings.Split(get("ALLOWED_BANKS"), ",")
	synthetic := regexp.MustCompile(`^synthetic-[a-z0-9][a-z0-9_-]{0,52}$`)
	for i, b := range banks {
		banks[i] = strings.TrimSpace(b)
		if !synthetic.MatchString(banks[i]) {
			return errors.New("precheck requires an explicit synthetic bank allowlist")
		}
	}
	cfg.NodePrecheckEnabled = true
	cfg.NodePrecheckClientID = id
	cfg.NodePrecheckKeys = map[string]string{key: secret}
	cfg.NodePrecheckAllowedBanks = banks
	cfg.NodePrecheckEligibility = eligibilityClient{base: u.Scheme + "://" + u.Host, token: token}
	return nil
}

type eligibilityClient struct{ base, token string }

func (c eligibilityClient) CheckNodeEligibility(ctx context.Context, node, capability string) (quizcraft.NodeEligibility, error) {
	var result quizcraft.NodeEligibility
	deny := quizcraft.ErrNodePrecheckNodeIneligible
	id, err := uuid.Parse(node)
	if err != nil || id == uuid.Nil || id.String() != node || capability != quizcraft.NodePrecheckCapability {
		return result, deny
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/internal/platform-nodes/"+node+"/eligibility?capability="+url.QueryEscape(capability), nil)
	if err != nil {
		return result, deny
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return result, deny
	}
	defer res.Body.Close()
	var reply struct {
		Data struct {
			Eligible bool
			Revoked  *bool
			Reason   string
		}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	if err != nil || res.StatusCode != 200 || len(raw) > 16384 || json.Unmarshal(raw, &reply) != nil || reply.Data.Revoked == nil {
		return result, deny
	}
	result.Revoked = *reply.Data.Revoked
	result.Reason = reply.Data.Reason
	result.Eligible = reply.Data.Eligible && !result.Revoked && result.Reason == "online"
	return result, nil
}
