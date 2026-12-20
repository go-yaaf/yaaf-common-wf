package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCorrelatorFullAndPrefixKillChains(t *testing.T) {
	corr, err := NewCorrelator()
	require.NoError(t, err)
	defer func() { _ = corr.Close() }()

	// 1. Default IoT/Edge scenario full progression:
	// Port Scan -> Rogue DNS -> Malware Download -> Behavior Shift -> Data Exfiltration.
	iotScenario, ok := FindScenario("iot-portscan-exfil")
	require.True(t, ok)

	full, err := corr.Analyze(context.Background(), iotScenario)
	require.NoError(t, err)
	require.Equal(t, 5, full.ActiveStageCount)
	require.Equal(t, 5, full.TotalStages)
	require.Equal(t, "CRITICAL", full.RiskLevel)
	require.GreaterOrEqual(t, full.RiskScore, 90)
	require.Greater(t, full.ExfiltratedBytes, int64(100_000_000))
	require.NotEmpty(t, full.WorkflowInstanceID)
	require.Equal(t, "COMPLETED", full.WorkflowStatus)
	require.GreaterOrEqual(t, len(full.WorkflowSteps), 9)
	require.GreaterOrEqual(t, len(full.Nodes), 5)
	require.GreaterOrEqual(t, len(full.Edges), 5)
	require.NotEmpty(t, full.AllIOCs)

	// 2. Prefix slice (events <= 5): only Stage 1 (Recon/Port Scan) should be active.
	prefix := iotScenario
	prefix.Events = iotScenario.Events[:5]
	early, err := corr.Analyze(context.Background(), prefix)
	require.NoError(t, err)
	require.Equal(t, 1, early.ActiveStageCount)
	require.True(t, early.Stages[0].Active)
	require.False(t, early.Stages[1].Active)
	require.Zero(t, early.ExfiltratedBytes)

	// 3. Workstation C2 & SQL dump exfiltration scenario.
	wsScenario, ok := FindScenario("workstation-c2-exfil")
	require.True(t, ok)
	wsRes, err := corr.Analyze(context.Background(), wsScenario)
	require.NoError(t, err)
	require.Equal(t, 5, wsRes.ActiveStageCount)
	require.Greater(t, wsRes.ExfiltratedBytes, int64(50_000_000))

	// 4. Contained reconnaissance scenario: only Stage 1 should trigger.
	contained, ok := FindScenario("contained-portscan")
	require.True(t, ok)
	containedRes, err := corr.Analyze(context.Background(), contained)
	require.NoError(t, err)
	require.Equal(t, 1, containedRes.ActiveStageCount)
	require.Equal(t, 0, int(containedRes.ExfiltratedBytes))
	require.NotEqual(t, "CRITICAL", containedRes.RiskLevel)
}

func TestSynopsisHTTPHandlers(t *testing.T) {
	corr, err := NewCorrelator()
	require.NoError(t, err)
	defer func() { _ = corr.Close() }()

	handler := NewServerHandler(corr)

	// GET / -> serves embedded HTML page.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "Cyber Attack Kill-Chain Synopsis")

	// GET /api/scenarios -> returns all 3 built-in scenarios.
	req = httptest.NewRequest(http.MethodGet, "/api/scenarios", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var list []ScenarioSummary
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list, 3)

	// GET /api/scenarios/iot-portscan-exfil/synopsis?maxSeq=8 -> recon + rogue DNS active, delivery/shift/exfil inactive.
	req = httptest.NewRequest(http.MethodGet, "/api/scenarios/iot-portscan-exfil/synopsis?maxSeq=8", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var syn AttackSynopsis
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &syn))
	require.Equal(t, 8, syn.MaxSeq)
	require.Equal(t, 16, syn.TotalScenarioSeq)
	require.Equal(t, 2, syn.ActiveStageCount)

	// GET unknown scenario -> 404.
	req = httptest.NewRequest(http.MethodGet, "/api/scenarios/missing/synopsis", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)

	// POST /api/analyze -> accepts custom telemetry JSON and correlates kill chain.
	custom := ScenarioInput{
		ID:   "custom-1",
		Name: "Custom Test",
		Target: TargetAsset{
			Hostname:        "edge-box-99",
			IP:              "10.50.1.99",
			BaselineBytesPS: 10000,
		},
		Events: []NetworkEvent{
			{
				ID:           "c1",
				Seq:          1,
				Timestamp:    "10:00:00",
				Category:     "port_scan",
				SourceIP:     "203.0.113.10",
				SourceName:   "Scanner",
				DestIP:       "10.50.1.99",
				DestName:     "edge-box-99",
				DestPort:     2323,
				Protocol:     "TCP SYN",
				Summary:      "Port 2323 discovered",
				BytesOut:     12000,
				IsAnomaly:    true,
				AnomalyScore: 70,
				StageHint:    "recon",
				IOC:          "203.0.113.10",
				IOCType:      "ip",
			},
		},
	}
	body, err := json.Marshal(custom)
	require.NoError(t, err)
	req = httptest.NewRequest(http.MethodPost, "/api/analyze", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var customOut AttackSynopsis
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &customOut))
	require.Equal(t, 1, customOut.ActiveStageCount)
	require.Equal(t, "edge-box-99", customOut.Target.Hostname)
}
