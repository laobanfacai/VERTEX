package server

import (
	"encoding/json"
	"net/http"
	"sort"

	"wsartex/db"
)

// Attack-path view (#5 kill-chain). For each confirmed finding in a task's
// exploration graph, this reconstructs the ordered chain of reasoning that led to
// it — origin → goal → intents → the finding — by walking the graph UPSTREAM from
// the finding node. It is a read-only projection of the existing exploration DAG
// (nodes + edges + anchors); it adds no new data and mutates nothing.
//
// Edge semantics used (see db/constants.go and agent/tools.go):
//   - origin fact --spawns--> goal
//   - intent --yields--> fact | finding
//   - child (fact/finding/intent) --derived_from--> parent intent
//
// So a node's upstream parents are:
//   - P where edge (P --yields--> X)
//   - P where edge (P --spawns--> X)
//   - P where edge (X --derived_from--> P)

// attackStepDTO is one hop of a kill chain, ordered origin-first.
type attackStepDTO struct {
	ID       string           `json:"id"`
	Kind     string           `json:"kind"` // goal | intent | fact | finding
	State    string           `json:"state"`
	Title    string           `json:"title"`
	Severity string           `json:"severity,omitempty"` // finding steps only
	Assets   []attackAssetDTO `json:"assets,omitempty"`   // anchored assets, if any
	TS       string           `json:"ts"`
}

type attackAssetDTO struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

// attackPathDTO is one finding's full chain, plus a quick summary header.
type attackPathDTO struct {
	FindingID   string          `json:"finding_id"`
	Name        string          `json:"name"`
	VulnClass   string          `json:"vulnclass,omitempty"`
	Severity    string          `json:"severity"`
	EntryAsset  *attackAssetDTO `json:"entry_asset,omitempty"`  // first anchored asset along the chain
	TargetAsset *attackAssetDTO `json:"target_asset,omitempty"` // the finding's own anchored asset
	Steps       []attackStepDTO `json:"steps"`
	StepCount   int             `json:"step_count"`
	TS          string          `json:"ts"`
}

func (s *Server) attackPathsByID(w http.ResponseWriter, r *http.Request) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok || t == nil || t.Store == nil {
		writeJSON(w, 200, map[string]any{"paths": []any{}})
		return
	}
	nodes, err := t.Store.Nodes(5000)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	edges, err := t.Store.Edges(10000)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	anchors, err := t.Store.NodeAnchors()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}

	nodeByID := make(map[int64]*db.Node, len(nodes))
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}

	// parents[x] = the set of upstream node ids that lead to x.
	parents := map[int64][]int64{}
	for _, e := range edges {
		switch e.Rel {
		case db.RelYields, db.RelSpawns: // src leads to dst
			parents[e.To] = append(parents[e.To], e.From)
		case db.RelDerivedFrom: // src derived_from dst → dst leads to src
			parents[e.From] = append(parents[e.From], e.To)
		}
	}

	// Resolve asset labels lazily so we hit the asset store once per path render.
	assetCache := map[int64]*attackAssetDTO{}
	resolveAssets := func(nodeID int64) []attackAssetDTO {
		ids := anchors[nodeID]
		if len(ids) == 0 {
			return nil
		}
		var missing []int64
		for _, id := range ids {
			if _, ok := assetCache[id]; !ok {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			if as := s.m.Assets(); as != nil {
				if list, e := as.GetByIDs(missing); e == nil {
					for _, a := range list {
						assetCache[a.ID] = &attackAssetDTO{ID: i64s(a.ID), Type: a.Type, Label: assetLabel(a)}
					}
				}
			}
		}
		out := make([]attackAssetDTO, 0, len(ids))
		for _, id := range ids {
			if a, ok := assetCache[id]; ok && a != nil {
				out = append(out, *a)
			}
		}
		return out
	}

	// walkUp returns the chain origin→…→finding (inclusive). It climbs one parent
	// per hop — preferring an intent/goal/fact parent over a sibling — with a
	// visited guard so a cyclic edge can't loop forever.
	walkUp := func(findingID int64) []int64 {
		chain := []int64{findingID}
		visited := map[int64]bool{findingID: true}
		cur := findingID
		for i := 0; i < 256; i++ {
			ps := parents[cur]
			var next int64
			for _, p := range ps {
				if visited[p] {
					continue
				}
				if _, ok := nodeByID[p]; !ok {
					continue
				}
				// Prefer the lowest id (older = closer to origin) for a stable chain.
				if next == 0 || p < next {
					next = p
				}
			}
			if next == 0 {
				break
			}
			visited[next] = true
			chain = append(chain, next)
			cur = next
		}
		// chain is finding-first; reverse to origin-first.
		for l, rr := 0, len(chain)-1; l < rr; l, rr = l+1, rr-1 {
			chain[l], chain[rr] = chain[rr], chain[l]
		}
		return chain
	}

	paths := []attackPathDTO{}
	for _, n := range nodes {
		if n.Kind != db.KindFinding {
			continue
		}
		chainIDs := walkUp(n.ID)
		steps := make([]attackStepDTO, 0, len(chainIDs))
		var entry *attackAssetDTO
		for _, id := range chainIDs {
			nn := nodeByID[id]
			if nn == nil {
				continue
			}
			assets := resolveAssets(id)
			step := attackStepDTO{
				ID:       i64s(nn.ID),
				Kind:     nn.Kind,
				State:    nn.State,
				Title:    nodeTitle(nn),
				Severity: payloadSeverity(nn),
				Assets:   assets,
				TS:       rfc3339(nn.CreatedAt),
			}
			steps = append(steps, step)
			if entry == nil && len(assets) > 0 {
				a := assets[0]
				entry = &a
			}
		}
		var target *attackAssetDTO
		if ta := resolveAssets(n.ID); len(ta) > 0 {
			a := ta[0]
			target = &a
		}
		paths = append(paths, attackPathDTO{
			FindingID:   i64s(n.ID),
			Name:        nodeTitle(n),
			VulnClass:   payloadString(n, "vulnclass"),
			Severity:    payloadSeverity(n),
			EntryAsset:  entry,
			TargetAsset: target,
			Steps:       steps,
			StepCount:   len(steps),
			TS:          rfc3339(n.CreatedAt),
		})
	}

	// Sort: severity desc, then newest first.
	sort.SliceStable(paths, func(i, j int) bool {
		si, sj := severityRank(paths[i].Severity), severityRank(paths[j].Severity)
		if si != sj {
			return si > sj
		}
		return paths[i].TS > paths[j].TS
	})

	writeJSON(w, 200, map[string]any{"paths": paths})
}

