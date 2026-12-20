package main

// NetworkEvent represents a single observed network telemetry event or behavioral anomaly
// collected from flow sensors, DNS resolvers, firewall logs, or NDR baselines.
type NetworkEvent struct {
	ID            string `json:"id"`
	Seq           int    `json:"seq"`
	Timestamp     string `json:"timestamp"`
	OffsetSec     int    `json:"offsetSec"`
	Category      string `json:"category"` // baseline, port_scan, exploit, rogue_dns, payload_download, behavior_shift, exfiltration
	SourceIP      string `json:"sourceIp"`
	SourceName    string `json:"sourceName"`
	DestIP        string `json:"destIp"`
	DestName      string `json:"destName"`
	DestPort      int    `json:"destPort"`
	Protocol      string `json:"protocol"`
	Summary       string `json:"summary"`
	Detail        string `json:"detail"`
	BytesOut      int64  `json:"bytesOut"`
	BaselineBytes int64  `json:"baselineBytes"`
	IsAnomaly     bool   `json:"isAnomaly"`
	AnomalyScore  int    `json:"anomalyScore"` // 0-100
	AnomalyReason string `json:"anomalyReason,omitempty"`
	StageHint     string `json:"stageHint"` // baseline, recon, initial_dns, delivery, behavior_shift, exfiltration
	IOC           string `json:"ioc,omitempty"`
	IOCType       string `json:"iocType,omitempty"`
}

// TargetAsset describes the primary monitored device or host involved in the attack.
type TargetAsset struct {
	ID              string `json:"id"`
	Hostname        string `json:"hostname"`
	IP              string `json:"ip"`
	Role            string `json:"role"`
	Subnet          string `json:"subnet"`
	BaselineProfile string `json:"baselineProfile"`
	BaselineBytesPS int64  `json:"baselineBytesPerMin"`
}

// ScenarioInput is the payload fed into the yaaf-common-wf kill-chain correlation workflow.
type ScenarioInput struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Subtitle    string         `json:"subtitle"`
	Description string         `json:"description"`
	Severity    string         `json:"severity"`
	Target      TargetAsset    `json:"target"`
	Events      []NetworkEvent `json:"events"`
}

// ScenarioSummary is a lightweight catalog item returned by GET /api/scenarios.
type ScenarioSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Subtitle    string `json:"subtitle"`
	Description string `json:"description"`
	Severity    string `json:"severity"`
	TargetName  string `json:"targetName"`
	TargetIP    string `json:"targetIp"`
	EventCount  int    `json:"eventCount"`
}

// TopologyNode represents an entity node in the SVG attack kill-chain topology graph.
type TopologyNode struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	Sublabel string  `json:"sublabel"`
	Kind     string  `json:"kind"`   // attacker, target, dns, dropper, peer, c2
	Status   string  `json:"status"` // normal, scanned, compromised, rogue, malicious, exfiltrating, active
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	StageID  string  `json:"stageId"`
	ActiveAt int     `json:"activeAt"` // minimum event seq when node becomes active in attack
}

// TopologyEdge represents a causal/traffic connection in the SVG attack kill-chain topology graph.
type TopologyEdge struct {
	ID         string `json:"id"`
	Order      int    `json:"order"`
	From       string `json:"from"`
	To         string `json:"to"`
	Label      string `json:"label"`
	Protocol   string `json:"protocol"`
	Volume     string `json:"volume,omitempty"`
	StageID    string `json:"stageId"`
	ActiveAt   int    `json:"activeAt"`
	Severity   string `json:"severity"` // info, medium, high, critical
	Bidirect   bool   `json:"bidirect,omitempty"`
	CurvedSide string `json:"curvedSide,omitempty"` // up, down, straight
}

// IOCItem captures an extracted Indicator of Compromise attributed to a stage.
type IOCItem struct {
	Type     string `json:"type"` // ip, domain, url, hash, port, behavior
	Value    string `json:"value"`
	StageID  string `json:"stageId"`
	Context  string `json:"context"`
	FirstSeq int    `json:"firstSeq"`
}

// KillChainStage represents one synthesized phase of the evolving cyber kill chain.
type KillChainStage struct {
	ID             string    `json:"id"`
	Order          int       `json:"order"`
	Name           string    `json:"name"`
	ShortName      string    `json:"shortName"`
	MitreTactic    string    `json:"mitreTactic"`
	MitreTechnique string    `json:"mitreTechnique"`
	Active         bool      `json:"active"`
	Severity       string    `json:"severity"` // none, low, medium, high, critical
	Confidence     int       `json:"confidence"`
	StartSeq       int       `json:"startSeq"`
	EndSeq         int       `json:"endSeq"`
	FirstSeen      string    `json:"firstSeen"`
	LastSeen       string    `json:"lastSeen"`
	Narrative      string    `json:"narrative"`
	CausalLink     string    `json:"causalLink"`
	BehaviorDelta  string    `json:"behaviorDelta"`
	Recommendation string    `json:"recommendation"`
	EventIDs       []string  `json:"eventIds"`
	IOCs           []IOCItem `json:"iocs"`
}

// TelemetryPoint represents a chronological sample used in the behavioral baseline vs observed chart.
type TelemetryPoint struct {
	Seq           int    `json:"seq"`
	Timestamp     string `json:"timestamp"`
	BaselineBytes int64  `json:"baselineBytes"`
	ObservedBytes int64  `json:"observedBytes"`
	AnomalyScore  int    `json:"anomalyScore"`
	StageID       string `json:"stageId"`
	Label         string `json:"label"`
	IsAnomaly     bool   `json:"isAnomaly"`
}

// WorkflowTraceStep summarizes one executed step of the yaaf-common-wf workflow run.
type WorkflowTraceStep struct {
	StepID     string `json:"stepId"`
	StepName   string `json:"stepName"`
	StepType   string `json:"stepType"`
	Branch     string `json:"branch,omitempty"`
	Task       string `json:"task,omitempty"`
	Status     string `json:"status"`
	DurationMs int64  `json:"durationMs"`
}

// AttackSynopsis is the full output returned by the correlation workflow to power the UI.
type AttackSynopsis struct {
	ScenarioID         string              `json:"scenarioId"`
	ScenarioName       string              `json:"scenarioName"`
	Subtitle           string              `json:"subtitle"`
	Target             TargetAsset         `json:"target"`
	MaxSeq             int                 `json:"maxSeq"`
	TotalScenarioSeq   int                 `json:"totalScenarioSeq"`
	RiskScore          int                 `json:"riskScore"`
	RiskLevel          string              `json:"riskLevel"`
	Confidence         int                 `json:"confidence"`
	ActiveStageCount   int                 `json:"activeStageCount"`
	TotalStages        int                 `json:"totalStages"`
	AnomalyCount       int                 `json:"anomalyCount"`
	ExfiltratedBytes   int64               `json:"exfiltratedBytes"`
	ExecutiveSummary   string              `json:"executiveSummary"`
	CausalChain        []string            `json:"causalChain"`
	Stages             []KillChainStage    `json:"stages"`
	Nodes              []TopologyNode      `json:"nodes"`
	Edges              []TopologyEdge      `json:"edges"`
	Events             []NetworkEvent      `json:"events"`
	Telemetry          []TelemetryPoint    `json:"telemetry"`
	AllIOCs            []IOCItem           `json:"allIocs"`
	WorkflowInstanceID string              `json:"workflowInstanceId"`
	WorkflowStatus     string              `json:"workflowStatus"`
	WorkflowSteps      []WorkflowTraceStep `json:"workflowSteps"`
}
