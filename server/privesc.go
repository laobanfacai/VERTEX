package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// D3 权限提升助手（离线枚举清单 + 已知向量匹配）。
//
// 给定已获得立足点的主机 OS，产出确定性的提权枚举清单与常见向量匹配（GTFOBins/已知手法）。
// 不执行任何命令，由操作者在授权范围内执行；每项给出枚举命令与对应向量说明。

type privescItem struct {
	Category string `json:"category"`
	Check    string `json:"check"`   // 枚举命令/手法
	Vector   string `json:"vector"`  // 对应提权向量
}

var privescLinux = []privescItem{
	{"自动化", "linpeas.sh", "一次性覆盖下列各项"},
	{"SUID", "find / -perm -4000 -type f 2>/dev/null", "SUID 二进制匹配 GTFOBins 提权"},
	{"sudo", "sudo -l", "可免密/可被滥用的 sudo 命令（GTFOBins）"},
	{"capabilities", "getcap -r / 2>/dev/null", "cap_setuid 等能力提权"},
	{"计划任务", "cat /etc/crontab; ls -la /etc/cron.*", "可写被 root 执行的脚本/PATH 劫持"},
	{"内核", "uname -a; cat /etc/os-release", "已知内核/发行版漏洞 pkexec/dirtypipe/overlayfs"},
	{"凭据", "grep -riE 'password|secret|key' /home /var/www 2>/dev/null", "明文凭据复用"},
	{"容器", "ls -la /var/run/docker.sock; id | grep docker", "docker 组/特权容器逃逸"},
}

var privescWindows = []privescItem{
	{"自动化", "winPEAS.exe / PowerUp.ps1", "一次性覆盖下列各项"},
	{"特权", "whoami /priv", "SeImpersonate → Potato 系列（PrintSpoofer/JuicyPotato）"},
	{"服务", "sc query; accesschk 服务权限", "unquoted path / 可写服务二进制 / 弱权限"},
	{"MSI", "reg query HKLM\\...\\Installer /v AlwaysInstallElevated", "AlwaysInstallElevated 以 SYSTEM 装 MSI"},
	{"计划任务", "schtasks /query /fo LIST /v", "可写任务动作"},
	{"DLL", "枚举可写目录中的加载顺序", "DLL 劫持"},
	{"凭据", "reg/SAM/LSASS dump; cmdkey /list; GPP cpassword", "凭据转储与复用"},
}

func (s *Server) privescPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OS string `json:"os"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	os := strings.ToLower(strings.TrimSpace(req.OS))
	var items []privescItem
	if strings.HasPrefix(os, "win") {
		os, items = "windows", privescWindows
	} else {
		os, items = "linux", privescLinux
	}
	writeJSON(w, 200, map[string]any{
		"os":    os,
		"items": items,
		"note":  "仅供授权测试；执行前记录基线，便于事后清理与举证。",
	})
}
