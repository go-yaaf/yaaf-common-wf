(() => {
  'use strict';

  const SVG_NS = 'http://www.w3.org/2000/svg';

  const state = {
    scenarios: [],
    scenarioId: '',
    maxSeq: 0,
    totalSeq: 0,
    selectedStageId: 'recon',
    eventFilter: 'all',
    synopsis: null,
    playing: false,
    timerId: null,
    theme: 'auto', // auto | light | dark
  };

  const els = {
    scenarioSelect: document.getElementById('scenario-select'),
    workflowTraceBtn: document.getElementById('workflow-trace-btn'),
    themeToggleBtn: document.getElementById('theme-toggle-btn'),
    btnReset: document.getElementById('btn-reset'),
    btnPrev: document.getElementById('btn-prev'),
    btnPlay: document.getElementById('btn-play'),
    btnNext: document.getElementById('btn-next'),
    btnFull: document.getElementById('btn-full'),
    seqSlider: document.getElementById('seq-slider'),
    seqReadout: document.getElementById('seq-readout'),
    timestampReadout: document.getElementById('timestamp-readout'),
    speedSelect: document.getElementById('speed-select'),

    kpiTarget: document.getElementById('kpi-target'),
    kpiTargetSub: document.getElementById('kpi-target-sub'),
    kpiRiskScore: document.getElementById('kpi-risk-score'),
    kpiRiskBadge: document.getElementById('kpi-risk-badge'),
    kpiConfidence: document.getElementById('kpi-confidence'),
    kpiStages: document.getElementById('kpi-stages'),
    kpiAnomalies: document.getElementById('kpi-anomalies'),
    kpiEventsTotal: document.getElementById('kpi-events-total'),
    kpiExfil: document.getElementById('kpi-exfil'),

    causalChainPill: document.getElementById('causal-chain-pill'),
    stagesRibbon: document.getElementById('stages-ribbon'),
    topologySvg: document.getElementById('topology-svg'),
    anomalySvg: document.getElementById('anomaly-svg'),
    baselineNote: document.getElementById('baseline-note'),
    executiveSummary: document.getElementById('executive-summary'),
    baselineProfileText: document.getElementById('baseline-profile-text'),

    eventsTbody: document.getElementById('events-tbody'),
    filterButtons: Array.from(document.querySelectorAll('[data-filter]')),

    inspOrderBadge: document.getElementById('insp-order-badge'),
    inspTitle: document.getElementById('insp-title'),
    inspSeverity: document.getElementById('insp-severity'),
    inspTactic: document.getElementById('insp-tactic'),
    inspTechnique: document.getElementById('insp-technique'),
    inspConfidence: document.getElementById('insp-confidence'),
    inspDelta: document.getElementById('insp-delta'),
    inspWindow: document.getElementById('insp-window'),
    inspNarrative: document.getElementById('insp-narrative'),
    inspCausal: document.getElementById('insp-causal'),
    inspIocs: document.getElementById('insp-iocs'),
    inspRecommendation: document.getElementById('insp-recommendation'),
    allIocsList: document.getElementById('all-iocs-list'),

    workflowDialog: document.getElementById('workflow-dialog'),
    wfMetaSubtitle: document.getElementById('wf-meta-subtitle'),
    wfStepsTbody: document.getElementById('wf-steps-tbody'),
  };

  function setupDialogFallbacks() {
    if (!els.workflowDialog) return;

    // Clear stale returnValue as recommended by dialog guidance.
    els.workflowDialog.addEventListener('close', () => {
      els.workflowDialog.returnValue = '';
    });

    // Safari fallback for closedby="any" light dismiss.
    if (!('closedBy' in HTMLDialogElement.prototype)) {
      const outside = (e, dialog) => {
        const r = dialog.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      let pressedOutside = false;
      els.workflowDialog.addEventListener('pointerdown', (e) => {
        pressedOutside = outside(e, els.workflowDialog);
      });
      els.workflowDialog.addEventListener('pointerup', (e) => {
        if (pressedOutside && outside(e, els.workflowDialog)) {
          els.workflowDialog.close();
        }
      });
    }
  }

  function setupThemeToggle() {
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const syncLabel = () => {
      const effectiveDark =
        state.theme === 'dark' || (state.theme === 'auto' && mq.matches);
      els.themeToggleBtn.setAttribute('aria-pressed', String(effectiveDark));
      els.themeToggleBtn.textContent = effectiveDark ? 'Light Mode' : 'Dark Mode';
    };

    mq.addEventListener('change', syncLabel);
    syncLabel();

    els.themeToggleBtn.addEventListener('click', () => {
      const currentlyDark =
        state.theme === 'dark' || (state.theme === 'auto' && mq.matches);
      state.theme = currentlyDark ? 'light' : 'dark';
      document.documentElement.setAttribute('data-theme', state.theme);
      syncLabel();
    });
  }

  function bindEvents() {
    els.scenarioSelect.addEventListener('change', () => {
      stopPlayback();
      loadScenario(els.scenarioSelect.value);
    });

    els.btnReset.addEventListener('click', () => {
      stopPlayback();
      seekToSeq(1);
    });

    els.btnPrev.addEventListener('click', () => {
      stopPlayback();
      seekToSeq(Math.max(1, state.maxSeq - 1));
    });

    els.btnNext.addEventListener('click', () => {
      stopPlayback();
      seekToSeq(Math.min(state.totalSeq, state.maxSeq + 1));
    });

    els.btnFull.addEventListener('click', () => {
      stopPlayback();
      seekToSeq(state.totalSeq);
    });

    els.btnPlay.addEventListener('click', () => {
      if (state.playing) {
        stopPlayback();
      } else {
        startPlayback();
      }
    });

    els.seqSlider.addEventListener('input', () => {
      stopPlayback();
      seekToSeq(Number(els.seqSlider.value));
    });

    els.speedSelect.addEventListener('change', () => {
      if (state.playing) {
        stopPlayback();
        startPlayback();
      }
    });

    for (const btn of els.filterButtons) {
      btn.addEventListener('click', () => {
        state.eventFilter = btn.dataset.filter || 'all';
        for (const other of els.filterButtons) {
          other.classList.toggle('is-active', other === btn);
        }
        renderEventsTable();
      });
    }

    els.workflowTraceBtn.addEventListener('click', () => {
      renderWorkflowTrace();
      els.workflowDialog.showModal();
    });
  }

  async function init() {
    setupDialogFallbacks();
    setupThemeToggle();
    bindEvents();

    const resp = await fetch('/api/scenarios');
    state.scenarios = await resp.json();

    els.scenarioSelect.replaceChildren();
    for (const sc of state.scenarios) {
      const opt = document.createElement('option');
      opt.value = sc.id;
      opt.textContent = sc.name;
      els.scenarioSelect.appendChild(opt);
    }

    if (state.scenarios.length > 0) {
      await loadScenario(state.scenarios[0].id);
    }
  }

  async function loadScenario(id) {
    const meta = state.scenarios.find((s) => s.id === id);
    state.scenarioId = id;
    state.totalSeq = meta ? meta.eventCount : 1;
    state.maxSeq = state.totalSeq;
    els.seqSlider.min = '1';
    els.seqSlider.max = String(state.totalSeq);
    els.seqSlider.value = String(state.maxSeq);
    await fetchAndRenderSynopsis();
  }

  async function seekToSeq(seq) {
    const clamped = Math.max(1, Math.min(state.totalSeq, seq));
    state.maxSeq = clamped;
    els.seqSlider.value = String(clamped);
    await fetchAndRenderSynopsis();
  }

  function startPlayback() {
    if (state.maxSeq >= state.totalSeq) {
      state.maxSeq = 1;
      els.seqSlider.value = '1';
    }
    state.playing = true;
    els.btnPlay.textContent = 'Pause';
    fetchAndRenderSynopsis();

    const delay = Number(els.speedSelect.value) || 1000;
    state.timerId = window.setInterval(async () => {
      if (state.maxSeq >= state.totalSeq) {
        stopPlayback();
        return;
      }
      state.maxSeq += 1;
      els.seqSlider.value = String(state.maxSeq);
      await fetchAndRenderSynopsis();
    }, delay);
  }

  function stopPlayback() {
    state.playing = false;
    els.btnPlay.textContent = 'Play Evolution';
    if (state.timerId !== null) {
      window.clearInterval(state.timerId);
      state.timerId = null;
    }
  }

  async function fetchAndRenderSynopsis() {
    const url = `/api/scenarios/${encodeURIComponent(state.scenarioId)}/synopsis?maxSeq=${state.maxSeq}`;
    const resp = await fetch(url);
    state.synopsis = await resp.json();

    // Auto-focus latest active stage when stepping forward so user follows evolution.
    const activeStages = (state.synopsis.stages || []).filter((s) => s.active);
    if (activeStages.length > 0) {
      const currentSelected = state.synopsis.stages.find((s) => s.id === state.selectedStageId);
      if (!currentSelected || !currentSelected.active) {
        state.selectedStageId = activeStages[activeStages.length - 1].id;
      } else if (state.playing) {
        state.selectedStageId = activeStages[activeStages.length - 1].id;
      }
    }

    renderAll();
  }

  function renderAll() {
    const syn = state.synopsis;
    if (!syn) return;

    const latestEvent = syn.events && syn.events.length > 0 ? syn.events[syn.events.length - 1] : null;
    els.seqReadout.textContent = `Event ${syn.maxSeq} / ${syn.totalScenarioSeq}`;
    els.timestampReadout.textContent = latestEvent ? `@ ${latestEvent.timestamp}` : '';

    els.btnPrev.disabled = state.maxSeq <= 1;
    els.btnNext.disabled = state.maxSeq >= state.totalSeq;

    els.kpiTarget.textContent = syn.target.hostname;
    els.kpiTargetSub.textContent = `${syn.target.ip} · ${syn.target.role}`;
    els.kpiRiskScore.textContent = `${syn.riskScore}/100`;
    els.kpiRiskBadge.textContent = syn.riskLevel;
    els.kpiRiskBadge.className = `badge badge-${syn.riskLevel.toLowerCase()}`;
    els.kpiConfidence.textContent = `Correlation Confidence: ${syn.confidence}%`;
    els.kpiStages.textContent = `${syn.activeStageCount} / ${syn.totalStages}`;
    els.kpiAnomalies.textContent = String(syn.anomalyCount);
    els.kpiEventsTotal.textContent = `across ${syn.events.length} observed events`;
    els.kpiExfil.textContent = formatBytes(syn.exfiltratedBytes);

    els.causalChainPill.textContent =
      syn.causalChain && syn.causalChain.length > 0
        ? `Chain: ${syn.causalChain.join(' -> ')}`
        : 'Chain: Normal Baseline Operation';

    els.executiveSummary.textContent = syn.executiveSummary;
    els.baselineProfileText.textContent = syn.target.baselineProfile;
    els.baselineNote.textContent = `Baseline: ${formatBytes(syn.target.baselineBytesPerMin)}/min`;

    renderStagesRibbon();
    renderTopologySvg();
    renderAnomalySvg();
    renderEventsTable();
    renderInspector();
  }

  function renderStagesRibbon() {
    const syn = state.synopsis;
    els.stagesRibbon.replaceChildren();

    for (const st of syn.stages || []) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = `stage-card sev-${st.severity} ${st.active ? '' : 'is-inactive'} ${st.id === state.selectedStageId ? 'is-selected' : ''}`;
      btn.addEventListener('click', () => {
        state.selectedStageId = st.id;
        renderStagesRibbon();
        renderTopologySvg();
        renderInspector();
        if (state.eventFilter === 'stage') {
          renderEventsTable();
        }
      });

      const top = document.createElement('div');
      top.className = 'stage-card-top';

      const step = document.createElement('span');
      step.className = 'stage-step';
      step.textContent = `Stage 0${st.order}`;

      const badge = document.createElement('span');
      badge.className = `badge badge-${st.severity}`;
      badge.textContent = st.active ? st.severity : 'idle';

      top.append(step, badge);

      const name = document.createElement('div');
      name.className = 'stage-name';
      name.textContent = st.name;

      const meta = document.createElement('div');
      meta.className = 'stage-meta';
      meta.textContent = st.active
        ? `${st.mitreTechnique} · ${st.confidence}% conf`
        : 'Not triggered at current timeline point';

      btn.append(top, name, meta);
      els.stagesRibbon.appendChild(btn);
    }
  }

  function svgEl(tag, attrs = {}) {
    const el = document.createElementNS(SVG_NS, tag);
    for (const [k, v] of Object.entries(attrs)) {
      el.setAttribute(k, String(v));
    }
    return el;
  }

  function renderTopologySvg() {
    const svg = els.topologySvg;
    const syn = state.synopsis;
    // Preserve <title> and <desc>, remove dynamic layers.
    for (const child of Array.from(svg.children)) {
      if (child.tagName !== 'title' && child.tagName !== 'desc') {
        child.remove();
      }
    }

    const defs = svgEl('defs');
    const severities = {
      info: '#64748b',
      medium: '#d97706',
      high: '#ea580c',
      critical: '#dc2626',
    };

    for (const [sev, color] of Object.entries(severities)) {
      const marker = svgEl('marker', {
        id: `arrow-${sev}`,
        viewBox: '0 0 10 10',
        refX: '9',
        refY: '5',
        markerWidth: '7',
        markerHeight: '7',
        orient: 'auto-start-reverse',
      });
      marker.appendChild(svgEl('path', { d: 'M 0 1.5 L 10 5 L 0 8.5 z', fill: color }));
      defs.appendChild(marker);
    }
    svg.appendChild(defs);

    // Subtle grid backdrop inside SVG
    const gridGroup = svgEl('g', { opacity: '0.16' });
    for (let x = 50; x < 1000; x += 50) {
      gridGroup.appendChild(svgEl('line', { x1: x, y1: 0, x2: x, y2: 410, stroke: 'currentColor', 'stroke-width': '0.6' }));
    }
    for (let y = 50; y < 410; y += 50) {
      gridGroup.appendChild(svgEl('line', { x1: 0, y1: y, x2: 1000, y2: y, stroke: 'currentColor', 'stroke-width': '0.6' }));
    }
    svg.appendChild(gridGroup);

    const nodesById = new Map((syn.nodes || []).map((n) => [n.id, n]));

    // Draw edges first
    for (const edge of syn.edges || []) {
      const from = nodesById.get(edge.from);
      const to = nodesById.get(edge.to);
      if (!from || !to) continue;

      const color = severities[edge.severity] || severities.medium;
      const isSelected = edge.stageID === state.selectedStageId || edge.stageId === state.selectedStageId;
      const stageMatch = edge.stageId || edge.stageID;
      const selected = stageMatch === state.selectedStageId;

      const g = svgEl('g', { class: 'topo-edge' });
      g.addEventListener('click', () => {
        if (stageMatch) {
          state.selectedStageId = stageMatch;
          renderStagesRibbon();
          renderTopologySvg();
          renderInspector();
        }
      });

      const dx = to.x - from.x;
      const dy = to.y - from.y;
      const dist = Math.hypot(dx, dy) || 1;
      const ux = dx / dist;
      const uy = dy / dist;

      // Trim path endpoints outside node circle radius (~40px)
      const rTrim = 46;
      const x1 = from.x + ux * rTrim;
      const y1 = from.y + uy * rTrim;
      const x2 = to.x - ux * rTrim;
      const y2 = to.y - uy * rTrim;

      let cx = (x1 + x2) / 2;
      let cy = (y1 + y2) / 2;
      if (edge.curvedSide === 'up') {
        cy -= 36;
      } else if (edge.curvedSide === 'down') {
        cy += 24;
      }

      const d = `M ${x1.toFixed(1)} ${y1.toFixed(1)} Q ${cx.toFixed(1)} ${cy.toFixed(1)} ${x2.toFixed(1)} ${y2.toFixed(1)}`;

      g.appendChild(svgEl('path', {
        d,
        fill: 'none',
        stroke: color,
        'stroke-width': selected ? '4' : '2.5',
        'stroke-opacity': selected ? '0.95' : '0.68',
        'marker-end': `url(#arrow-${edge.severity || 'medium'})`,
      }));

      // Animated dashed overlay representing packet flow
      g.appendChild(svgEl('path', {
        d,
        fill: 'none',
        stroke: '#ffffff',
        'stroke-width': '1.6',
        'stroke-opacity': '0.75',
        class: 'edge-flow-anim',
      }));

      // Step pill along midpoint of curve
      const labelX = 0.25 * x1 + 0.5 * cx + 0.25 * x2;
      const labelY = 0.25 * y1 + 0.5 * cy + 0.25 * y2;
      const labelText = edge.volume ? `${edge.order}. ${edge.label} (${edge.volume})` : `${edge.order}. ${edge.label}`;
      const pillW = Math.min(265, Math.max(130, labelText.length * 6.5 + 22));

      g.appendChild(svgEl('rect', {
        x: labelX - pillW / 2,
        y: labelY - 12,
        width: pillW,
        height: 22,
        rx: 11,
        fill: 'var(--bg-surface)',
        stroke: color,
        'stroke-width': selected ? '2' : '1.2',
      }));

      const txt = svgEl('text', {
        x: labelX,
        y: labelY + 3,
        'text-anchor': 'middle',
        fill: 'var(--text-primary)',
        'font-size': '10.5',
        'font-weight': '700',
      });
      txt.textContent = labelText;
      g.appendChild(txt);

      svg.appendChild(g);
    }

    // Draw nodes
    for (const node of syn.nodes || []) {
      const palette = nodeColors(node.status, node.kind);
      const selected = node.stageId === state.selectedStageId || (node.kind === 'target' && state.selectedStageId === 'baseline');

      const g = svgEl('g', {
        class: 'topo-node',
        transform: `translate(${node.x}, ${node.y})`,
      });
      g.addEventListener('click', () => {
        if (node.stageId && node.stageId !== 'baseline') {
          state.selectedStageId = node.stageId;
          renderStagesRibbon();
          renderTopologySvg();
          renderInspector();
        }
      });

      // Outer alert halo for compromised/exfiltrating target or malicious actor
      if (node.status === 'exfiltrating' || node.status === 'compromised' || node.status === 'malicious' || node.status === 'rogue') {
        g.appendChild(svgEl('circle', {
          cx: 0,
          cy: 0,
          r: node.kind === 'target' ? 43 : 37,
          fill: palette.halo,
          'fill-opacity': '0.18',
          stroke: palette.stroke,
          'stroke-width': '1.2',
          'stroke-dasharray': node.status === 'exfiltrating' ? '4 3' : 'none',
        }));
      }

      g.appendChild(svgEl('circle', {
        cx: 0,
        cy: 0,
        r: node.kind === 'target' ? 34 : 29,
        fill: 'var(--bg-surface)',
        stroke: palette.stroke,
        'stroke-width': selected ? '4' : '2.6',
      }));

      // Crisp inner vector glyph based on node kind
      const glyph = svgEl('path', {
        d: iconPathForKind(node.kind),
        fill: 'none',
        stroke: palette.stroke,
        'stroke-width': '2',
        'stroke-linecap': 'round',
        'stroke-linejoin': 'round',
        transform: 'translate(-12, -12)',
      });
      g.appendChild(glyph);

      // Node labels
      const labelBgW = Math.max(130, node.label.length * 7.2 + 20);
      g.appendChild(svgEl('rect', {
        x: -labelBgW / 2,
        y: node.kind === 'target' ? 40 : 35,
        width: labelBgW,
        height: 32,
        rx: 6,
        fill: 'var(--bg-surface)',
        'fill-opacity': '0.92',
        stroke: 'var(--border-color)',
        'stroke-width': '1',
      }));

      const tMain = svgEl('text', {
        x: 0,
        y: node.kind === 'target' ? 53 : 48,
        'text-anchor': 'middle',
        fill: 'var(--text-primary)',
        'font-size': '11.5',
        'font-weight': '700',
      });
      tMain.textContent = node.label;
      g.appendChild(tMain);

      const tSub = svgEl('text', {
        x: 0,
        y: node.kind === 'target' ? 66 : 61,
        'text-anchor': 'middle',
        fill: 'var(--text-muted)',
        'font-size': '9.8',
      });
      tSub.textContent = node.sublabel;
      g.appendChild(tSub);

      svg.appendChild(g);
    }
  }

  function nodeColors(status, kind) {
    if (status === 'exfiltrating' || kind === 'c2') {
      return { stroke: '#dc2626', halo: '#dc2626' };
    }
    if (status === 'compromised' || status === 'rogue' || kind === 'dropper' || kind === 'dns') {
      return { stroke: '#ea580c', halo: '#ea580c' };
    }
    if (status === 'scanned' || kind === 'attacker' || kind === 'peer') {
      return { stroke: '#d97706', halo: '#d97706' };
    }
    return { stroke: '#16a34a', halo: '#16a34a' };
  }

  function iconPathForKind(kind) {
    switch (kind) {
      case 'attacker':
        return 'M12 2v4M12 18v4M2 12h4M18 12h4M12 12m-5 0a5 5 0 1 0 10 0a5 5 0 1 0-10 0';
      case 'dns':
        return 'M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20M2 12h20M12 2a14 14 0 0 1 0 20M12 2a14 14 0 0 0 0 20';
      case 'dropper':
        return 'M12 3v12M7 11l5 5 5-5M4 19h16';
      case 'peer':
        return 'M4 5h16v6H4zM4 13h16v6H4zM8 8h.01M8 16h.01';
      case 'c2':
        return 'M4 17l6-6 4 4 6-8M16 7h4v4';
      default: // target device
        return 'M3 6h18v11H3zM8 20h8M12 17v3';
    }
  }

  function renderAnomalySvg() {
    const svg = els.anomalySvg;
    const syn = state.synopsis;
    for (const child of Array.from(svg.children)) {
      if (child.tagName !== 'title' && child.tagName !== 'desc') {
        child.remove();
      }
    }

    const pts = syn.telemetry || [];
    if (pts.length === 0) return;

    const w = 640;
    const h = 230;
    const pad = { top: 20, right: 20, bottom: 32, left: 52 };
    const plotW = w - pad.left - pad.right;
    const plotH = h - pad.top - pad.bottom;

    // Log scale makes 18 KB baseline and 78 MB exfiltration readable on one chart.
    const toLog = (bytes) => Math.log10(Math.max(1024, bytes));
    let minL = toLog(1024);
    let maxL = toLog(100000);
    for (const p of pts) {
      maxL = Math.max(maxL, toLog(p.observedBytes), toLog(p.baselineBytes * 2));
    }

    const xAt = (idx) =>
      pts.length === 1
        ? pad.left + plotW / 2
        : pad.left + (idx / (pts.length - 1)) * plotW;

    const yAtBytes = (bytes) => {
      const ratio = (toLog(bytes) - minL) / Math.max(0.5, maxL - minL);
      return pad.top + plotH - ratio * plotH;
    };

    // Baseline band
    const baseY = yAtBytes(syn.target.baselineBytesPerMin || 18400);
    svg.appendChild(svgEl('line', {
      x1: pad.left,
      y1: baseY,
      x2: w - pad.right,
      y2: baseY,
      stroke: '#16a34a',
      'stroke-width': '1.6',
      'stroke-dasharray': '5 4',
    }));

    const baseLbl = svgEl('text', {
      x: pad.left + 6,
      y: Math.max(pad.top + 12, baseY - 6),
      fill: '#16a34a',
      'font-size': '10',
      'font-weight': '700',
    });
    baseLbl.textContent = `Normal Baseline (${formatBytes(syn.target.baselineBytesPerMin || 18400)}/min)`;
    svg.appendChild(baseLbl);

    // Observed volume polyline + area
    const coords = pts.map((p, i) => `${xAt(i).toFixed(1)},${yAtBytes(p.observedBytes).toFixed(1)}`);
    const areaD = `M ${xAt(0).toFixed(1)} ${pad.top + plotH} L ${coords.join(' L ')} L ${xAt(pts.length - 1).toFixed(1)} ${pad.top + plotH} Z`;
    svg.appendChild(svgEl('path', {
      d: areaD,
      fill: '#dc2626',
      'fill-opacity': '0.13',
    }));

    svg.appendChild(svgEl('polyline', {
      points: coords.join(' '),
      fill: 'none',
      stroke: '#2563eb',
      'stroke-width': '2.4',
    }));

    // Plot point markers colored by anomaly state + X-axis seq labels
    pts.forEach((p, i) => {
      const cx = xAt(i);
      const cy = yAtBytes(p.observedBytes);
      const color = p.anomalyScore >= 90 ? '#dc2626' : p.anomalyScore >= 70 ? '#ea580c' : p.isAnomaly ? '#d97706' : '#16a34a';

      const circle = svgEl('circle', {
        cx,
        cy,
        r: p.isAnomaly ? 4.8 : 3.5,
        fill: color,
        stroke: 'var(--bg-surface)',
        'stroke-width': '1.4',
      });
      const title = svgEl('title');
      title.textContent = `#${p.seq} ${p.timestamp}: ${formatBytes(p.observedBytes)} (Anomaly ${p.anomalyScore}/100)`;
      circle.appendChild(title);
      svg.appendChild(circle);

      if (i === 0 || i === pts.length - 1 || i % Math.max(1, Math.floor(pts.length / 5)) === 0) {
        const lbl = svgEl('text', {
          x: cx,
          y: h - 10,
          'text-anchor': 'middle',
          fill: 'var(--text-muted)',
          'font-size': '9.5',
        });
        lbl.textContent = p.timestamp;
        svg.appendChild(lbl);
      }
    });

    // Axes frame
    svg.appendChild(svgEl('line', {
      x1: pad.left,
      y1: pad.top,
      x2: pad.left,
      y2: pad.top + plotH,
      stroke: 'var(--border-color)',
      'stroke-width': '1',
    }));
    svg.appendChild(svgEl('line', {
      x1: pad.left,
      y1: pad.top + plotH,
      x2: w - pad.right,
      y2: pad.top + plotH,
      stroke: 'var(--border-color)',
      'stroke-width': '1',
    }));
  }

  function renderEventsTable() {
    const syn = state.synopsis;
    els.eventsTbody.replaceChildren();

    const rows = (syn.events || []).filter((ev) => {
      if (state.eventFilter === 'anomalies') return ev.isAnomaly;
      if (state.eventFilter === 'stage') return ev.stageHint === state.selectedStageId;
      return true;
    });

    if (rows.length === 0) {
      const tr = document.createElement('tr');
      const td = document.createElement('td');
      td.colSpan = 7;
      td.className = 'muted';
      td.textContent = 'No events match this filter at the current timeline position.';
      tr.appendChild(td);
      els.eventsTbody.appendChild(tr);
      return;
    }

    for (const ev of rows) {
      const tr = document.createElement('tr');
      if (ev.seq === syn.maxSeq) {
        tr.classList.add('is-current-row');
      }
      tr.addEventListener('click', () => {
        stopPlayback();
        if (ev.stageHint && ev.stageHint !== 'baseline') {
          state.selectedStageId = ev.stageHint;
        }
        seekToSeq(ev.seq);
      });

      const tdSeq = document.createElement('td');
      tdSeq.textContent = String(ev.seq);

      const tdTime = document.createElement('td');
      tdTime.textContent = ev.timestamp;

      const tdStage = document.createElement('td');
      const badge = document.createElement('span');
      const sev = ev.anomalyScore >= 90 ? 'critical' : ev.anomalyScore >= 75 ? 'high' : ev.isAnomaly ? 'medium' : 'normal';
      badge.className = `badge badge-${sev}`;
      badge.textContent = ev.stageHint || ev.category;
      tdStage.appendChild(badge);

      const tdEndpoints = document.createElement('td');
      tdEndpoints.textContent = `${ev.sourceName} (${ev.sourceIp}) -> ${ev.destName} (${ev.destIp}:${ev.destPort})`;

      const tdProto = document.createElement('td');
      tdProto.textContent = ev.protocol;

      const tdSummary = document.createElement('td');
      tdSummary.textContent = ev.summary;
      if (ev.anomalyReason) {
        const reason = document.createElement('span');
        reason.className = 'anomaly-reason';
        reason.textContent = `Anomaly: ${ev.anomalyReason}`;
        tdSummary.appendChild(reason);
      }

      const tdScore = document.createElement('td');
      tdScore.textContent = `${ev.anomalyScore}/100`;

      tr.append(tdSeq, tdTime, tdStage, tdEndpoints, tdProto, tdSummary, tdScore);
      els.eventsTbody.appendChild(tr);
    }
  }

  function renderInspector() {
    const syn = state.synopsis;
    const stage = (syn.stages || []).find((s) => s.id === state.selectedStageId) || (syn.stages && syn.stages[0]);
    if (!stage) return;

    els.inspOrderBadge.textContent = `Stage 0${stage.order}`;
    els.inspTitle.textContent = stage.name;
    els.inspSeverity.textContent = stage.active ? stage.severity : 'idle';
    els.inspSeverity.className = `badge badge-${stage.severity}`;

    els.inspTactic.textContent = stage.mitreTactic;
    els.inspTechnique.textContent = stage.mitreTechnique;
    els.inspConfidence.textContent = stage.active ? `${stage.confidence}%` : '-';
    els.inspDelta.textContent = stage.behaviorDelta || '-';
    els.inspWindow.textContent = stage.active ? `${stage.firstSeen} -> ${stage.lastSeen} (Seq #${stage.startSeq}-#${stage.endSeq})` : 'Not observed yet';
    els.inspNarrative.textContent = stage.narrative;
    els.inspCausal.textContent = `Causal Link: ${stage.causalLink}`;
    els.inspRecommendation.textContent = stage.recommendation;

    renderIOCList(els.inspIocs, stage.iocs || [], 'No IOCs extracted for this stage at current timeline position.');
    renderIOCList(els.allIocsList, syn.allIocs || [], 'No attack IOCs extracted yet.');
  }

  function renderIOCList(container, iocs, emptyText) {
    container.replaceChildren();
    if (!iocs || iocs.length === 0) {
      const li = document.createElement('li');
      li.className = 'muted';
      li.textContent = emptyText;
      container.appendChild(li);
      return;
    }

    for (const item of iocs) {
      const li = document.createElement('li');
      li.className = 'ioc-item';

      const code = document.createElement('span');
      code.className = 'ioc-code';
      code.textContent = `[${item.type}] ${item.value}`;

      const copyBtn = document.createElement('button');
      copyBtn.type = 'button';
      copyBtn.className = 'btn btn-ghost';
      copyBtn.textContent = 'Copy';
      copyBtn.addEventListener('click', async () => {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          await navigator.clipboard.writeText(item.value);
          copyBtn.textContent = 'Copied';
          window.setTimeout(() => { copyBtn.textContent = 'Copy'; }, 1200);
        }
      });

      li.append(code, copyBtn);
      container.appendChild(li);
    }
  }

  function renderWorkflowTrace() {
    const syn = state.synopsis;
    if (!syn) return;

    els.wfMetaSubtitle.textContent = `Instance ${syn.workflowInstanceId} · Status: ${syn.workflowStatus} · Executed ${(syn.workflowSteps || []).length} steps`;
    els.wfStepsTbody.replaceChildren();

    for (const step of syn.workflowSteps || []) {
      const tr = document.createElement('tr');
      const cells = [
        step.stepId,
        step.stepName || '-',
        step.stepType,
        step.task || '-',
        step.branch || 'main',
        step.status,
        `${step.durationMs} ms`,
      ];
      for (const val of cells) {
        const td = document.createElement('td');
        td.textContent = val;
        tr.appendChild(td);
      }
      els.wfStepsTbody.appendChild(tr);
    }
  }

  function formatBytes(b) {
    if (!b || b <= 0) return '0 B';
    const kb = 1024;
    const mb = 1024 * kb;
    if (b >= mb) return `${(b / mb).toFixed(1)} MB`;
    if (b >= kb) return `${(b / kb).toFixed(1)} KB`;
    return `${b} B`;
  }

  init().catch((err) => {
    console.error('Failed to initialize synopsis UI:', err);
  });
})();
