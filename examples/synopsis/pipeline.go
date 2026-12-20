package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/go-yaaf/yaaf-common/database"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

const correlatorWorkflowID = "kill-chain-correlator"

// Correlator runs a yaaf-common-wf parallel fork/join workflow that transforms raw
// network traffic events and anomalies into an evolving cybersecurity kill-chain synopsis.
type Correlator struct {
	db     database.IDatabase
	engine *workflow.Engine
}

type ingestedTelemetry struct {
	Scenario         ScenarioInput    `json:"scenario"`
	Events           []NetworkEvent   `json:"events"`
	Telemetry        []TelemetryPoint `json:"telemetry"`
	MaxSeq           int              `json:"maxSeq"`
	TotalScenarioSeq int              `json:"totalScenarioSeq"`
	AnomalyCount     int              `json:"anomalyCount"`
}

type deliveryBranchResult struct {
	Ingested ingestedTelemetry `json:"ingested"`
	Stages   []KillChainStage  `json:"stages"`
}

type behaviorBranchResult struct {
	Ingested         ingestedTelemetry `json:"ingested"`
	Stages           []KillChainStage  `json:"stages"`
	ExfiltratedBytes int64             `json:"exfiltratedBytes"`
}

// NewCorrelator initializes an in-memory yaaf-common-wf store, registers the kill-chain
// correlation tasks, and persists the workflow definition.
func NewCorrelator() (*Correlator, error) {
	db, err := database.NewInMemoryDatabase()
	if err != nil {
		return nil, fmt.Errorf("create in-memory db: %w", err)
	}
	store, err := yaafdb.NewStore(db)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create workflow store: %w", err)
	}
	if err := store.InitDDL(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init workflow ddl: %w", err)
	}

	reg := registerCorrelationTasks()

	def, err := workflow.NewBuilder(correlatorWorkflowID, "Cyber Kill-Chain Synopsis Correlator").
		Version("1.0").
		Description("Correlates raw network events and behavioral anomalies in parallel into an evolving cyber attack kill-chain synopsis.").
		Context("pipeline", "network-kill-chain-synopsis").
		AddInitial("start", model.TriggerTypeCodes.MANUAL, workflow.WithStepName("Telemetry Trigger")).
		AddTask("ingest-telemetry", "telemetry.ingest", workflow.WithStepName("Ingest & Baseline Telemetry")).
		AddFork("correlate-fork", workflow.WithStepName("Parallel Signal Fork")).
		AddTask("detect-recon", "killchain.detectRecon", workflow.WithStepName("Detect Port Scan Recon")).
		AddTask("correlate-delivery", "killchain.correlateDelivery", workflow.WithStepName("Correlate Rogue DNS & Malware Delivery")).
		AddTask("detect-behavior-shift", "killchain.detectBehaviorShift", workflow.WithStepName("Detect Behavioral Baseline Shift")).
		AddTask("correlate-exfil", "killchain.correlateExfiltration", workflow.WithStepName("Correlate Actor Data Exfiltration")).
		AddJoin("correlate-join", workflow.WithStepName("Join Kill-Chain Signals")).
		AddTask("synthesize-synopsis", "killchain.synthesizeSynopsis", workflow.WithStepName("Synthesize Attack Topology & Narrative")).
		AddTask("score-risk", "killchain.scoreRisk", workflow.WithStepName("Compute Kill-Chain Risk Score")).
		AddFinal("end", workflow.WithStepName("Synopsis Ready")).
		Chain("start", "ingest-telemetry", "correlate-fork").
		Connect("correlate-fork", "detect-recon").
		Connect("correlate-fork", "detect-behavior-shift").
		Chain("detect-recon", "correlate-delivery", "correlate-join").
		Chain("detect-behavior-shift", "correlate-exfil", "correlate-join").
		Chain("correlate-join", "synthesize-synopsis", "score-risk", "end").
		Build()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("build correlation workflow: %w", err)
	}

	engine, err := workflow.NewEngine(reg, store)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create workflow engine: %w", err)
	}
	if err := engine.SaveDefinition(context.Background(), def); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("save correlation workflow: %w", err)
	}

	return &Correlator{db: db, engine: engine}, nil
}

// Close releases underlying workflow store resources.
func (c *Correlator) Close() error {
	if c == nil || c.db == nil {
		return nil
	}
	return c.db.Close()
}

