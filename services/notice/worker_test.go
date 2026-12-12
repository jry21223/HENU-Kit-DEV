package notice

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestChannelWebhookSenderRoutesDeliveryWithOriginalID(t *testing.T) {
	for _, tc := range []struct {
		name, channel, path, token string
		configureQQ                bool
	}{
		{"dedicated QQ webhook", "qq_group", "/qq", "qq-token", true},
		{"in-app uses default webhook", "in_app", "/default", "default-token", true},
		{"email uses default webhook", "email", "/default", "default-token", true},
		{"QQ falls back to default webhook", "qq_group", "/default", "default-token", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			audienceValue := "software-college"
			want := Delivery{
				ID: uuid.New(), NoticeVersionID: uuid.New(), Channel: tc.channel,
				AudienceKind: "college", AudienceValue: &audienceValue,
				Title: "校园通知", Body: "通知正文",
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer "+tc.token {
					t.Errorf("Authorization = %q, want Bearer %s", got, tc.token)
				}
				if got := r.Header.Get("Idempotency-Key"); got != want.ID.String() {
					t.Errorf("Idempotency-Key = %q, want %s", got, want.ID)
				}
				var got Delivery
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				if got.ID != want.ID || got.NoticeVersionID != want.NoticeVersionID || got.Channel != want.Channel ||
					got.AudienceKind != want.AudienceKind || got.AudienceValue == nil || *got.AudienceValue != audienceValue ||
					got.Title != want.Title || got.Body != want.Body {
					t.Errorf("delivery payload = %+v, want %+v", got, want)
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			sender := ChannelWebhookSender{
				WebhookSender: WebhookSender{URL: server.URL + "/default", Token: "default-token", Client: server.Client()},
			}
			if tc.configureQQ {
				sender.QQURL, sender.QQToken = server.URL+"/qq", "qq-token"
			}
			if err := sender.Deliver(t.Context(), want); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestChannelWebhookSenderReportsMissingQQWebhook(t *testing.T) {
	err := (ChannelWebhookSender{}).Deliver(t.Context(), Delivery{Channel: "qq_group"})
	if err == nil || err.Error() != "notice delivery webhook for qq_group is not configured" {
		t.Fatalf("Deliver() = %v, want a QQ webhook configuration error", err)
	}
}
