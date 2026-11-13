package agent

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

// EnvCapabilityNote reports only facts about the current Linux process. It helps
// the agent choose installed, noninteractive commands without trying privileged
// operations that the service account cannot run.
func EnvCapabilityNote() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	caps := readEffectiveCaps()
	root := os.Geteuid() == 0
	raw := root || caps&(1<<13) != 0   // CAP_NET_RAW
	admin := root || caps&(1<<12) != 0 // CAP_NET_ADMIN
	var b strings.Builder
	b.WriteString("\n\n**当前运行环境的网络能力**（按进程实际权限选择命令）：\n")
	if root {
		b.WriteString("- 当前服务以 root 运行；原始套接字操作可用，但仍须受任务授权范围约束。\n")
	} else if raw && admin {
		b.WriteString("- 当前服务不是 root，但持有 CAP_NET_RAW 和 CAP_NET_ADMIN；可使用依赖原始套接字的工具。\n")
	} else if raw {
		b.WriteString("- 当前服务持有 CAP_NET_RAW，但没有 CAP_NET_ADMIN；部分原始包操作可能受限。\n")
	} else {
		b.WriteString("- 当前服务没有 CAP_NET_RAW；依赖原始套接字的扫描通常不可用。优先使用非特权 TCP connect 模式，禁止用 sudo 绕过服务权限。\n")
	}
	b.WriteString("- 所有主动请求仍必须落在任务明确授权的资产范围内；不要为获得权限修改系统能力或提升进程权限。\n")
	return b.String()
}

func readEffectiveCaps() uint64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "CapEff:") {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "CapEff:")), 16, 64)
		if err == nil {
			return v
		}
		return 0
	}
	return 0
}