// Analyze executes the kill-chain correlation workflow on a scenario (or event prefix)
// and returns the generated AttackSynopsis along with the underlying workflow step trace.
func (c *Correlator) Analyze(ctx context.Context, input ScenarioInput) (*AttackSynopsis, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("marshal scenario input: %w", err)
	}

	inst, err := c.engine.RunByID(ctx, correlatorWorkflowID, raw)
	if err != nil {
		return nil, fmt.Errorf("run correlation workflow: %w", err)
	}

	var synopsis AttackSynopsis
	if err := json.Unmarshal(inst.Output, &synopsis); err != nil {
		return nil, fmt.Errorf("unmarshal synopsis output: %w", err)
	}

	synopsis.WorkflowInstanceID = inst.Id
	synopsis.WorkflowStatus = model.WorkflowStatusCodes.String(inst.Status)
	synopsis.WorkflowSteps = make([]WorkflowTraceStep, 0, len(inst.Steps))
	for _, s := range inst.Steps {
		synopsis.WorkflowSteps = append(synopsis.WorkflowSteps, WorkflowTraceStep{
			StepID:     s.StepId,
			StepName:   s.StepName,
			StepType:   model.StepTypeCodes.String(s.StepType),
			Branch:     s.Branch,
			Task:       s.Task,
			Status:     model.WorkflowStatusCodes.String(s.Status),
			DurationMs: s.DurationMs,
		})
	}

	return &synopsis, nil
}

