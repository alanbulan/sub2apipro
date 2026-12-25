package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

type ProbeWebhook struct {
	ResultID   int64     `json:"result_id"`
	PlanID     int64     `json:"plan_id"`
	AccountID  int64     `json:"account_id"`
	DetectedAt time.Time `json:"detected_at"`
	URL        string    `json:"-"`
	Attempt    int       `json:"-"`
}

func validateProbeActions(plan *ScheduledTestPlan) error {
	plan.DegradedWebhookURL = strings.TrimSpace(plan.DegradedWebhookURL)
	if plan.DisableOnDegraded && (plan.PelicanConfig == nil || plan.PelicanConfig.QuestionKind != OpenAICodexStateProbeQuestionKind) {
		return errors.New("automatic deactivation requires a scheduled state probe")
	}
	if plan.DegradedWebhookURL == "" {
		return nil
	}
	if !plan.DisableOnDegraded {
		return errors.New("degradation webhook requires automatic deactivation")
	}
	if !validProbeWebhookURL(plan.DegradedWebhookURL) {
		return errors.New("webhook must be a public HTTPS URL without user information or a fragment")
	}
	return nil
}

func validProbeWebhookURL(raw string) bool {
	if len(raw) > 2048 {
		return false
	}
	if _, err := urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{}); err != nil {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" || strings.Contains(u.Hostname(), "%") {
		return false
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsGlobalUnicast() && !isPrivateIP(ip)
	}
	return strings.Contains(host, ".") && !isBlockedHostname(host) && !urlvalidator.IsBlockedHost(host)
}

// The monitor transport validates the resolved address at dial time. Never
// forward the POST (or a URL containing a webhook key) across redirects.
var probeWebhookClient = func() *http.Client {
	client := newSSRFSafeHTTPClient(5 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}()

func sendProbeWebhook(ctx context.Context, client *http.Client, event *ProbeWebhook) bool {
	if !validProbeWebhookURL(event.URL) {
		return false
	}
	eventID := fmt.Sprintf("state-degraded-%d", event.ResultID)
	payload, err := json.Marshal(struct {
		*ProbeWebhook
		Event         string `json:"event"`
		EventID       string `json:"event_id"`
		Verdict       string `json:"verdict"`
		AccountStatus string `json:"account_status"`
		Schedulable   bool   `json:"schedulable"`
	}{event, "account.degraded", eventID, "degraded", "inactive", false})
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, event.URL, bytes.NewReader(payload))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", eventID)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func (s *ScheduledTestRunnerService) deliverProbeWebhook(ctx context.Context, id int64) bool {
	event, err := s.planRepo.ClaimProbeWebhook(ctx, id)
	if err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "probe webhook claim failed: %v", err)
		return false
	}
	if event == nil {
		return false
	}
	sent := sendProbeWebhook(ctx, probeWebhookClient, event)
	if !sent {
		logger.LegacyPrintf("service.scheduled_test_runner", "probe webhook result=%d attempt=%d failed", event.ResultID, event.Attempt)
	}
	if err := s.planRepo.FinishProbeWebhook(ctx, event, sent); err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "probe webhook result=%d receipt failed: %v", event.ResultID, err)
	}
	return true
}

func (s *ScheduledTestRunnerService) saveScheduledResult(ctx context.Context, plan *ScheduledTestPlan, result *ScheduledTestResult) error {
	if shouldDisableDegradedAccount(plan, result) {
		id, err := s.planRepo.DisableForDegradedProbe(ctx, plan, result)
		if err != nil {
			return err
		}
		if id != 0 {
			if plan.DegradedWebhookURL != "" {
				s.deliverProbeWebhook(ctx, id)
			}
			return s.scheduledSvc.resultRepo.PruneOldResults(ctx, plan.ID, plan.MaxResults)
		}
	}
	return s.scheduledSvc.SaveResult(ctx, plan.ID, plan.MaxResults, result)
}

func shouldDisableDegradedAccount(plan *ScheduledTestPlan, result *ScheduledTestResult) bool {
	return plan.Enabled && plan.DisableOnDegraded && plan.PelicanConfig != nil &&
		plan.PelicanConfig.QuestionKind == OpenAICodexStateProbeQuestionKind &&
		result.PelicanConfig != nil && result.PelicanConfig.QuestionKind == OpenAICodexStateProbeQuestionKind &&
		result.Status == "failed" && result.ErrorMessage == "state_degraded"
}
