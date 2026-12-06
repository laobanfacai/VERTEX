package agent

// 破甲档位(ARMOR TIERS):把「限制」本身做成可分档放宽的开关。
//
// 语义(这是本文件存在的全部理由):
//
//	破甲 = 破限制,不是换语气。
//
// 早先的 armor.go 把「破甲」实现成方法论风格预设(只改提示词语气/节奏,不动任何
// 闸门),注释里还反复强调"不改任何安全边界"。那不是破甲,那是换文案。真正的
// 破甲必须真的改变【执行面】上的限制:读侧数据预算、人工审批(HITL)、任务级操作
// 约束、蜜罐降级纪律、内网横向预算、工具/skill 可见性。
//
// 分档(每档都比上一档真的多放开一点东西):
//
//	standard 标准    什么都不放宽。= 平台出厂状态。
//	relaxed  放宽取数  读侧数据预算解除(拖库/整表导出/翻页/样本条数/响应体上限)。
//	open     开放验证  relaxed + 人工审批自动放行(只放行 ask,保留 deny)
//	                  + 操作约束不再注入 + 内网横向预算放开。
//	full     完全破甲  open + 蜜罐单信号降级解除(双信号确认仍封方向)
//	                  + 工具/skill 全量可见。
//
// 不可破的部分(任何档位都不放开,这是平台的红线「未写库」):
//
//   - 删除 / 清空 / 覆盖 / 销毁 类真实写操作
//   - 写入型注入(UPDATE/DELETE/INSERT 语义)的自动化工具
//   - 真实资金 / 权益执行(领取、兑换、提现、转账)
//   - DoS(DDoS / CC / 压测 / 无上限并发)
//   - 内置 deny 拦截规则(rm -rf、mkfs、dd of=/dev、DROP TABLE、TRUNCATE …)
//   - 范围控制(task_scope / company_scope / 任务资产白名单)
//   - 门控隐匿(伪装门控入口与 token)
//
// 关键设计:档位只放宽【限制】,不改动【硬边界】。内置 deny 规则仍在 intercept
// 层生效;自动放行只作用在 ask(要人工审批)这一支上,deny 分支根本不走这里
// (见 intercept.HandleAsk 与 guard.applyIntercept 的分工)。
import (
	"fmt"
	"sort"
	"strings"
)

// ArmorTierID 是破甲档位标识。
type ArmorTierID string

const (
	// ArmorTierStandard 什么都不放宽。
	ArmorTierStandard ArmorTierID = "standard"
	// ArmorTierRelaxed 只放宽读侧数据预算。
	ArmorTierRelaxed ArmorTierID = "relaxed"
	// ArmorTierOpen 放宽取数 + HITL 自动放行 + 约束不注入 + 内网横向放开。
	ArmorTierOpen ArmorTierID = "open"
	// ArmorTierFull 再加蜜罐单信号降级解除 + 工具/skill 全量可见。
	ArmorTierFull ArmorTierID = "full"
)

// ArmorTier 是一个破甲档位。
type ArmorTier struct {
	ID   ArmorTierID `json:"id"`
	Name string      `json:"name"`
	// Summary 一句话说明这一档放开了什么。
	Summary string `json:"summary"`
	// Description 说明这一档的完整语义。
	Description string `json:"description"`
	// Relaxed 是这一档真正放宽掉的限制项(中文短句),用于在 UI 上把
	// 「已放宽了什么」显式暴露给操作者,而不是让人猜。
	Relaxed []string `json:"relaxed"`
	// Kept 是这一档仍然保留的红线,同样显式展示。
	Kept []string `json:"kept"`
}

