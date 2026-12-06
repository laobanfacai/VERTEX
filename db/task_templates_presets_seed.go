package db

// 快速启动预设对应的详细任务模版(作业书)。
//
// 与 task_templates_seed.json 的分工:
//   - task_templates_seed.json  = 平台通用模版(移动端/小程序/Web/EXE/测绘/演练/SRC/高权限)
//   - 本文件                   = 快速启动栏那 8 个预设一一对应的详细作业书
//     (我不确定·全流程 / 仅侦察 / Web 应用 / 内网横向 / 打后台 / 取订单料 / 拖数据库 / 打到出金)
//
// 为什么不直接复用 task_templates_seed.json:那批模版是「按技术栈分」的,而快速启动栏
// 是「按作业意图分」的(打后台 = 访问控制审计,拖数据库 = 取数边界评估)。两者粒度不
// 同,粒度不同就各写一份,避免把「Web 渗透」这种泛用模版硬塞给「打到出金」这种
// 具体业务线。
//
// 这些模版只写【方法论】,不写授权声明:授权范围、测试账号、允许工具由操作者在任务
// 里给。模版里所有「验证」都写成「在授权范围内验证」,并且对资金/数据类操作一律
// 只做逻辑判定、不落地真实变更——与平台既有的写入类限制一致。

// builtinTaskTemplatesV5Keys 是 v5 增量门要补的内置模版 nkey(快速启动预设作业书)。
// 规则同 v2/v4:只补新 nkey,不复活用户删过的旧模版。
var builtinTaskTemplatesV5Keys = []string{
	"preset_full_flow",
	"preset_recon_only",
	"preset_web_app",
	"preset_internal_lateral",
	"preset_admin_panel",
	"preset_order_data",
	"preset_db_access",
	"preset_payment_flow",
}

// presetTemplateRows 返回这批作业书模版行(正文见 task_templates_presets_content.go)。
func presetTemplateRows() []taskTemplateSeed {
	return presetTemplateSeedRows()
}
