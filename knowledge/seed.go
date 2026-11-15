package knowledge

import (
	"context"
	"strings"

	"wsartex/db"
)

// 内置全局知识库种子：一组高价值的漏洞方法论 / 修复 playbook，覆盖 OWASP 常见类别
// 与若干 CTF 方向。开机幂等播种（按标题去重），为「修复建议 RAG」和 agent 的
// search_knowledge 工具提供开箱即用的语料。内容为中文 markdown，离线固定文本。

// SeedDoc 是一条内置知识文档。
type SeedDoc struct {
	Category string
	Title    string
	Content  string
}

// DefaultGlobalDocs 返回内置的全局知识文档集合。新增条目直接追加即可，
// 播种逻辑按标题去重，老库不会被覆盖。
func DefaultGlobalDocs() []SeedDoc {
	return []SeedDoc{
		{
			Category: "Web/注入",
			Title:    "SQL 注入 — 识别与修复 playbook",
			Content: `# SQL 注入（SQLi）

## 原理
应用把未经校验的输入拼接进 SQL 语句，攻击者可改写查询语义，读取/篡改数据或执行命令。

## 识别
- 单引号、注释符（-- #）、布尔（' OR 1=1 --）、时间盲注（SLEEP/pg_sleep/WAITFOR DELAY）造成响应差异。
- 报错回显含 SQL 片段、ODBC/JDBC 异常。
- UNION 列数探测、堆叠查询。

## 利用要点
- 判类型：报错注入、布尔盲注、时间盲注、UNION、带外（DNS/HTTP）。
- 指纹数据库（MySQL/PostgreSQL/MSSQL/Oracle），用各自语法读 information_schema、版本、当前用户。
- 文件读写与 RCE：MySQL INTO OUTFILE、MSSQL xp_cmdshell、PostgreSQL COPY/large object。

## 修复建议
- 参数化查询 / 预编译语句（prepared statement），严禁字符串拼接。
- ORM 的原生 SQL 入口同样参数化；白名单校验表名/列名/排序方向等不可参数化的部分。
- 最小权限数据库账号，关闭危险扩展（xp_cmdshell、COPY FROM PROGRAM）。
- WAF 仅作纵深防御，不替代参数化。

## 参考
CWE-89；OWASP Top 10 A03:2021 Injection。`,
		},
		{
			Category: "Web/注入",
			Title:    "跨站脚本 XSS — 识别与修复 playbook",
			Content: `# 跨站脚本（XSS）

## 原理
不可信数据未经编码进入 HTML/JS 上下文，在受害者浏览器执行攻击者脚本。

## 分类
- 反射型：payload 随请求返回。
- 存储型：payload 落库后对所有访问者生效，危害最高。
- DOM 型：客户端 JS 用 location/innerHTML 等汇聚点处理输入。

## 识别
- 回显点测试 <script>、"><img src=x onerror=alert(1)>、javascript: 伪协议。
- 关注 innerHTML、document.write、eval、setAttribute 等 sink。

## 修复建议
- 按输出上下文做编码：HTML 实体、属性、JS、URL、CSS 各不相同。
- 优先使用框架自动转义（React/Vue 默认转义），避免 dangerouslySetInnerHTML。
- 启用 CSP（script-src 白名单 / nonce），HttpOnly + SameSite Cookie 降低窃取影响。
- 富文本用成熟库做 sanitization（DOMPurify）。

## 参考
CWE-79；OWASP A03。`,
		},
		{
			Category: "Web/SSRF",
			Title:    "服务端请求伪造 SSRF — 识别与修复 playbook",
			Content: `# 服务端请求伪造（SSRF）

## 原理
服务端按用户可控的 URL 发起请求，攻击者借此访问内网、云元数据或本地服务。

## 识别
- 任何“服务端去取 URL”的功能：预览、导入、webhook、图片抓取、PDF 渲染。
- 探测 http://127.0.0.1、http://169.254.169.254/latest/meta-data/（云元数据）、内网段。
- blind SSRF 用带外（OOB）回连确认：唯一子域 DNS/HTTP 探针。

## 利用要点
- 云元数据窃取临时凭证（AWS IMDSv1、GCP metadata、Azure IMDS）。
- 协议走私：file://、gopher://（打 Redis/MySQL）、dict://。
- 绕过：十进制/十六进制 IP、@ 混淆、短链/重定向、DNS rebinding。

## 修复建议
- 目标地址白名单（协议+域名+端口），拒绝内网段与元数据地址。
- 解析后校验（防 DNS rebinding：解析一次并对解析结果做连接），禁用跟随重定向或对重定向目标再校验。
- 云上启用 IMDSv2，限制出网。

## 参考
CWE-918；OWASP A10:2021 SSRF。`,
		},
		{
			Category: "Web/命令执行",
			Title:    "命令注入 / RCE — 识别与修复 playbook",
			Content: `# 命令注入与远程代码执行（RCE）

## 原理
用户输入进入 shell / 解释器 / 反序列化 / 模板，导致任意命令或代码执行。

## 识别
- 命令拼接：; | && $() 反引号 换行，配合 OOB（curl 唯一子域、DNS）确认盲执行。
- 模板注入（SSTI）、表达式注入（OGNL/SpEL/EL）、反序列化入口。

## 利用要点
- 回显/盲打/带外三种确认方式。
- 落地反弹 shell、写 webshell、读取敏感文件。

## 修复建议
- 不要调用 shell；用参数数组形式的 exec（execve），避免 shell 解析。
- 严格输入白名单，避免把输入作为代码/模板/表达式求值。
- 反序列化：使用安全格式（JSON）而非原生序列化，或启用类白名单。
- 最小权限运行、容器隔离、出网限制。

## 参考
CWE-78 / CWE-94；OWASP A03。`,
		},
		{
			Category: "Web/访问控制",
			Title:    "失效的访问控制与 IDOR — 识别与修复 playbook",
			Content: `# 失效的访问控制 / IDOR

## 原理
服务端对“当前用户是否有权访问该对象/操作”校验缺失或仅靠前端，导致越权。

## 识别
- 把资源 id（数值/UUID）换成别人的，看是否能读/改（水平越权）。
- 低权限账号访问管理接口（垂直越权）。
- 隐藏接口、强制浏览、方法篡改（GET→PUT/DELETE）。

## 修复建议
- 每个请求在服务端按“主体-对象-动作”做授权校验，默认拒绝。
- 用不可预测标识不替代授权（混淆非防护）。
- 统一的集中式鉴权中间件，覆盖所有数据访问路径与批量接口。
- 日志记录越权尝试。

## 参考
CWE-639 / CWE-285；OWASP A01:2021 Broken Access Control。`,
		},
		{
			Category: "Web/认证",
			Title:    "JWT 常见缺陷 — 识别与修复 playbook",
			Content: `# JWT 安全

## 常见缺陷
- alg=none 被接受（无签名）。
- 对称/非对称混淆：用 RS256 的公钥当 HS256 密钥伪造签名。
- 弱 HMAC 密钥可爆破；密钥硬编码/泄露。
- 不校验 exp/aud/iss；无吊销机制。

## 识别与利用
- 改 header alg=none、去签名段。
- 已知公钥时尝试 HS256 伪造。
- 字典爆破弱 secret（jwt_tool / hashcat 模式 16500）。

## 修复建议
- 固定算法白名单，服务端不信任 token 里的 alg。
- 使用高熵密钥（≥256bit）或正确的非对称密钥管理。
- 校验 exp/nbf/aud/iss；敏感场景加服务端会话或黑名单吊销。

## 参考
CWE-347；RFC 8725 JWT BCP。`,
		},
		{
			Category: "Web/文件",
			Title:    "路径穿越与任意文件读取 — 修复 playbook",
			Content: `# 路径穿越 / LFI

## 原理
文件路径受用户控制且未规范化，../ 穿越目录读取或包含任意文件。

## 识别
- ../../etc/passwd、编码变体（%2e%2e%2f、..%c0%af）、绝对路径、空字节（老环境）。
- PHP 包含链：php://filter 读源码、data:// 执行。

## 修复建议
- 规范化路径后校验必须落在允许的根目录内（canonical path 前缀校验）。
- 用白名单映射（id→固定文件名）而非直接拼接用户路径。
- 下载接口禁止目录穿越字符，去除绝对路径与盘符。

## 参考
CWE-22 / CWE-98。`,
		},
		{
			Category: "Web/文件",
			Title:    "任意文件上传 — 识别与修复 playbook",
			Content: `# 文件上传漏洞

## 原理
上传校验不足导致可上传可执行文件（webshell）或覆盖关键文件。

## 识别/绕过
- 扩展名大小写、双扩展、.phtml/.php5、截断、Content-Type 伪造、magic bytes 混淆。
- 解析漏洞（Nginx/Apache 配置不当、.htaccess 上传）。

## 修复建议
- 白名单扩展名 + 服务端重命名随机文件名；存储目录禁止执行（独立域/对象存储）。
- 校验真实 MIME 与内容特征，不信任客户端 Content-Type。
- 限制大小、隔离病毒扫描、图片二次渲染去除夹带。

## 参考
CWE-434。`,
		},
		{
			Category: "Web/XXE",
			Title:    "XML 外部实体 XXE — 修复 playbook",
			Content: `# XML 外部实体（XXE）

## 原理
XML 解析器处理外部实体，导致任意文件读取、SSRF、拒绝服务。

## 识别
- 任何吃 XML 的入口：SOAP、SAML、文档解析、SVG、Office 文件。
- 注入 <!DOCTYPE ... SYSTEM "file:///etc/passwd"> 或 OOB 外部 DTD。

## 修复建议
- 禁用 DTD / 外部实体（各语言解析器的 disallow-doctype / FEATURE_SECURE_PROCESSING）。
- 优先用 JSON；必须 XML 时用加固后的解析配置。

## 参考
CWE-611；OWASP A05。`,
		},
		{
			Category: "Web/SSTI",
			Title:    "服务端模板注入 SSTI — 识别与修复 playbook",
			Content: `# 服务端模板注入（SSTI）

## 原理
用户输入进入模板引擎被当作模板代码求值，常可升级为 RCE。

## 识别
- 探针 {{7*7}} / ${7*7} / #{7*7} 回显 49 等。
- 指纹引擎（Jinja2、Twig、Freemarker、Velocity、Thymeleaf）后走各自的 RCE 链。

## 修复建议
- 绝不把用户输入作为模板来源；用变量插值传数据，模板固定。
- 沙箱模式仍有逃逸风险，首选架构上隔离。

## 参考
CWE-1336 / CWE-94。`,
		},
		{
			Category: "Web/其它",
			Title:    "CSRF 与开放重定向 — 修复 playbook",
			Content: `# CSRF 与开放重定向

## CSRF
- 原理：借用户已认证会话发起非预期状态变更请求。
- 修复：同步器 token（不可预测、每会话/每请求）、SameSite=Lax/Strict Cookie、校验 Origin/Referer、敏感操作二次确认。

## 开放重定向
- 原理：重定向目标用户可控，用于钓鱼/OAuth token 窃取。
- 修复：目标白名单或仅允许站内相对路径；拒绝 // 和绝对外链。

## 参考
CWE-352 / CWE-601。`,
		},
		{
			Category: "通用",
			Title:    "敏感信息泄露与密钥管理 — 修复 playbook",
			Content: `# 敏感信息泄露

## 常见来源
- 前端 JS / source map 里的密钥、内部接口。
- git 历史、.env、备份文件、目录列表、调试页、堆栈回显。
- 云存储桶公开可读、API 返回多余字段。

## 识别
- JS 端点与密钥扫描、git 历史检索、常见备份后缀枚举（.bak .old .zip）。

## 修复建议
- 密钥入密管（KMS/vault），绝不进代码/前端；泄露即轮换。
- 关闭生产调试与详细报错、目录列举；最小化 API 返回字段。
- CI 加密钥扫描；桶策略最小权限。

## 参考
CWE-200 / CWE-798。`,
		},
		{
			Category: "CTF/Pwn",
			Title:    "CTF Pwn — 栈溢出利用速查",
			Content: `# 栈溢出利用（CTF pwn）

## 流程
1. 确认保护：checksec（NX、Canary、PIE、RELRO）。
2. 找溢出点与偏移：cyclic 模式定位返回地址偏移。
3. 控制流劫持：
   - 无 NX：栈上 shellcode。
   - NX+无 PIE：ret2text / ret2plt / ret2libc（泄露 libc 地址→system("/bin/sh")）。
   - 有 Canary：先泄露 canary 或格式化字符串绕过。
   - 全保护：ret2csu / ROP 链 + 泄露。
4. libc 版本用泄露地址查 libc-database，解析 system/binsh 偏移。

## 工具
pwntools（cyclic、ELF、ROP、p64）、one_gadget、ropper、gdb+pwndbg。

## 参考
栈布局、GOT/PLT、ASLR 绕过。`,
		},
		{
			Category: "CTF/Crypto",
			Title:    "CTF Crypto — RSA 常见攻击速查",
			Content: `# RSA 常见攻击（CTF crypto）

## 场景与手法
- 小 e（e=3）且无填充：直接开方 / 多消息 Håstad 广播（CRT + 开方）。
- 共模攻击：同 n 不同 e 且 gcd(e1,e2)=1，扩展欧几里得组合明文。
- n 可分解：小因子（trial / Pollard rho）、费马分解（p,q 相近）、已知部分比特（Coppersmith）。
- 低私钥 d：Wiener 攻击（d 小于 n^0.25）。
- 公开 p/q 泄露或 FactorDB 命中。

## 工具
RsaCtfTool、sage（Coppersmith、small_roots）、FactorDB、gmpy2。

## 参考
数论基础：欧拉函数、CRT、模逆。`,
		},
		{
			Category: "CTF/Web",
			Title:    "CTF Web — 快速解题检查清单",
			Content: `# CTF Web 检查清单

## 侦察
- 查看源码/注释、robots.txt、.git/.svn 泄露、备份文件、常见后台路径。
- Cookie/JWT、隐藏参数、HTTP 方法、响应头（框架指纹）。

## 常见考点
- SQLi / XSS / SSTI / SSRF / 文件包含 / 上传 / 反序列化 / JWT 伪造 / 竞态条件。
- 逻辑漏洞：越权、验证码/短信轰炸、价格篡改、顺序绕过。
- 源码审计类：审 PHP/Python/Node 源，找危险函数（eval、system、pickle、include）。

## 带外
- blind 场景用唯一子域 DNS/HTTP 回连确认（SSRF/RCE/XXE）。

## flag
- 常见位置：/flag、环境变量、数据库、源码常量；格式 flag{...}。`,
		},
	}
}