func registerCorrelationTasks() *workflow.TaskRegistry {
	reg := workflow.NewTaskRegistry()

	reg.MustRegister("telemetry.ingest", workflow.TypedTask(func(ctx context.Context, in ScenarioInput) (ingestedTelemetry, error) {
		events := append([]NetworkEvent(nil), in.Events...)
		sort.SliceStable(events, func(i, j int) bool {
			return events[i].Seq < events[j].Seq
		})

		telemetry := make([]TelemetryPoint, 0, len(events))
		anomalyCount := 0
		maxSeq := 0
		for _, ev := range events {
			if ev.Seq > maxSeq {
				maxSeq = ev.Seq
			}
			if ev.IsAnomaly {
				anomalyCount++
			}
			stageID := ev.StageHint
			if stageID == "" {
				stageID = inferStageHint(ev.Category)
			}
			baseline := ev.BaselineBytes
			if baseline == 0 {
				baseline = in.Target.BaselineBytesPS
			}
			telemetry = append(telemetry, TelemetryPoint{
				Seq:           ev.Seq,
				Timestamp:     ev.Timestamp,
				BaselineBytes: baseline,
				ObservedBytes: ev.BytesOut,
				AnomalyScore:  ev.AnomalyScore,
				StageID:       stageID,
				Label:         ev.Summary,
				IsAnomaly:     ev.IsAnomaly,
			})
		}

		workflow.SetVar(ctx, "targetHost", in.Target.Hostname)
		workflow.SetVar(ctx, "eventCount", len(events))
		workflow.SetVar(ctx, "anomalyCount", anomalyCount)

		return ingestedTelemetry{
			Scenario:         in,
			Events:           events,
			Telemetry:        telemetry,
			MaxSeq:           maxSeq,
			TotalScenarioSeq: maxSeq,
			AnomalyCount:     anomalyCount,
		}, nil
	}))

	reg.MustRegister("killchain.detectRecon", workflow.TypedTask(func(ctx context.Context, in ingestedTelemetry) (deliveryBranchResult, error) {
		reconStage := buildReconStage(in.Scenario.Target, filterEvents(in.Events, "recon", "port_scan"))
		workflow.SetVar(ctx, "reconDetected", reconStage.Active)
		return deliveryBranchResult{
			Ingested: in,
			Stages:   []KillChainStage{reconStage},
		}, nil
	}))

	reg.MustRegister("killchain.correlateDelivery", workflow.TypedTask(func(ctx context.Context, in deliveryBranchResult) (deliveryBranchResult, error) {
		reconActive := len(in.Stages) > 0 && in.Stages[0].Active
		dnsStage := buildRogueDNSStage(in.Ingested.Scenario.Target, filterEvents(in.Ingested.Events, "initial_dns", "exploit", "rogue_dns"), reconActive)
		deliveryStage := buildDeliveryStage(in.Ingested.Scenario.Target, filterEvents(in.Ingested.Events, "delivery", "payload_download"), dnsStage.Active)
		workflow.SetVar(ctx, "rogueDnsDetected", dnsStage.Active)
		workflow.SetVar(ctx, "payloadDelivered", deliveryStage.Active)

		stages := append([]KillChainStage(nil), in.Stages...)
		stages = append(stages, dnsStage, deliveryStage)
		return deliveryBranchResult{
			Ingested: in.Ingested,
			Stages:   stages,
		}, nil
	}))

	reg.MustRegister("killchain.detectBehaviorShift", workflow.TypedTask(func(ctx context.Context, in ingestedTelemetry) (behaviorBranchResult, error) {
		hasPriorCompromise := len(filterEvents(in.Events, "delivery", "payload_download")) > 0 ||
			len(filterEvents(in.Events, "initial_dns", "rogue_dns")) > 0
		shiftStage := buildBehaviorShiftStage(in.Scenario.Target, filterEvents(in.Events, "behavior_shift"), hasPriorCompromise)
		workflow.SetVar(ctx, "behaviorShiftDetected", shiftStage.Active)
		return behaviorBranchResult{
			Ingested: in,
			Stages:   []KillChainStage{shiftStage},
		}, nil
	}))

	reg.MustRegister("killchain.correlateExfiltration", workflow.TypedTask(func(ctx context.Context, in behaviorBranchResult) (behaviorBranchResult, error) {
		shiftActive := len(in.Stages) > 0 && in.Stages[0].Active
		exfilEvents := filterEvents(in.Ingested.Events, "exfiltration")
		exfilStage, totalBytes := buildExfiltrationStage(in.Ingested.Scenario.Target, exfilEvents, shiftActive)
		workflow.SetVar(ctx, "exfiltratedBytes", totalBytes)

		stages := append([]KillChainStage(nil), in.Stages...)
		stages = append(stages, exfilStage)
		return behaviorBranchResult{
			Ingested:         in.Ingested,
			Stages:           stages,
			ExfiltratedBytes: totalBytes,
		}, nil
	}))

	// Join output keys match the arriving step IDs ("correlate-delivery" and "correlate-exfil").
	reg.MustRegister("killchain.synthesizeSynopsis", func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
		var joined map[string]json.RawMessage
		if err := json.Unmarshal(raw, &joined); err != nil {
			return nil, fmt.Errorf("unmarshal join payload: %w", err)
		}

		var deliveryRes deliveryBranchResult
		if b, ok := joined["correlate-delivery"]; ok {
			if err := json.Unmarshal(b, &deliveryRes); err != nil {
				return nil, fmt.Errorf("unmarshal delivery branch: %w", err)
			}
		}

		var behaviorRes behaviorBranchResult
		if b, ok := joined["correlate-exfil"]; ok {
			if err := json.Unmarshal(b, &behaviorRes); err != nil {
				return nil, fmt.Errorf("unmarshal behavior branch: %w", err)
			}
		}

		ing := deliveryRes.Ingested
		if len(ing.Events) == 0 {
			ing = behaviorRes.Ingested
		}

		stageMap := make(map[string]KillChainStage, 5)
		for _, st := range deliveryRes.Stages {
			stageMap[st.ID] = st
		}
		for _, st := range behaviorRes.Stages {
			stageMap[st.ID] = st
		}

		orderedIDs := []string{"recon", "initial_dns", "delivery", "behavior_shift", "exfiltration"}
		stages := make([]KillChainStage, 0, len(orderedIDs))
		activeCount := 0
		causalChain := make([]string, 0, len(orderedIDs))
		for _, id := range orderedIDs {
			st, ok := stageMap[id]
			if !ok {
				continue
			}
			if st.Active {
				activeCount++
				causalChain = append(causalChain, st.ShortName)
			}
			stages = append(stages, st)
		}

		nodes, edges := buildTopologyGraph(ing.Scenario.Target, ing.Events, stages)
		allIOCs := collectIOCs(stages)
		summary := buildExecutiveSummary(ing.Scenario.Target, stages, activeCount, ing.AnomalyCount, behaviorRes.ExfiltratedBytes)

		out := AttackSynopsis{
			ScenarioID:       ing.Scenario.ID,
			ScenarioName:     ing.Scenario.Name,
			Subtitle:         ing.Scenario.Subtitle,
			Target:           ing.Scenario.Target,
			MaxSeq:           ing.MaxSeq,
			TotalScenarioSeq: ing.TotalScenarioSeq,
			ActiveStageCount: activeCount,
			TotalStages:      len(stages),
			AnomalyCount:     ing.AnomalyCount,
			ExfiltratedBytes: behaviorRes.ExfiltratedBytes,
			ExecutiveSummary: summary,
			CausalChain:      causalChain,
			Stages:           stages,
			Nodes:            nodes,
			Edges:            edges,
			Events:           ing.Events,
			Telemetry:        ing.Telemetry,
			AllIOCs:          allIOCs,
		}
		return json.Marshal(out)
	})

	reg.MustRegister("killchain.scoreRisk", workflow.TypedTask(func(ctx context.Context, in AttackSynopsis) (AttackSynopsis, error) {
		maxAnomaly := 0
		for _, ev := range in.Events {
			if ev.AnomalyScore > maxAnomaly {
				maxAnomaly = ev.AnomalyScore
			}
		}

		score := in.ActiveStageCount * 15
		if maxAnomaly > 0 {
			score += maxAnomaly / 4
		}
		if in.ExfiltratedBytes > 0 {
			score += 10
		}
		if score > 99 {
			score = 99
		}
		if in.ActiveStageCount == 0 && maxAnomaly == 0 {
			score = 8
		}

		confidence := 0
		if in.ActiveStageCount > 0 {
			sum := 0
			for _, st := range in.Stages {
				if st.Active {
					sum += st.Confidence
				}
			}
			confidence = sum / in.ActiveStageCount
		} else {
			confidence = 95
		}

		in.RiskScore = score
		in.RiskLevel = riskLevelFromScore(score)
		in.Confidence = confidence
		workflow.SetVar(ctx, "riskScore", in.RiskScore)
		workflow.SetVar(ctx, "riskLevel", in.RiskLevel)
		return in, nil
	}))

	return reg
}