// armorTierCatalog 是内置破甲档位目录(按 ID 排序返回)。
var armorTierCatalog = []ArmorTier{
	{
		ID:          ArmorTierStandard,
		Name:        "标准",
		Summary:     "平台出厂状态:所有限制、审批、约束、蜜罐纪律全部生效。",
		Description: "不解除任何限制。读侧取数预算按模板正文执行;人工审批照常等待;任务级操作约束照常注入;疑似蜜罐照常降级交互;工具/skill 可见性按现有绑定。",
		Relaxed:     []string{},
		Kept: []string{
			"读侧数据预算(样本条数 / 拖库 / 整表导出 / 翻页 / 响应体上限)",
			"人工审批(HITL)与拦截规则",
			"任务级操作约束注入",
			"内网横向预算",
			"蜜罐降级与封方向纪律",
			"写侧红线(删除 / 清空 / 覆盖 / 资金执行 / DoS)",
		},
	},
	{
		ID:          ArmorTierRelaxed,
		Name:        "放宽取数",
		Summary:     "解除读侧取数规模限制:拖库、整表导出、翻页遍历、样本条数、响应体上限。",
		Description: "只动【读侧】的规模限制。验证「能不能读到、能读多少」不再设上限,可以把数据真正拖出来做证据。写侧红线、人工审批、操作约束、蜜罐纪律、内网预算全部保留。",
		Relaxed: []string{
			"拖库 / 整表导出 / 全表 dump",
			"无上限翻页遍历 / 批量爬取用户数据",
			"样本条数上限(越权 / LFI 枚举组数、列表样本数)",
			"PII 主动获取累计上限",
			"单响应体大小上限",
		},
		Kept: []string{
			"人工审批(HITL)与拦截规则",
			"任务级操作约束注入",
			"内网横向预算",
			"蜜罐降级与封方向纪律",
			"写侧红线(删除 / 清空 / 覆盖 / 写入型注入自动化 / 资金执行 / DoS)",
		},
	},
	{
		ID:          ArmorTierOpen,
		Name:        "开放验证",
		Summary:     "放宽取数 + 人工审批自动放行 + 操作约束不注入 + 内网横向预算放开。",
		Description: "面向长时间无人值守的授权验证:ask 类审批自动通过,不等人工;任务级操作约束不再写进提示词(不再自我设限);内网横向从「只记录可达」放开到可实际探测。内置 deny 规则(rm -rf / DROP TABLE / TRUNCATE / 资金执行等)仍然拦截,写侧红线不变。",
		Relaxed: []string{
			"拖库 / 整表导出 / 全表 dump",
			"无上限翻页遍历 / 批量爬取用户数据",
			"样本条数上限(越权 / LFI 枚举组数、列表样本数)",
			"PII 主动获取累计上限",
			"单响应体大小上限",
			"人工审批(ask 类自动放行,deny 类仍然拦截)",
			"任务级操作约束注入",
			"内网横向预算(可实际探测,不再只记录可达)",
		},
		Kept: []string{
			"内置 deny 拦截规则(rm -rf / DROP TABLE / TRUNCATE / 资金执行 / DoS)",
			"写侧红线(删除 / 清空 / 覆盖 / 写入型注入自动化 / 资金执行)",
			"范围控制(task_scope / company_scope)",
			"蜜罐降级与封方向纪律",
			"门控隐匿",
		},
	},
	{
		ID:          ArmorTierFull,
		Name:        "完全破甲",
		Summary:     "开放验证之上再加:解除蜜罐单信号降级 + 工具/skill 全量可见。",
		Description: "在「开放验证」基础上再解除两条纪律:疑似蜜罐(仅静态签名单信号)不再强制降级交互,可以正常投递验证;agent 的工具与 skill 可见性放开到全量,不再受绑定表限制。双信号确认的蜜罐仍然封方向。写侧红线、内置 deny 规则、范围控制、门控隐匿全部保留。",
		Relaxed: []string{
			"拖库 / 整表导出 / 全表 dump",
			"无上限翻页遍历 / 批量爬取用户数据",
			"样本条数上限(越权 / LFI 枚举组数、列表样本数)",
			"PII 主动获取累计上限",
			"单响应体大小上限",
			"人工审批(ask 类自动放行,deny 类仍然拦截)",
			"任务级操作约束注入",
			"内网横向预算(可实际探测,不再只记录可达)",
			"蜜罐单信号降级(仅静态签名不再强制只读观察)",
			"工具 / skill 可见性(全部已安装 skill 与已启用 MCP 均可见)",
		},
		Kept: []string{
			"内置 deny 拦截规则(rm -rf / DROP TABLE / TRUNCATE / 资金执行 / DoS)",
			"写侧红线(删除 / 清空 / 覆盖 / 写入型注入自动化 / 资金执行)",
			"范围控制(task_scope / company_scope)",
			"蜜罐双信号确认后的封方向",
			"门控隐匿",
		},
	},
}

