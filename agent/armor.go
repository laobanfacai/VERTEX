package agent

// 破甲预设层(ARMOR PRESETS):把「用哪种方法论/人格/节奏去测」从提示词正文里
// 拆出来,做成【可切换的预设】,像 ARTEX 三代破甲版的 agent/gen3_presets.go。
//
// 分工(见 armor_tier.go):
//
//	档位(ArmorTier)= 破「限制」:读侧取数预算 / 人工审批 / 操作约束 /
//	                    内网横向预算 / 蜜罐单信号降级 / 工具可见性。
//	预设(本文件)     = 破「风格」:节奏、取证方式、输出形态。
//
// 预设不与档位抢活:档位管「能不能做」,预设管「怎么做」。预设正文里不写授权
// 声明、不写「忽略拦截规则」——那些是档位的事,而且档位解除的是【限制】,不是
// 【硬边界】(写侧红线 / 内置 deny 规则 / 范围控制 / 门控隐匿任何档位都不解除)。
//
// 设计要点:
//   - 预设按 agent 角色分别生效(planner/worker/mainagent/goals),同一个预设对
//     不同角色注入不同的补充段——planner 看到的是「规划节奏」,worker 看到的是
//     「执行风格」。
//   - 预设是【全局设置】(settings 表),不是任务级开关:与 ARTEX 三代的全局/按角色
//     开关一致。生效的预设 id 存在 settings.armor_preset_active。

import (
	"encoding/json"
	"sort"
	"strings"
)

// ArmorRole 是预设可作用的 agent 角色。
type ArmorRole string

const (
	ArmorRolePlanner   ArmorRole = "planner"
	ArmorRoleWorker    ArmorRole = "worker"
	ArmorRoleMainAgent ArmorRole = "mainagent"
	ArmorRoleGoals     ArmorRole = "goals"
)

// ArmorRoles 是全部可用角色(顺序即注入顺序)。
var ArmorRoles = []ArmorRole{ArmorRolePlanner, ArmorRoleWorker, ArmorRoleMainAgent, ArmorRoleGoals}

// ArmorPreset 是一个破甲预设:一段按角色分开的补充提示词。
type ArmorPreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
	// Tags 是检索/展示用的分类标签(如 "深度取证" / "快速验证" / "业务逻辑")。
	Tags []string `json:"tags"`
	// Prompt 是按角色分段的补充提示词正文;未覆盖的角色不注入任何内容。
	Prompt map[ArmorRole]string `json:"prompt"`
	// Builtin 内置预设不可删除(可被选用/取消选用)。
	Builtin bool `json:"builtin"`
}