func inferStageHint(category string) string {
	switch category {
	case "port_scan":
		return "recon"
	case "exploit", "rogue_dns":
		return "initial_dns"
	case "payload_download":
		return "delivery"
	case "behavior_shift":
		return "behavior_shift"
	case "exfiltration":
		return "exfiltration"
	default:
		return "baseline"
	}
}

func filterEvents(events []NetworkEvent, hintOrCats ...string) []NetworkEvent {
	set := make(map[string]struct{}, len(hintOrCats))
	for _, k := range hintOrCats {
		set[k] = struct{}{}
	}
	var out []NetworkEvent
	for _, ev := range events {
		if _, ok := set[ev.StageHint]; ok {
			out = append(out, ev)
			continue
		}
		if _, ok := set[ev.Category]; ok {
			out = append(out, ev)
		}
	}
	return out
}

func extractStageMeta(events []NetworkEvent, stageID string) (startSeq, endSeq int, firstSeen, lastSeen string, ids []string, iocs []IOCItem) {
	seen := make(map[string]struct{})
	for i, ev := range events {
		if i == 0 {
			startSeq = ev.Seq
			firstSeen = ev.Timestamp
		}
		endSeq = ev.Seq
		lastSeen = ev.Timestamp
		ids = append(ids, ev.ID)
		if ev.IOC != "" {
			key := ev.IOCType + "|" + ev.IOC
			if _, exists := seen[key]; !exists {
				seen[key] = struct{}{}
				iocs = append(iocs, IOCItem{
					Type:     ev.IOCType,
					Value:    ev.IOC,
					StageID:  stageID,
					Context:  ev.Summary,
					FirstSeq: ev.Seq,
				})
			}
		}
	}
	return startSeq, endSeq, firstSeen, lastSeen, ids, iocs
}

func buildReconStage(target TargetAsset, events []NetworkEvent) KillChainStage {
	st := KillChainStage{
		ID:             "recon",
		Order:          1,
		Name:           "Port Scan & Service Discovery",
		ShortName:      "Port Scan",
		MitreTactic:    "TA0043 Reconnaissance",
		MitreTechnique: "T1046 Network Service Discovery",
		Recommendation: fmt.Sprintf("Block scanner IP at perimeter firewall and close exposed management ports on %s.", target.Hostname),
		EventIDs:       []string{},
		IOCs:           []IOCItem{},
	}
	if len(events) == 0 {
		st.Severity = "none"
		st.Narrative = fmt.Sprintf("No anomalous port scanning observed against %s (%s).", target.Hostname, target.IP)
		st.CausalLink = "Baseline monitoring active."
		st.BehaviorDelta = "0% deviation"
		return st
	}
	startSeq, endSeq, firstSeen, lastSeen, ids, iocs := extractStageMeta(events, st.ID)
	src := events[0].SourceIP
	port := events[0].DestPort
	for _, ev := range events {
		if ev.DestPort > 22 {
			port = ev.DestPort
		}
	}
	st.Active = true
	st.Severity = "medium"
	st.Confidence = 91
	st.StartSeq = startSeq
	st.EndSeq = endSeq
	st.FirstSeen = firstSeen
	st.LastSeen = lastSeen
	st.EventIDs = ids
	st.IOCs = iocs
	st.Narrative = fmt.Sprintf("Scanner %s swept TCP ports on %s (%s) and identified exposed service port %d/tcp.", src, target.Hostname, target.IP, port)
	st.CausalLink = fmt.Sprintf("Open port %d/tcp discovered during automated sweep.", port)
	st.BehaviorDelta = fmt.Sprintf("+%d inbound probe events vs baseline", len(events))
	return st
}

