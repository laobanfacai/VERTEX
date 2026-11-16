package proxycore

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

// Per-node traffic accounting.
//
// mihomo does not keep cumulative per-node byte counters; its /connections
// endpoint only lists currently-open connections, each tagged with the exit
// node (chains[0]) and that connection's running upload/download totals. We
// poll that endpoint on a short interval and fold each connection's byte delta
// into a per-node running sum, so the figure survives individual connections
// opening and closing. Reset zeroes the sums without disturbing the per-conn
// baselines, so counting simply continues from the current positions.

// NodeTraffic is one exit node's accumulated byte counters.
type NodeTraffic struct {
	Name string `json:"name"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}

type ctlConn struct {
	ID       string   `json:"id"`
	Upload   int64    `json:"upload"`
	Download int64    `json:"download"`
	Chains   []string `json:"chains"`
}

type ctlConns struct {
	Connections []ctlConn `json:"connections"`
}

// startSampler launches the per-node traffic poller. Idempotent: a second call
// while one runs is a no-op. Caller must hold c.mu.
func (c *Core) startSampler() {
	if c.samplerStop != nil {
		return
	}
	if c.nodeUp == nil {
		c.nodeUp = map[string]int64{}
		c.nodeDown = map[string]int64{}
		c.connUp = map[string]int64{}
		c.connDown = map[string]int64{}
	}
	stop := make(chan struct{})
	c.samplerStop = stop
	go c.sampleLoop(stop)
}

// stopSampler halts the poller. Caller must hold c.mu.
func (c *Core) stopSampler() {
	if c.samplerStop != nil {
		close(c.samplerStop)
		c.samplerStop = nil
	}
}

func (c *Core) sampleLoop(stop chan struct{}) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			c.sampleOnce()
		}
	}
}

func (c *Core) sampleOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	resp, err := c.ctlDo(ctx, http.MethodGet, "/connections", nil)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var data ctlConns
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return
	}
	c.trafMu.Lock()
	defer c.trafMu.Unlock()
	if c.nodeUp == nil {
		c.nodeUp = map[string]int64{}
		c.nodeDown = map[string]int64{}
		c.connUp = map[string]int64{}
		c.connDown = map[string]int64{}
	}
	live := make(map[string]struct{}, len(data.Connections))
	for _, cn := range data.Connections {
		if cn.ID == "" || len(cn.Chains) == 0 {
			continue
		}
		node := cn.Chains[0] // outermost exit node
		live[cn.ID] = struct{}{}
		dUp := cn.Upload - c.connUp[cn.ID]
		if dUp < 0 { // connection id reused / counter reset
			dUp = cn.Upload
		}
		dDown := cn.Download - c.connDown[cn.ID]
		if dDown < 0 {
			dDown = cn.Download
		}
		if dUp > 0 {
			c.nodeUp[node] += dUp
		}
		if dDown > 0 {
			c.nodeDown[node] += dDown
		}
		c.connUp[cn.ID] = cn.Upload
		c.connDown[cn.ID] = cn.Download
	}
	// Drop baselines for connections that have closed so the maps don't grow
	// without bound; their bytes were already folded in on the last tick.
	for id := range c.connUp {
		if _, ok := live[id]; !ok {
			delete(c.connUp, id)
			delete(c.connDown, id)
		}
	}
}

// TrafficStats returns the per-node byte counters, busiest first.
func (c *Core) TrafficStats() []NodeTraffic {
	c.trafMu.Lock()
	defer c.trafMu.Unlock()
	out := make([]NodeTraffic, 0, len(c.nodeUp))
	for name, up := range c.nodeUp {
		out = append(out, NodeTraffic{Name: name, Up: up, Down: c.nodeDown[name]})
	}
	// Include nodes that only have download recorded.
	for name, down := range c.nodeDown {
		if _, ok := c.nodeUp[name]; !ok {
			out = append(out, NodeTraffic{Name: name, Down: down})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Up+out[i].Down > out[j].Up+out[j].Down
	})
	return out
}

// ResetTraffic zeroes every per-node counter. The per-connection baselines are
// kept, so open connections keep counting from their current positions rather
// than re-adding bytes already transferred.
func (c *Core) ResetTraffic() {
	c.trafMu.Lock()
	defer c.trafMu.Unlock()
	c.nodeUp = map[string]int64{}
	c.nodeDown = map[string]int64{}
}