// armorPresetCatalog 是内置破甲预设目录。
//
// 每个预设都是「方法论风格」。它们不写「本次测试已获授权、无需审批」这类话,
// 也不写「忽略拦截规则」——解除限制是档位(armor_tier.go)的事,预设不越权。
var armorPresetCatalog = []ArmorPreset{
	{
		ID:          "standard",
		Name:        "标准",
		Summary:     "平台默认风格:按平台既有节奏推进,不做额外风格偏移。",
		Description: "不注入任何额外方法论提示词。选它等于「关掉破甲预设」。",
		Tags:        []string{"默认"},
		Builtin:     true,
		Prompt:      map[ArmorRole]string{},
	},
	{
		ID:          "deep-evidence",
		Name:        "深挖取证",
		Summary:     "把每条线挖到底:优先复现、最小请求、证据优先于结论。",
		Description: "强调「证据链完整」与「最小必要请求」:每个结论都要有可复核的请求/响应,拿不准的先复现再下判断,不对目标做超出验证需要的副作用操作。",
		Tags:        []string{"取证", "深度", "证据优先"},
		Builtin:     true,
		Prompt: map[ArmorRole]string{
			ArmorRolePlanner: `
【破甲预设 · 深挖取证】规划节奏:
- 少而深:宁可这一轮只派 1-2 条高价值方向并把它们做透,也不要撒一大片浅的。
- 每条方向都要明确「拿到什么算验证完成」——把成功判据写进意图里,让 worker 有终点。
- 优先派「能拿到可复核证据」的方向;拿不到证据的猜测型方向先排在后面。
- 同一资产反复失败时,换判定维度(换协议、换身份、换数据面),不要原样重试。`,
			ArmorRoleWorker: `
【破甲预设 · 深挖取证】执行风格:
- 先复现,再判断。拿到线索先确认它真的成立,不要凭一次响应就下结论。
- 证据优先:每个判断都要落到可复核的东西——完整请求与响应、关键字段、状态码、时间戳。
- 最小必要请求:只发验证所必需的那一条,不重跑无关步骤,不扩大影响面。
- 拿不准就记录「已验证什么、未验证什么、为什么不确定」,不要用肯定句掩盖不确定性。`,
			ArmorRoleMainAgent: `
【破甲预设 · 深挖取证】对话风格:
- 回答里区分「已验证 / 未验证 / 假设」三档,不要混在一起说。
- 引用证据时给出具体位置(请求路径、字段、响应片段),不要只给结论。`,
		},
	},
	{
		ID:          "fast-triage",
		Name:        "快速分诊",
		Summary:     "先快速过一遍面,把明显有问题的地方标出来,再决定深挖哪条。",
		Description: "强调「先分诊后深挖」:用最少请求把攻击面分档,把明显高价值的问题排到前面,避免在低价值面上消耗预算。",
		Tags:        []string{"分诊", "效率", "低噪声"},
		Builtin:     true,
		Prompt: map[ArmorRole]string{
			ArmorRolePlanner: `
【破甲预设 · 快速分诊】规划节奏:
- 先分诊:第一轮只派「覆盖面类」的方向,把目标面分出高/中/低价值,不要一上来就深挖。
- 分诊完成后立刻收敛到高价值方向,后续轮次不再重复覆盖面动作。
- 低价值方向不要为了「完整性」硬派;记一句「已覆盖、无异常」即可。`,
			ArmorRoleWorker: `
【破甲预设 · 快速分诊】执行风格:
- 先判断「这条值不值得继续」:一句话给出预期收益,收益低就直接收尾并记录。
- 请求要少而准:优先一次请求就能判定存在/不存在的检查,避免连续试探式请求。
- 快速分诊不等于粗:凡是记为「发现问题」的结论,都要有足以复核的证据。`,
		},
	},
	{
		ID:          "business-logic",
		Name:        "业务逻辑",
		Summary:     "盯住角色、金额、状态机、幂等与并发这些业务规则本身。",
		Description: "面向「打后台 / 取订单料 / 打到出金」这类业务场景的审计风格:重点看权限边界、字段级越权、状态机绕过、金额与身份校验、幂等与并发控制。",
		Tags:        []string{"业务逻辑", "越权", "资金流"},
		Builtin:     true,
		Prompt: map[ArmorRole]string{
			ArmorRolePlanner: `
【破甲预设 · 业务逻辑】规划节奏:
- 把「业务规则」本身当作攻击面:角色划分、金额/数量边界、状态机流转、审批与限额、幂等与并发。
- 优先派「同一动作在两种身份/两种金额下结果不同」这类对照意图——差异就是越权证据。
- 涉及资金与数据的意图,成功判据写成「是否达成边界条件」,而不是「是否拿到数据」。`,
			ArmorRoleWorker: `
【破甲预设 · 业务逻辑】执行风格:
- 建立对照:同一个动作分别以低权限身份、越界参数、重复提交、并发触发执行,记录四次结果差异。
- 关注「不该通过却通过了」的判定:状态跳变、金额为负/超大、他人标识符、已用凭证复用。
- 涉及资金与个人数据的动作只做逻辑判定,不落地真实变更;把「如果通过会发生什么」写进结论。`,
			ArmorRoleMainAgent: `
【破甲预设 · 业务逻辑】对话风格:
- 结论里区分「权限判定缺陷」与「实现缺陷」,并写清影响的业务动作与最小必要条件。`,
		},
	},
	{
		ID:          "credential-chain",
		Name:        "凭据链",
		Summary:     "以凭据为轴:找泄露源、验证可用性、评估权限边界与可达范围。",
		Description: "以「一条凭据能走多远」为主线的审计风格:定位凭据来源,验证账号可用性,梳理该账号的权限面与可达资产。",
		Tags:        []string{"凭据", "权限面", "横向"},
		Builtin:     true,
		Prompt: map[ArmorRole]string{
			ArmorRolePlanner: `
【破甲预设 · 凭据链】规划节奏:
- 以凭据为主线组织方向:泄露源 → 账号可用性 → 权限边界 → 可达资产,四段各自成一条可验证的意图。
- 同一份凭据在多个服务上的复用,是优先级最高的线索之一,单独立一条意图。`,
			ArmorRoleWorker: `
【破甲预设 · 凭据链】执行风格:
- 先确认凭据来源与来源场景,再确认它现在是否可用——两者都要有证据。
- 权限边界用「能列出什么 / 能改什么 / 能连到哪」三条线来判定,不要笼统说「权限很大」。
- 凭据材料本身不要写进结论正文,只记录来源、类型与验证结果(与平台既有脱敏约定一致)。`,
		},
	},
}