// SeedGlobalDocs 幂等地把内置全局文档播种进知识库：按标题去重，只补缺失项；
// 语义就绪时顺带索引新文档（否则关键词模式直接读 content，无需索引）。返回新增条数。
func (s *Service) SeedGlobalDocs(ctx context.Context) (int, error) {
	if s == nil || s.pg == nil {
		return 0, nil
	}
	existing, err := s.pg.ListKnowledgeDocs("global", 0)
	if err != nil {
		return 0, err
	}
	have := make(map[string]bool, len(existing))
	for _, d := range existing {
		have[normalizeSeedTitle(d.Title)] = true
	}
	semantic := s.SemanticReady()
	added := 0
	for _, doc := range DefaultGlobalDocs() {
		if have[normalizeSeedTitle(doc.Title)] {
			continue
		}
		id, aerr := s.pg.AddKnowledgeDoc(&db.KnowledgeDoc{
			Scope:    "global",
			Category: doc.Category,
			Title:    doc.Title,
			Content:  doc.Content,
			Source:   "seed",
		})
		if aerr != nil {
			return added, aerr
		}
		added++
		if semantic {
			if ierr := s.IndexDoc(ctx, id); ierr != nil {
				// 索引失败不回滚文档：关键词模式仍可命中，下次 Reindex 可补。
				return added, ierr
			}
		}
	}
	return added, nil
}

func normalizeSeedTitle(t string) string {
	return strings.ToLower(strings.TrimSpace(t))
}
