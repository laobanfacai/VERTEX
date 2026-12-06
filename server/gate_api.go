package server

import (
	"net/http"
)

// 伪装门控的状态与入口轮换 API(供管理端展示与应急处置)。
//
// 边界说明(与整个平台的处置原则一致):
//   - 这一层是【隐匿层】,不是认证层。门控挡的是自动化指纹匹配(fofa/shodan/
//     quake),JWT 才是认证。两道互不替代,本文件不会因为门控状态而放宽任何
//     认证、审批、拦截、范围控制。
//   - 握手口令(token)永远不下发到前端。默认配置下口令 = 入口路径去掉 "g-"
//     前缀,把路径原样交给前端等于交出口令。所以路径字段只对 admin 可见,
//     响应体里根本没有 token 字段。
//   - 轮换入口 = 换门 + 旧 cookie 全失效(靠 cookie 里的世代号 epoch)。
//     这是入口泄漏时的标准应急动作。

// gateStatus 返回门控状态。入口路径只对 admin 下发。
func (s *Server) gateStatus(w http.ResponseWriter, r *http.Request) {
	// 非 admin 只拿到"开/关 + 参数",拿不到入口路径。
	writeJSON(w, 200, s.gate.status(isAdmin(r)))
}

// gateRotate 轮换入口路径与握手口令,并让所有已签发的门控 cookie 失效。
// 仅 admin 可操作(入口是隐匿层的第一道资产,不能让 operator/viewer 拿到)。
func (s *Server) gateRotate(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		writeErr(w, 403, "仅管理员可轮换门控入口")
		return
	}
	if s.gate == nil {
		writeErr(w, 409, "门控未启用(监听地址是回环,或 WSARTEX_GATE=off),没有可轮换的入口")
		return
	}
	newPath, err := s.gate.rotate()
	if err != nil {
		writeErr(w, 500, "入口轮换失败: "+err.Error())
		return
	}
	// 审计留痕:谁在什么时候换了门。
	if s.m != nil && s.m.pg != nil {
		s.m.pg.RecordAudit(auditActor(r), "gate", "rotate", "success", clientIP(r),
			"轮换伪装门控入口", map[string]any{"new_path": newPath})
	}
	writeJSON(w, 200, map[string]any{
		"ok":     true,
		"path":   newPath,
		"notice": "旧入口路径与所有已签发的门控 cookie 已立即失效,需要用新入口重新握手登录。",
	})
}