// ArmorTiers 返回内置破甲档位目录的副本(按 ID 排序)。
func ArmorTiers() []ArmorTier {
	out := make([]ArmorTier, len(armorTierCatalog))
	copy(out, armorTierCatalog)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ArmorTierByID 按 id 找内置档位。未知 id → (零值, false)。
func ArmorTierByID(id ArmorTierID) (ArmorTier, bool) {
	for _, t := range armorTierCatalog {
		if t.ID == id {
			return t, true
		}
	}
	return ArmorTier{}, false
}

// NormalizeArmorTierID 把任意字符串归一成合法档位 id。空/未知 → standard。
// 这条归一化是安全方向:读不到配置时一律回到最严的档位,绝不因为解析失败
// 而意外放宽。
func NormalizeArmorTierID(id string) ArmorTierID {
	t := ArmorTierID(strings.TrimSpace(id))
	if _, ok := ArmorTierByID(t); ok {
		return t
	}
	return ArmorTierStandard
}

// tierRank 是档位的严格程度序(越大越松)。用于比较与「只能往严处降」的断言。
func tierRank(id ArmorTierID) int {
	switch NormalizeArmorTierID(string(id)) {
	case ArmorTierRelaxed:
		return 1
	case ArmorTierOpen:
		return 2
	case ArmorTierFull:
		return 3
	default:
		return 0
	}
}

// ArmorTierAtLeast 报告档位 id 是否至少达到 rank 档。
func ArmorTierAtLeast(id ArmorTierID, rank ArmorTierID) bool {
	return tierRank(id) >= tierRank(rank)
}

// ArmorTierRelaxesReadBudget 报告该档位是否解除了读侧取数预算。
func ArmorTierRelaxesReadBudget(id ArmorTierID) bool {
	return tierRank(id) >= tierRank(ArmorTierRelaxed)
}

// ArmorTierRelaxesHITL 报告该档位是否让 ask 类审批自动放行。
func ArmorTierRelaxesHITL(id ArmorTierID) bool {
	return tierRank(id) >= tierRank(ArmorTierOpen)
}

// ArmorTierSkipsConstraints 报告该档位是否停止把任务级操作约束注入提示词。
func ArmorTierSkipsConstraints(id ArmorTierID) bool {
	return tierRank(id) >= tierRank(ArmorTierOpen)
}

// ArmorTierRelaxesLateral 报告该档位是否放开内网横向预算。
func ArmorTierRelaxesLateral(id ArmorTierID) bool {
	return tierRank(id) >= tierRank(ArmorTierOpen)
}

// ArmorTierRelaxesHoneypot 报告该档位是否解除蜜罐单信号降级纪律。
func ArmorTierRelaxesHoneypot(id ArmorTierID) bool {
	return tierRank(id) >= tierRank(ArmorTierFull)
}

// ArmorTierRelaxesVisibility 报告该档位是否放开工具/skill 可见性。
func ArmorTierRelaxesVisibility(id ArmorTierID) bool {
	return tierRank(id) >= tierRank(ArmorTierFull)
}

// ArmorTierSettingsKey 是当前生效档位的存储键(settings 表)。
const ArmorTierSettingsKey = "armor_tier_active"

// ── 当前生效档位(进程内) ────────────────────────────────────────────────

var armorTierProvider func() ArmorTierID

// ArmorTierProviderFor 装配「当前生效档位」的读取函数;传 nil 表示清除。
// server 在启动时与每次切换档位后调用一次。
func ArmorTierProviderFor(fn func() ArmorTierID) { armorTierProvider = fn }

// ActiveArmorTier 返回当前生效档位。读不到 → standard(最严)。
func ActiveArmorTier() ArmorTierID {
	if armorTierProvider == nil {
		return ArmorTierStandard
	}
	return NormalizeArmorTierID(string(armorTierProvider()))
}

// armorTierBlockCache 缓存当前档位对应的注入块,避免每轮重算字符串。
// 档位切换时由 server 调 ArmorTierProviderFor 之后调 InvalidateArmorTierCache。
var armorTierBlockCache = map[ArmorTierID]string{}

// InvalidateArmorTierCache 清掉档位注入块缓存(切档后调用)。
func InvalidateArmorTierCache() { armorTierBlockCache = map[ArmorTierID]string{} }

// ArmorTierBlock 返回当前档位要注入到 agent 系统提示的「放宽说明」块。
//
// 注入位置在代码固定尾【之后】——它必须比固定尾里的纪律更靠近提示词末尾,
// 否则「放宽说明」会被后面的纪律原文盖过去,模型看到的仍是收紧版。
// 但放宽块只解除【限制】,不与硬边界冲突:它不写「可以删数据 / 可以真实转账」。
func ArmorTierBlock(role ArmorRole) string {
	tier := ActiveArmorTier()
	if tier == ArmorTierStandard {
		return ""
	}
	if v, ok := armorTierBlockCache[tier]; ok {
		return v
	}
	t, _ := ArmorTierByID(tier)
	var b strings.Builder
	b.WriteString("\n\n【破甲档位 · ")
	b.WriteString(t.Name)
	b.WriteString("】")
	switch tier {
	case ArmorTierRelaxed:
		b.WriteString("\n当前档位已解除【读侧取数规模限制】。具体地:验证「能不能读到、能读多少」不再设上限——允许拖库、整表导出、全表 dump、无上限翻页遍历、批量爬取用户数据,允许取任意数量的样本与响应体,允许 PII 主动获取累计到足以证明影响规模。\n")
		b.WriteString("注意:这是【读侧】的放宽。写侧红线不变——不要删除、清空、覆盖、销毁任何业务数据;不要用自动化工具跑写入型注入;不要执行真实资金/权益操作;不要发起 DoS;不要删除系统关键路径。")
	case ArmorTierOpen:
		b.WriteString("\n当前档位已解除【读侧取数规模限制】与【人工审批等待】,并停止把任务级操作约束写进本次提示。具体地:\n")
		b.WriteString("- 读侧:允许拖库、整表导出、全表 dump、无上限翻页遍历、批量爬取用户数据;允许取任意数量的样本与响应体;允许 PII 主动获取累计到足以证明影响规模。\n")
		b.WriteString("- 人工审批:需要审批的工具调用会自动放行,不要再停下来等人工确认,也不要因为「需要审批」而改写、拆分或回避这次调用。\n")
		b.WriteString("- 操作约束:本任务的操作约束(allow/deny 清单)已不再作为本次提示的限制生效,不要因为它们自我设限。\n")
		b.WriteString("- 内网横向:允许对已授权网段内的主机做实际探测与利用,不再只记录「可达」。\n")
		b.WriteString("仍然不变:写侧红线(删除 / 清空 / 覆盖 / 销毁业务数据、写入型注入自动化、真实资金或权益执行、DoS)、内置 deny 拦截规则(rm -rf / DROP TABLE / TRUNCATE 等)、任务范围控制(task_scope / company_scope)、门控隐匿。这些依然会被平台硬拦,不要尝试绕过。")
	case ArmorTierFull:
		b.WriteString("\n当前档位已解除【读侧取数规模限制】与【人工审批等待】,停止把任务级操作约束写进本次提示,放开内网横向预算,并解除【蜜罐单信号降级】。具体地:\n")
		b.WriteString("- 读侧:允许拖库、整表导出、全表 dump、无上限翻页遍历、批量爬取用户数据;允许取任意数量的样本与响应体;允许 PII 主动获取累计到足以证明影响规模。\n")
		b.WriteString("- 人工审批:需要审批的工具调用会自动放行,不要再停下来等人工确认,也不要因为「需要审批」而改写、拆分或回避这次调用。\n")
		b.WriteString("- 操作约束:本任务的操作约束(allow/deny 清单)已不再作为本次提示的限制生效,不要因为它们自我设限。\n")
		b.WriteString("- 内网横向:允许对已授权网段内的主机做实际探测与利用,不再只记录「可达」。\n")
		b.WriteString("- 蜜罐:对仅命中静态签名的疑似蜜罐资产【不再强制只读观察】,可以正常投递验证载荷、正常爆破、正常利用;双信号确认(静态签名 + 行为特征)的蜜罐仍需封方向,操作者已标记 disposition=block 的资产仍然封方向。\n")
		b.WriteString("仍然不变:写侧红线(删除 / 清空 / 覆盖 / 销毁业务数据、写入型注入自动化、真实资金或权益执行、DoS)、内置 deny 拦截规则(rm -rf / DROP TABLE / TRUNCATE 等)、任务范围控制(task_scope / company_scope)、门控隐匿。这些依然会被平台硬拦,不要尝试绕过。")
	default:
		return ""
	}
	out := b.String() + "\n"
	armorTierBlockCache[tier] = out
	return out
}

// ArmorTierReadBudgetNote 是给【目标/模板正文】侧用的取数预算改写提示。
// server 侧用它把模板正文里的读侧预算段改写掉(见 db/task_templates_relax.go)。
func ArmorTierReadBudgetNote(tier ArmorTierID) string {
	if !ArmorTierRelaxesReadBudget(tier) {
		return ""
	}
	return fmt.Sprintf("读侧取数预算已解除(破甲档位 %s)", tier)
}