func buildRogueDNSStage(target TargetAsset, events []NetworkEvent, reconActive bool) KillChainStage {
	st := KillChainStage{
		ID:             "initial_dns",
		Order:          2,
		Name:           "Exploit & Illegal DNS Redirect",
		ShortName:      "Rogue DNS",
		MitreTactic:    "TA0001 Initial Access / C2",
		MitreTechnique: "T1071.004 DNS & T1190 Exploit Public-Facing App",
		Recommendation: fmt.Sprintf("Enforce strict egress DNS policy blocking UDP/TCP 53 except internal resolvers; rotate credentials on %s.", target.Hostname),
		EventIDs:       []string{},
		IOCs:           []IOCItem{},
	}
	if len(events) == 0 {
		st.Severity = "none"
		st.Narrative = fmt.Sprintf("%s continues resolving only approved internal corporate DNS records.", target.Hostname)
		st.CausalLink = "Awaiting initial access or DNS policy violation."
		st.BehaviorDelta = "Policy compliant"
		return st
	}
	startSeq, endSeq, firstSeen, lastSeen, ids, iocs := extractStageMeta(events, st.ID)
	st.Active = true
	st.Severity = "high"
	st.Confidence = 94
	if reconActive {
		st.Confidence = 96
	}
	st.StartSeq = startSeq
	st.EndSeq = endSeq
	st.FirstSeen = firstSeen
	st.LastSeen = lastSeen
	st.EventIDs = ids
	st.IOCs = iocs

	dnsServer := "rogue external resolver"
	domain := "suspicious external domain"
	for _, ev := range events {
		if ev.Category == "rogue_dns" && ev.IOCType == "ip" {
			dnsServer = ev.IOC
		}
		if ev.IOCType == "domain" {
			domain = ev.IOC
		}
	}
	st.Narrative = fmt.Sprintf("After gaining access via the exposed port, %s bypassed corporate DNS and queried illegal resolver %s to look up %s.", target.Hostname, dnsServer, domain)
	if reconActive {
		st.CausalLink = "Directly follows open port discovery from Stage 1 Port Scan."
	} else {
		st.CausalLink = "Triggered by unauthorized outbound DNS bypass."
	}
	st.BehaviorDelta = "External unapproved DNS egress (first in 30d)"
	return st
}

func buildDeliveryStage(target TargetAsset, events []NetworkEvent, dnsActive bool) KillChainStage {
	st := KillChainStage{
		ID:             "delivery",
		Order:          3,
		Name:           "Malicious Code Download",
		ShortName:      "Malware Download",
		MitreTactic:    "TA0002 Execution / Ingress Tool Transfer",
		MitreTechnique: "T1105 Ingress Tool Transfer",
		Recommendation: fmt.Sprintf("Sinkhole resolved dropper IP, isolate %s from network, and capture volatile binary artifact for triage.", target.Hostname),
		EventIDs:       []string{},
		IOCs:           []IOCItem{},
	}
	if len(events) == 0 {
		st.Severity = "none"
		st.Narrative = fmt.Sprintf("No unverified executable or payload transfers observed on %s.", target.Hostname)
		st.CausalLink = "No malware delivery observed."
		st.BehaviorDelta = "No binary ingress"
		return st
	}
	startSeq, endSeq, firstSeen, lastSeen, ids, iocs := extractStageMeta(events, st.ID)
	st.Active = true
	st.Severity = "high"
	st.Confidence = 95
	if dnsActive {
		st.Confidence = 98
	}
	st.StartSeq = startSeq
	st.EndSeq = endSeq
	st.FirstSeen = firstSeen
	st.LastSeen = lastSeen
	st.EventIDs = ids
	st.IOCs = iocs

	dropper := events[0].DestIP
	if events[0].IOC != "" {
		dropper = events[0].IOC
	}
	st.Narrative = fmt.Sprintf("Guided by the rogue DNS answer, %s downloaded malicious code (%s) and launched an unauthorized background payload.", target.Hostname, dropper)
	if dnsActive {
		st.CausalLink = "Connected directly to Stage 2 illegal DNS resolution."
	} else {
		st.CausalLink = "Triggered by anomalous outbound binary download."
	}
	st.BehaviorDelta = fmt.Sprintf("Outbound payload fetch (+%d%% over baseline)", percentIncrease(events[0].BytesOut, target.BaselineBytesPS))
	return st
}

