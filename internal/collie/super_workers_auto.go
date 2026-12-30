package collie

import (
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
)

func (sp *Super) releaseAutoInFlightLocked(machineID string) {
	if sp == nil || sp.autoInFlight == nil {
		return
	}
	if n := sp.autoInFlight[machineID] - 1; n > 0 {
		sp.autoInFlight[machineID] = n
	} else {
		delete(sp.autoInFlight, machineID)
	}
}

func (sp *Super) machineSupportsKindLocked(m Machine, kind string) bool {
	if kind == "" {
		kind = sp.st.Settings.WorkerKind
	}
	canon, isBuiltin := kinds[kind]
	if !isBuiltin {
		norm := strings.ToLower(strings.TrimSpace(kind))
		if norm == "" {
			return false
		}
		if m.Local {
			if sp.s == nil {
				return false
			}
			p := sp.s.localStandalonePlugin(norm)
			return p != nil && resolvePluginCommand(p.Command, sp.s.home) != ""
		}
		return slices.Contains(m.PluginAgents, norm)
	}
	have := m.Agents
	if m.Local && sp.s != nil && have == nil {
		have = localAgents(sp.s.home, false)
	}
	hasOverride := false
	if !isBridgeKind(canon) {
		if m.Local && sp.s != nil {
			if ov, ok := sp.st.Settings.EngineOverrides[canon]; ok && strings.TrimSpace(ov.Command) != "" && resolvePluginCommand(ov.Command, sp.s.home) != "" {
				hasOverride = true
			} else if fp := sp.s.localBuiltinOverridePlugin(canon); fp != nil && resolvePluginCommand(fp.Command, sp.s.home) != "" {
				hasOverride = true
			}
		} else if ov, ok := sp.st.Settings.EngineOverrides[canon]; ok && strings.TrimSpace(ov.Command) != "" {
			hasOverride = true
		}
	}
	if hasOverride || have == nil {
		return true
	}
	return slices.Contains(have, canon)
}

// selectAutoMachine picks the least loaded eligible online machine using
// score = (active_workers + in_flight + load1) / max(1, effective_cpus),
// skipping mem_guard Critical machines and breaking ties round-robin.
// The returned release func decrements the in-flight reservation if the spawn
// aborts before registering the worker in st.Workers.
func (sp *Super) selectAutoMachine(kind string) (string, func(), error) {
	if sp == nil || sp.s == nil || sp.s.herdr == nil {
		return "", nil, fmt.Errorf("no machines available for --machine auto")
	}
	machines := sp.s.herdr.Machines()
	metrics := sp.snapshotMachineMetrics()

	sp.mu.Lock()
	if kind == "" {
		kind = sp.st.Settings.WorkerKind
	}
	activeByMachine := sp.snapshotActiveWorkersByMachineLocked()

	type candidate struct {
		m     Machine
		score float64
	}
	var cands []candidate
	var skippedCrit []string
	var skippedKind []string
	onlineCount := 0
	for _, m := range machines {
		if !m.Local && !m.Online {
			continue
		}
		onlineCount++
		if !sp.machineSupportsKindLocked(m, kind) {
			skippedKind = append(skippedKind, routerNodeLabel(m))
			continue
		}
		ms := metrics[m.ID]
		if ms.valid && ms.critical {
			skippedCrit = append(skippedCrit, routerNodeLabel(m))
			continue
		}
		cpus := max(1, ms.sample.EffectiveCPUs)
		load1 := 0.0
		if ms.valid && (ms.sample.Load1Sampled || ms.sample.Load1 > 0) && ms.sample.Load1 >= 0 {
			load1 = ms.sample.Load1
		}
		effWorkers := activeByMachine[m.ID] + sp.autoInFlight[m.ID]
		score := (float64(effWorkers) + load1) / float64(cpus)
		cands = append(cands, candidate{m: m, score: score})
	}
	if len(cands) == 0 {
		sp.mu.Unlock()
		var reasons []string
		if len(skippedCrit) > 0 {
			reasons = append(reasons, fmt.Sprintf("%d memory-critical (%s)", len(skippedCrit), strings.Join(skippedCrit, ", ")))
		}
		if len(skippedKind) > 0 {
			reasons = append(reasons, fmt.Sprintf("%d missing %s (%s)", len(skippedKind), kind, strings.Join(skippedKind, ", ")))
		}
		if len(reasons) == 0 {
			return "", nil, fmt.Errorf("no online machine available for --machine auto")
		}
		return "", nil, fmt.Errorf("no available machine for --machine auto (kind %q, %d online): %s", kind, onlineCount, strings.Join(reasons, "; "))
	}

	const scoreTieEps = 1e-9
	minScore := cands[0].score
	for _, c := range cands[1:] {
		if c.score < minScore {
			minScore = c.score
		}
	}
	var tied []int
	for i, c := range cands {
		if math.Abs(c.score-minScore) <= scoreTieEps {
			tied = append(tied, i)
		}
	}
	pickIdx := tied[0]
	if len(tied) > 1 {
		pickIdx = tied[int(sp.autoRRSeq%uint64(len(tied)))]
	}
	sp.autoRRSeq++
	pickedID := cands[pickIdx].m.ID
	if sp.autoInFlight == nil {
		sp.autoInFlight = map[string]int{}
	}
	sp.autoInFlight[pickedID]++
	sp.mu.Unlock()

	released := false
	release := func() {
		sp.mu.Lock()
		if !released {
			released = true
			sp.releaseAutoInFlightLocked(pickedID)
		}
		sp.mu.Unlock()
	}
	return pickedID, release, nil
}

// resolveDefaultWorkerCwd aligns omitted --cwd across machines: exact default
// machine keeps defCwd verbatim; other machines map home-relative paths (~/...
// or paths under default/local home) to ~/... so target expands against m.Home,
// and fall back safely to target home ("") when defCwd sits outside home.
func resolveDefaultWorkerCwd(target *Machine, defMachine, defCwd, defMachineHome, localHome, localRealHome string) string {
	defCwd = strings.TrimSpace(defCwd)
	if defCwd == "" || target == nil {
		return ""
	}
	if !isAutoMachine(defMachine) && (target.ID == defMachine || (target.Local && defMachine == "")) {
		return defCwd
	}
	if defCwd == "~" {
		return "~"
	}
	if strings.HasPrefix(defCwd, "~/") {
		rel := path.Clean(strings.TrimPrefix(defCwd, "~/"))
		if rel == "." || rel == "" {
			return "~"
		}
		if rel == ".." || strings.HasPrefix(rel, "../") {
			return ""
		}
		return "~/" + rel
	}
	if !strings.HasPrefix(defCwd, "/") {
		rel := path.Clean(defCwd)
		if rel == "." || rel == "" {
			return "~"
		}
		if rel == ".." || strings.HasPrefix(rel, "../") {
			return ""
		}
		return "~/" + rel
	}
	clean := path.Clean(defCwd)
	for _, h := range []string{defMachineHome, localHome, localRealHome} {
		h = strings.TrimRight(strings.TrimSpace(h), "/")
		if h == "" {
			continue
		}
		if clean == h {
			return "~"
		}
		if strings.HasPrefix(clean, h+"/") {
			return "~" + clean[len(h):]
		}
	}
	return ""
}
