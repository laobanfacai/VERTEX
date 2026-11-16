//go:build linux

package server

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func systemMetricsSnapshot(s *Server) systemMetricsResponse {
	use, limit, cpuOK := cgroupCPU()
	cpuPct := 0.0
	if cpuOK {
		now := time.Now()
		s.metricsMu.Lock()
		if !s.lastCPUAt.IsZero() && use >= s.lastCPUUse && limit > 0 {
			elapsed := now.Sub(s.lastCPUAt).Seconds()
			if elapsed > 0 {
				cpuPct = float64(use-s.lastCPUUse) / 1e6 / elapsed / limit * 100
			}
		}
		s.lastCPUUse, s.lastCPUAt = use, now
		s.metricsMu.Unlock()
	}
	memUsed, memTotal, memOK := cgroupMemory()
	root, data := diskMetric("/"), diskMetric(s.m.dir)
	if data.TotalBytes == 0 {
		data = root
	}
	return systemMetricsResponse{Scope: "container", Supported: true, Timestamp: time.Now().UTC(), Container: cpuOK || memOK,
		CPU: metricValue{Percent: clampPercent(cpuPct)}, Memory: metricValue{UsedBytes: memUsed, TotalBytes: memTotal, Percent: percent(memUsed, memTotal)}, Disk: root, DataDisk: data}
}

func cgroupCPU() (uint64, float64, bool) {
	for _, dir := range []string{"/sys/fs/cgroup", "/sys/fs/cgroup/cpu"} {
		b, err := os.ReadFile(filepath.Join(dir, "cpu.stat"))
		if err != nil {
			continue
		}
		var use uint64
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && f[0] == "usage_usec" {
				use, _ = strconv.ParseUint(f[1], 10, 64)
			}
		}
		limit := float64(runtime.NumCPU())
		if q, err := os.ReadFile(filepath.Join(dir, "cpu.max")); err == nil {
			f := strings.Fields(string(q))
			if len(f) == 2 && f[0] != "max" {
				quota, _ := strconv.ParseFloat(f[0], 64)
				period, _ := strconv.ParseFloat(f[1], 64)
				if period > 0 {
					limit = quota / period
				}
			}
		}
		if use > 0 {
			return use, limit, true
		}
	}
	return 0, 0, false
}

func cgroupMemory() (uint64, uint64, bool) {
	// Candidate cgroup dirs, in order: the process's OWN cgroup (cgroup v2 nests the
	// service under /system.slice/<unit>, and only THAT dir carries memory.current —
	// the /sys/fs/cgroup root has none), then the legacy v1 roots.
	dirs := []string{}
	if self := selfCgroupDir(); self != "" {
		dirs = append(dirs, self)
	}
	dirs = append(dirs, "/sys/fs/cgroup", "/sys/fs/cgroup/memory")
	for _, dir := range dirs {
		// cgroup v2: memory.current + memory.max (max may be the literal "max" = no cap).
		cur, ce := readUint(filepath.Join(dir, "memory.current"))
		if ce == nil {
			if max, me := readUint(filepath.Join(dir, "memory.max")); me == nil && max > 0 {
				return cur, max, true
			}
			// memory.max == "max" (or unreadable) → no cgroup cap. Report the host's
			// real usage from /proc/meminfo instead of the bare cgroup total, so the
			// dashboard shows whole-machine memory rather than 0%.
			if used, total, ok := hostMemory(); ok {
				return used, total, true
			}
		}
		// cgroup v1 fallback.
		cur, ce = readUint(filepath.Join(dir, "memory.usage_in_bytes"))
		max, me := readUint(filepath.Join(dir, "memory.limit_in_bytes"))
		if ce == nil && me == nil && max > 0 && max < ^uint64(0)/2 {
			return cur, max, true
		}
	}
	// Last resort: no usable cgroup numbers → whole-host memory from /proc/meminfo.
	if used, total, ok := hostMemory(); ok {
		return used, total, true
	}
	return 0, 0, false
}

// selfCgroupDir resolves this process's own cgroup directory under the unified
// (v2) mount by reading /proc/self/cgroup ("0::/system.slice/wsartex.service").
func selfCgroupDir() string {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		// v2 unified line: "0::/system.slice/wsartex.service".
		if strings.HasPrefix(line, "0::") {
			p := strings.TrimPrefix(line, "0::")
			if p == "" || p == "/" {
				return "/sys/fs/cgroup"
			}
			return filepath.Join("/sys/fs/cgroup", p)
		}
	}
	return ""
}

// hostMemory returns whole-machine used/total bytes from /proc/meminfo. "Used" is
// MemTotal - MemAvailable, matching what `free` reports as the practically-used
// figure (excludes reclaimable cache), which is what an operator expects on a
// dashboard with no container cap.
func hostMemory() (used, total uint64, ok bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	var memTotal, memAvail uint64
	var haveTotal, haveAvail bool
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			memTotal, _ = strconv.ParseUint(f[1], 10, 64)
			haveTotal = true
		case "MemAvailable:":
			memAvail, _ = strconv.ParseUint(f[1], 10, 64)
			haveAvail = true
		}
	}
	if !haveTotal || memTotal == 0 {
		return 0, 0, false
	}
	total = memTotal * 1024
	if haveAvail && memAvail*1024 <= total {
		used = total - memAvail*1024
	}
	return used, total, true
}

func readUint(path string) (uint64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
}
func diskMetric(path string) metricValue {
	var st syscall.Statfs_t
	if path == "" || syscall.Statfs(path, &st) != nil {
		return metricValue{}
	}
	total, free := st.Blocks*uint64(st.Bsize), st.Bavail*uint64(st.Bsize)
	used := total - free
	return metricValue{UsedBytes: used, TotalBytes: total, Percent: percent(used, total)}
}
func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return clampPercent(float64(used) / float64(total) * 100)
}
func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}