func buildBehaviorShiftStage(target TargetAsset, events []NetworkEvent, hasPrior bool) KillChainStage {
	st := KillChainStage{
		ID:             "behavior_shift",
		Order:          4,
		Name:           "Behavioral Pattern Shift",
		ShortName:      "Behavior Shift",
		MitreTactic:    "TA0007 Discovery & TA0009 Collection",
		MitreTechnique: "T1087 Discovery / T1074 Data Staged",
		Recommendation: fmt.Sprintf("Quarantine VLAN segment for %s immediately to halt lateral probing and internal data staging.", target.Hostname),
		EventIDs:       []string{},
		IOCs:           []IOCItem{},
	}
	if len(events) == 0 {
		st.Severity = "none"
		st.Narrative = fmt.Sprintf("%s remains aligned with its normal behavioral baseline (%s).", target.Hostname, target.BaselineProfile)
		st.CausalLink = "Device traffic matches historical profile."
		st.BehaviorDelta = "Within normal variance"
		return st
	}
	startSeq, endSeq, firstSeen, lastSeen, ids, iocs := extractStageMeta(events, st.ID)
	st.Active = true
	st.Severity = "critical"
	st.Confidence = 93
	if hasPrior {
		st.Confidence = 97
	}
	st.StartSeq = startSeq
	st.EndSeq = endSeq
	st.FirstSeen = firstSeen
	st.LastSeen = lastSeen
	st.EventIDs = ids
	st.IOCs = iocs

	maxBytes := int64(0)
	for _, ev := range events {
		if ev.BytesOut > maxBytes {
			maxBytes = ev.BytesOut
		}
	}
	st.Narrative = fmt.Sprintf("Once malicious code ran, %s abandoned its normal baseline profile—probing peer internal hosts, staging internal archives, and initiating an anomalous TLS/JA3 C2 channel.", target.Hostname)
	st.CausalLink = "Malware execution triggered immediate departure from normal device traffic baseline."
	st.BehaviorDelta = fmt.Sprintf("+%d%% traffic & lateral fan-out anomaly", percentIncrease(maxBytes, target.BaselineBytesPS))
	return st
}

func buildExfiltrationStage(target TargetAsset, events []NetworkEvent, shiftActive bool) (KillChainStage, int64) {
	st := KillChainStage{
		ID:             "exfiltration",
		Order:          5,
		Name:           "Data Exfiltration to Actor",
		ShortName:      "Exfiltration",
		MitreTactic:    "TA0010 Exfiltration",
		MitreTechnique: "T1041 Exfiltration Over C2 Channel",
		Recommendation: fmt.Sprintf("Sever active egress flows to actor C2 IP, isolate %s from corporate VLANs, and initiate incident response.", target.Hostname),
		EventIDs:       []string{},
		IOCs:           []IOCItem{},
	}
	if len(events) == 0 {
		st.Severity = "none"
		st.Narrative = fmt.Sprintf("No unauthorized data exfiltration flows detected from %s.", target.Hostname)
		st.CausalLink = "No bulk external egress detected."
		st.BehaviorDelta = "0 B exfiltrated"
		return st, 0
	}
	var totalBytes int64
	for _, ev := range events {
		totalBytes += ev.BytesOut
	}
	startSeq, endSeq, firstSeen, lastSeen, ids, iocs := extractStageMeta(events, st.ID)
	st.Active = true
	st.Severity = "critical"
	st.Confidence = 96
	if shiftActive {
		st.Confidence = 99
	}
	st.StartSeq = startSeq
	st.EndSeq = endSeq
	st.FirstSeen = firstSeen
	st.LastSeen = lastSeen
	st.EventIDs = ids
	st.IOCs = iocs

	dest := fmt.Sprintf("%s:%d", events[0].DestIP, events[0].DestPort)
	st.Narrative = fmt.Sprintf("%s sustained high-volume encrypted transfers totaling %s to external malicious actor %s.", target.Hostname, formatBytes(totalBytes), dest)
	if shiftActive {
		st.CausalLink = "Direct culmination of Stage 4 internal data staging & behavioral anomaly."
	} else {
		st.CausalLink = "Sustained anomalous egress volume to external host."
	}
	st.BehaviorDelta = fmt.Sprintf("%s exfiltrated (%dx baseline)", formatBytes(totalBytes), safeRatio(totalBytes, target.BaselineBytesPS))
	return st, totalBytes
}