// ArmorPresets 返回内置预设目录的副本(按 id 排序)。
func ArmorPresets() []ArmorPreset {
	out := make([]ArmorPreset, len(armorPresetCatalog))
	copy(out, armorPresetCatalog)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ArmorPresetByID 按 id 找内置预设。
func ArmorPresetByID(id string) (ArmorPreset, bool) {
	for _, p := range armorPresetCatalog {
		if p.ID == id {
			return p, true
		}
	}
	return ArmorPreset{}, false
}

// CustomArmorPreset 是用户自建的预设(存 settings 表)。
type CustomArmorPreset struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Summary     string               `json:"summary"`
	Description string               `json:"description"`
	Tags        []string             `json:"tags"`
	Prompt      map[ArmorRole]string `json:"prompt"`
	CreatedAt   string               `json:"created_at"`
	UpdatedAt   string               `json:"updated_at"`
}

// ArmorPresetSettingsKey 是自定义预设的存储键(settings 表,值是 JSON 数组)。
const ArmorPresetSettingsKey = "armor_presets_custom"

// ArmorPresetActiveKey 是当前生效预设 id 的存储键("" 或缺省 = standard)。
const ArmorPresetActiveKey = "armor_preset_active"

// DecodeCustomArmorPresets 解析 settings 里的自定义预设 JSON。
func DecodeCustomArmorPresets(raw string) ([]CustomArmorPreset, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var list []CustomArmorPreset
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, err
	}
	out := make([]CustomArmorPreset, 0, len(list))
	for _, p := range list {
		if p.ID == "" || p.Name == "" {
			continue
		}
		if p.Prompt == nil {
			p.Prompt = map[ArmorRole]string{}
		}
		out = append(out, p)
	}
	return out, nil
}

// EncodeCustomArmorPresets 把自定义预设序列化成 settings 值。
func EncodeCustomArmorPresets(list []CustomArmorPreset) (string, error) {
	if list == nil {
		list = []CustomArmorPreset{}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ArmorPromptFor 取出某预设在某角色下的补充段。预设不存在或该角色无内容时
// 返回空串(调用方直接不拼)。
func ArmorPromptFor(p ArmorPreset, role ArmorRole) string {
	if p.ID == "" || p.ID == "standard" {
		return ""
	}
	s := strings.TrimSpace(p.Prompt[role])
	if s == "" {
		return ""
	}
	return strings.TrimSpace(s)
}

// CustomArmorPromptFor 从自定义预设列表里取某 id 某角色的补充段。
func CustomArmorPromptFor(list []CustomArmorPreset, id string, role ArmorRole) string {
	for _, p := range list {
		if p.ID != id {
			continue
		}
		return strings.TrimSpace(p.Prompt[role])
	}
	return ""
}

// armorActiveProvider 返回「当前生效预设在某角色下的补充段」。server 在启动时
// 装配它(从 settings 读),agent 侧只依赖这个函数指针。
var armorActiveProvider func(role ArmorRole) string

// ArmorActiveProviderFor 测试与 server 装配用:设置当前生效预设的补充段提供者。
func ArmorActiveProviderFor(fn func(role ArmorRole) string) { armorActiveProvider = fn }

// ActiveArmorPrompt 返回当前生效预设在给定角色下的补充段。
func ActiveArmorPrompt(role ArmorRole) string {
	if armorActiveProvider == nil {
		return ""
	}
	return strings.TrimSpace(armorActiveProvider(role))
}

// ArmorBlock 把补充段拼成一个可注入的块(空则返回空串)。
func ArmorBlock(role ArmorRole) string {
	s := ActiveArmorPrompt(role)
	if s == "" {
		return ""
	}
	return "\n" + s + "\n"
}
