package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type scheduledProbeUpstream struct {
	HTTPUpstream
	states       []string
	continuation string
	streamEnds   bool
}

func (u *scheduledProbeUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.states = append(u.states, req.Header.Get(openAICodexTurnStateHeader))
	state := "first"
	body := `data: {"type":"response.completed"}`
	if len(u.states) > 1 {
		state = u.continuation
		if !u.streamEnds {
			body = `data: {"type":"response.incomplete"}`
		}
	}
	h := make(http.Header)
	h.Set(openAICodexTurnStateHeader, state)
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestScheduledProbeUsesTwoCompletedShots(t *testing.T) {
	accounts := &stubQuotaAccountRepo{accounts: map[int64]*Account{7: {
		ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive,
		Credentials: map[string]any{"access_token": "fixture"},
	}}}
	plan := &ScheduledTestPlan{Enabled: true, AccountID: 7, DisableOnDegraded: true,
		ModelID: OpenAICodexStateProbeDefaultModel, MaxResults: 50,
		PelicanConfig: &PelicanTestConfig{QuestionKind: OpenAICodexStateProbeQuestionKind, ParallelCount: 1},
	}
	for _, tc := range []struct {
		name, continuation string
		complete, disable  bool
	}{
		{"replacement", "new", true, true},
		{"unchanged", "first", true, false},
		{"absent", "", true, false},
		{"interrupted", "new", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &scheduledProbeUpstream{continuation: tc.continuation, streamEnds: tc.complete}
			svc := &AccountTestService{accountRepo: accounts,
				openaiGatewayService: &OpenAIGatewayService{httpUpstream: upstream, accountRepo: accounts},
			}
			results, err := svc.RunIntelligencePlan(context.Background(), plan)
			require.NoError(t, err)
			require.Len(t, results, 1)
			require.Equal(t, []string{"", "first"}, upstream.states)
			require.Equal(t, tc.disable, shouldDisableDegradedAccount(plan, results[0]))
		})
	}
}

func TestScheduledProbeRequiresExplicitDegradation(t *testing.T) {
	probe := &PelicanTestConfig{QuestionKind: OpenAICodexStateProbeQuestionKind, ParallelCount: 1}
	plan := &ScheduledTestPlan{Enabled: true, PelicanConfig: probe}
	result := &ScheduledTestResult{Status: "failed", ErrorMessage: "state_degraded", PelicanConfig: probe}
	require.False(t, shouldDisableDegradedAccount(plan, result), "old plans are observation-only")
	plan.DisableOnDegraded = true
	require.True(t, shouldDisableDegradedAccount(plan, result))
	for _, msg := range []string{"", "state_probe_inconclusive: no_ticket", "context deadline exceeded", "state_degraded: busy"} {
		result.ErrorMessage = msg
		require.False(t, shouldDisableDegradedAccount(plan, result))
	}
	result.ErrorMessage = "state_degraded"
	result.Status = "success"
	require.False(t, shouldDisableDegradedAccount(plan, result))
	result.Status = "failed"
	plan.Enabled = false
	require.False(t, shouldDisableDegradedAccount(plan, result))
	plan.Enabled = true
	for _, cfg := range []*PelicanTestConfig{nil, {QuestionKind: "candy"}, {QuestionKind: "pelican"}} {
		plan.PelicanConfig = cfg
		require.Error(t, validateProbeActions(plan))
		require.False(t, shouldDisableDegradedAccount(plan, result))
	}
}

func TestProbeMinuteIntervalAndLegacyCron(t *testing.T) {
	from := time.Date(2026, 12, 1, 5, 58, 10, 0, time.UTC)
	next, err := computeNextRun("@every 90m", from)
	require.NoError(t, err)
	require.Equal(t, from.Truncate(time.Minute).Add(90*time.Minute), next)
	next, err = computeNextRun("*/30 * * * *", from)
	require.NoError(t, err)
	require.Equal(t, 6, next.Hour())
	require.Zero(t, next.Minute())
	for _, invalid := range []string{"@every 0m", "@every 1.5m", "@every -1m", "@every 99999999999999m", "@every 5s"} {
		_, err := computeNextRun(invalid, from)
		require.Error(t, err)
	}
}

type probeWebhookTransport func(*http.Request) (*http.Response, error)

func (f probeWebhookTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestScheduledProbeWebhook(t *testing.T) {
	for _, bad := range []string{"http://example.org/", "https://localhost/", "https://a.localhost/", "https://127.0.0.1/", "https://[::1]", "https://10.0.0.1", "https://169.254.169.254", "https://user@example.org", "https://example.org/#key"} {
		require.False(t, validProbeWebhookURL(bad), bad)
	}
	target := "https://notify.example.org/hook%2Ftest/?key=private"
	event := &ProbeWebhook{ResultID: 93, PlanID: 15, AccountID: 47, URL: target, Attempt: 1, DetectedAt: time.Now()}
	for _, code := range []int{204, 307, 503} {
		calls := 0
		client := &http.Client{CheckRedirect: probeWebhookClient.CheckRedirect, Transport: probeWebhookTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, http.MethodPost, req.Method)
			require.Equal(t, target, req.URL.String())
			require.Equal(t, "application/json", req.Header.Get("Content-Type"))
			require.Equal(t, "state-degraded-93", req.Header.Get("Idempotency-Key"))
			var data map[string]any
			require.NoError(t, json.NewDecoder(req.Body).Decode(&data))
			require.Equal(t, "account.degraded", data["event"])
			require.Equal(t, float64(47), data["account_id"])
			require.Equal(t, false, data["schedulable"])
			require.Equal(t, "inactive", data["account_status"])
			require.NotContains(t, data, "URL")
			require.NotContains(t, data, "webhook_url")
			return &http.Response{StatusCode: code, Body: io.NopCloser(http.NoBody), Header: http.Header{"Location": {"https://other.example.org/"}}}, nil
		})}
		require.Equal(t, code == 204, sendProbeWebhook(context.Background(), client, event))
		require.Equal(t, 1, calls)
	}
}