func buildTopologyGraph(target TargetAsset, events []NetworkEvent, stages []KillChainStage) ([]TopologyNode, []TopologyEdge) {
	stageActive := make(map[string]bool, len(stages))
	for _, st := range stages {
		stageActive[st.ID] = st.Active
	}

	targetStatus := "normal"
	if stageActive["exfiltration"] {
		targetStatus = "exfiltrating"
	} else if stageActive["behavior_shift"] || stageActive["delivery"] || stageActive["initial_dns"] {
		targetStatus = "compromised"
	} else if stageActive["recon"] {
		targetStatus = "scanned"
	}

	// Deterministic, well-spaced graph coordinates inside a 1000x410 viewBox.
	nodes := []TopologyNode{
		{
			ID:       "target",
			Label:    target.Hostname,
			Sublabel: fmt.Sprintf("%s (%s)", target.IP, target.Subnet),
			Kind:     "target",
			Status:   targetStatus,
			X:        500,
			Y:        205,
			StageID:  "baseline",
			ActiveAt: 1,
		},
	}
	edges := make([]TopologyEdge, 0, 6)

	var reconEv, rogueDNSEv, deliveryEv, peerEv, exfilEv *NetworkEvent
	var exfilBytes int64
	for i := range events {
		ev := &events[i]
		switch ev.Category {
		case "port_scan", "exploit":
			if reconEv == nil || ev.DestPort == 2323 || ev.DestPort == 5985 {
				reconEv = ev
			}
		case "rogue_dns":
			if rogueDNSEv == nil && ev.SourceIP == target.IP {
				rogueDNSEv = ev
			}
		case "payload_download":
			if deliveryEv == nil {
				deliveryEv = ev
			}
		case "behavior_shift":
			if peerEv == nil && ev.DestIP != target.IP && !isPublicIPHint(ev.DestIP) {
				peerEv = ev
			}
		case "exfiltration":
			if exfilEv == nil {
				exfilEv = ev
			}
			exfilBytes += ev.BytesOut
		}
	}

	if reconEv != nil {
		nodes = append(nodes, TopologyNode{
			ID:       "attacker",
			Label:    reconEv.SourceName,
			Sublabel: reconEv.SourceIP,
			Kind:     "attacker",
			Status:   "malicious",
			X:        145,
			Y:        205,
			StageID:  "recon",
			ActiveAt: reconEv.Seq,
		})
		edges = append(edges, TopologyEdge{
			ID:         "edge-recon",
			Order:      1,
			From:       "attacker",
			To:         "target",
			Label:      fmt.Sprintf("Port Scan + Exploit (:%d)", reconEv.DestPort),
			Protocol:   reconEv.Protocol,
			StageID:    "recon",
			ActiveAt:   reconEv.Seq,
			Severity:   "medium",
			CurvedSide: "straight",
		})
	}

	if rogueDNSEv != nil {
		nodes = append(nodes, TopologyNode{
			ID:       "rogue-dns",
			Label:    rogueDNSEv.DestName,
			Sublabel: rogueDNSEv.DestIP + ":53",
			Kind:     "dns",
			Status:   "rogue",
			X:        355,
			Y:        68,
			StageID:  "initial_dns",
			ActiveAt: rogueDNSEv.Seq,
		})
		edges = append(edges, TopologyEdge{
			ID:         "edge-dns",
			Order:      2,
			From:       "target",
			To:         "rogue-dns",
			Label:      "Rogue DNS Query",
			Protocol:   "DNS/UDP",
			StageID:    "initial_dns",
			ActiveAt:   rogueDNSEv.Seq,
			Severity:   "high",
			Bidirect:   true,
			CurvedSide: "up",
		})
	}

	if deliveryEv != nil {
		nodes = append(nodes, TopologyNode{
			ID:       "dropper",
			Label:    deliveryEv.DestName,
			Sublabel: fmt.Sprintf("%s:%d", deliveryEv.DestIP, deliveryEv.DestPort),
			Kind:     "dropper",
			Status:   "malicious",
			X:        655,
			Y:        68,
			StageID:  "delivery",
			ActiveAt: deliveryEv.Seq,
		})
		edges = append(edges, TopologyEdge{
			ID:         "edge-delivery",
			Order:      3,
			From:       "dropper",
			To:         "target",
			Label:      "Malware Payload Pull",
			Protocol:   deliveryEv.Protocol,
			Volume:     formatBytes(deliveryEv.BytesOut),
			StageID:    "delivery",
			ActiveAt:   deliveryEv.Seq,
			Severity:   "high",
			CurvedSide: "up",
		})
	}

	if peerEv != nil {
		nodes = append(nodes, TopologyNode{
			ID:       "internal-peers",
			Label:    peerEv.DestName,
			Sublabel: fmt.Sprintf("%s:%d", peerEv.DestIP, peerEv.DestPort),
			Kind:     "peer",
			Status:   "scanned",
			X:        500,
			Y:        350,
			StageID:  "behavior_shift",
			ActiveAt: peerEv.Seq,
		})
		edges = append(edges, TopologyEdge{
			ID:         "edge-shift",
			Order:      4,
			From:       "target",
			To:         "internal-peers",
			Label:      "Abnormal Lateral Probe & Harvest",
			Protocol:   peerEv.Protocol,
			StageID:    "behavior_shift",
			ActiveAt:   peerEv.Seq,
			Severity:   "critical",
			Bidirect:   true,
			CurvedSide: "down",
		})
	}

	if exfilEv != nil {
		nodes = append(nodes, TopologyNode{
			ID:       "c2-exfil",
			Label:    exfilEv.DestName,
			Sublabel: fmt.Sprintf("%s:%d", exfilEv.DestIP, exfilEv.DestPort),
			Kind:     "c2",
			Status:   "malicious",
			X:        855,
			Y:        205,
			StageID:  "exfiltration",
			ActiveAt: exfilEv.Seq,
		})
		edges = append(edges, TopologyEdge{
			ID:         "edge-exfil",
			Order:      5,
			From:       "target",
			To:         "c2-exfil",
			Label:      "Encrypted Data Exfiltration",
			Protocol:   exfilEv.Protocol,
			Volume:     formatBytes(exfilBytes),
			StageID:    "exfiltration",
			ActiveAt:   exfilEv.Seq,
			Severity:   "critical",
			CurvedSide: "straight",
		})
	}

	return nodes, edges
}