func severityRank(s string) int {
	switch s {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

// nodeTitle extracts a human title from a node's JSON payload, trying the fields
// that carry a readable label for each kind, then falling back to the raw payload.
func nodeTitle(n *db.Node) string {
	if n == nil {
		return ""
	}
	var p map[string]any
	if len(n.Payload) > 0 {
		_ = json.Unmarshal(n.Payload, &p)
	}
	for _, k := range []string{"name", "text", "summary", "description", "body"} {
		if v, ok := p[k].(string); ok && v != "" {
			return v
		}
	}
	return rawString(n.Payload)
}

func payloadString(n *db.Node, key string) string {
	var p map[string]any
	if len(n.Payload) > 0 {
		_ = json.Unmarshal(n.Payload, &p)
	}
	if v, ok := p[key].(string); ok {
		return v
	}
	return ""
}

func payloadSeverity(n *db.Node) string {
	if n.Kind != db.KindFinding {
		return ""
	}
	return payloadString(n, "severity")
}

// ── A1 多父血缘图（Attack Graph）────────────────────────────────────────────
//
// attack-paths 把每个漏洞压成「一条」origin→finding 的链（每跳只取一个父），
// 这丢掉了「多个事实/意图共同促成一个发现」的合流关系。attack-graph 保留完整
// 的上游 DAG：对每个 finding 做反向 BFS，收集它所有祖先节点与边，并标注
// confluence（入度≥2 的合流点）——即「多因才触发」的真实成因。只读、确定性。

type graphNodeDTO struct {
	ID         string           `json:"id"`
	Kind       string           `json:"kind"`
	State      string           `json:"state"`
	Title      string           `json:"title"`
	Severity   string           `json:"severity,omitempty"`
	Assets     []attackAssetDTO `json:"assets,omitempty"`
	InDegree   int              `json:"in_degree"`   // # of upstream parents within the graph
	Confluence bool             `json:"confluence"`  // in_degree >= 2: a multi-cause join
	IsFinding  bool             `json:"is_finding"`
	TS         string           `json:"ts"`
}

type graphEdgeDTO struct {
	From string `json:"from"`
	To   string `json:"to"`
	Rel  string `json:"rel"` // yields | spawns | derived_from (normalized to from→to = leads-to)
}

func (s *Server) attackGraphByID(w http.ResponseWriter, r *http.Request) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok || t == nil || t.Store == nil {
		writeJSON(w, 200, map[string]any{"nodes": []any{}, "edges": []any{}, "confluences": 0})
		return
	}
	nodes, err := t.Store.Nodes(5000)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	edges, err := t.Store.Edges(10000)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	anchors, err := t.Store.NodeAnchors()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	nodeByID := make(map[int64]*db.Node, len(nodes))
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}

	// leadsTo[from] = children; parents[to] = all upstream parents (normalized so
	// every kept edge means from "leads to" to).
	type nedge struct{ from, to int64; rel string }
	var norm []nedge
	parents := map[int64][]int64{}
	for _, e := range edges {
		switch e.Rel {
		case db.RelYields, db.RelSpawns:
			norm = append(norm, nedge{e.From, e.To, e.Rel})
			parents[e.To] = append(parents[e.To], e.From)
		case db.RelDerivedFrom: // child derived_from parent → parent leads to child
			norm = append(norm, nedge{e.To, e.From, e.Rel})
			parents[e.From] = append(parents[e.From], e.To)
		}
	}

	// Reverse BFS from every finding to collect the full ancestry set.
	inGraph := map[int64]bool{}
	var queue []int64
	for _, n := range nodes {
		if n.Kind == db.KindFinding {
			if !inGraph[n.ID] {
				inGraph[n.ID] = true
				queue = append(queue, n.ID)
			}
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, p := range parents[cur] {
			if _, ok := nodeByID[p]; !ok {
				continue
			}
			if !inGraph[p] {
				inGraph[p] = true
				queue = append(queue, p)
			}
		}
	}

	assetCache := map[int64]*attackAssetDTO{}
	resolveAssets := func(nodeID int64) []attackAssetDTO {
		ids := anchors[nodeID]
		if len(ids) == 0 {
			return nil
		}
		var missing []int64
		for _, id := range ids {
			if _, ok := assetCache[id]; !ok {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			if as := s.m.Assets(); as != nil {
				if list, e := as.GetByIDs(missing); e == nil {
					for _, a := range list {
						assetCache[a.ID] = &attackAssetDTO{ID: i64s(a.ID), Type: a.Type, Label: assetLabel(a)}
					}
				}
			}
		}
		out := make([]attackAssetDTO, 0, len(ids))
		for _, id := range ids {
			if a, ok := assetCache[id]; ok && a != nil {
				out = append(out, *a)
			}
		}
		return out
	}

	// Keep only edges whose both ends are inside the ancestry graph; compute the
	// in-degree within the retained subgraph (that is what makes a confluence).
	outEdges := make([]graphEdgeDTO, 0, len(norm))
	indeg := map[int64]int{}
	for _, e := range norm {
		if inGraph[e.from] && inGraph[e.to] {
			outEdges = append(outEdges, graphEdgeDTO{From: i64s(e.from), To: i64s(e.to), Rel: e.rel})
			indeg[e.to]++
		}
	}

	outNodes := make([]graphNodeDTO, 0, len(inGraph))
	confl := 0
	for id := range inGraph {
		nn := nodeByID[id]
		if nn == nil {
			continue
		}
		g := graphNodeDTO{
			ID:        i64s(nn.ID),
			Kind:      nn.Kind,
			State:     nn.State,
			Title:     nodeTitle(nn),
			Severity:  payloadSeverity(nn),
			Assets:    resolveAssets(nn.ID),
			InDegree:  indeg[nn.ID],
			IsFinding: nn.Kind == db.KindFinding,
			TS:        rfc3339(nn.CreatedAt),
		}
		if g.InDegree >= 2 {
			g.Confluence = true
			confl++
		}
		outNodes = append(outNodes, g)
	}
	// Stable order: findings first (by severity desc), then others by id asc.
	sort.SliceStable(outNodes, func(i, j int) bool {
		if outNodes[i].IsFinding != outNodes[j].IsFinding {
			return outNodes[i].IsFinding
		}
		if outNodes[i].IsFinding {
			si, sj := severityRank(outNodes[i].Severity), severityRank(outNodes[j].Severity)
			if si != sj {
				return si > sj
			}
		}
		return outNodes[i].ID < outNodes[j].ID
	})

	writeJSON(w, 200, map[string]any{
		"nodes":       outNodes,
		"edges":       outEdges,
		"confluences": confl,
		"node_count":  len(outNodes),
		"edge_count":  len(outEdges),
	})
}