func isPublicIPHint(ip string) bool {
	return !strings.HasPrefix(ip, "10.") &&
		!strings.HasPrefix(ip, "192.168.") &&
		!strings.HasPrefix(ip, "172.16.") &&
		!strings.HasPrefix(ip, "172.22.")
}

func collectIOCs(stages []KillChainStage) []IOCItem {
	var all []IOCItem
	seen := make(map[string]struct{})
	for _, st := range stages {
		for _, item := range st.IOCs {
			key := item.Type + "|" + item.Value
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			all = append(all, item)
		}
	}
	return all
}

func buildExecutiveSummary(target TargetAsset, stages []KillChainStage, activeCount, anomalyCount int, exfilBytes int64) string {
	if activeCount == 0 {
		return fmt.Sprintf("%s (%s) is operating strictly within its expected baseline (%s) with %d anomalies observed.", target.Hostname, target.IP, target.BaselineProfile, anomalyCount)
	}
	var activeNames []string
	for _, st := range stages {
		if st.Active {
			activeNames = append(activeNames, st.ShortName)
		}
	}
	chain := strings.Join(activeNames, " -> ")
	if exfilBytes > 0 {
		return fmt.Sprintf("Multi-stage compromise correlated on %s (%s): %s. Detected %d behavioral/network anomalies culminating in %s of unauthorized outbound data transfer.", target.Hostname, target.IP, chain, anomalyCount, formatBytes(exfilBytes))
	}
	return fmt.Sprintf("Active attack progression detected on %s (%s): %s across %d correlated anomalous events.", target.Hostname, target.IP, chain, anomalyCount)
}

func riskLevelFromScore(score int) string {
	switch {
	case score >= 85:
		return "CRITICAL"
	case score >= 60:
		return "HIGH"
	case score >= 30:
		return "MEDIUM"
	default:
		return "LOW"
	}
}

func percentIncrease(observed, baseline int64) int64 {
	if baseline <= 0 || observed <= baseline {
		return 0
	}
	return ((observed - baseline) * 100) / baseline
}

func safeRatio(total, baseline int64) int64 {
	if baseline <= 0 {
		return 1
	}
	r := total / baseline
	if r < 1 {
		return 1
	}
	return r
}

func formatBytes(b int64) string {
	const kb = 1024
	const mb = 1024 * kb
	switch {
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
