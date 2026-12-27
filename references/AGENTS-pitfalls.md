# AGENTS 参考资料：踩过的坑（Bug 教训，勿重蹈）

> 本文件从 `AGENTS.md` 拆出（2026-12-24）。**排查 / 回写历史缺陷教训时读这里**；编号是历史交叉引用的稳定标识，不因整理而重排，新增从最大编号 +1 开始（当前下一条为 54）。

## 踩过的坑（Bug 教训，勿重蹈）

> 编号是历史交叉引用的稳定标识，不因整理而重排。新增教训从当前最大编号 +1 开始（当前下一条为 54）。按函数名、提交号或错误文本全文检索。
>
> **分段索引**（按编号查主题）：
>
> | 编号 | 主题 |
> |---|---|
> | 1～3 | 判据同源 / 账号分支 |
> | 4～6 | 鉴权 / 兜底 / 幂等 |
> | 7 | 网络与代理 |
> | 8 | AutoBot |
> | 9～10 | 验收假绿（依赖缺失 / ok 不等于做成） |
> | 11～15 | 并发 / 作用域 / 批量操作与测试有效性 |
> | 16～17 | 随机粒度与判据时效 |
> | 18～19 | 指针字段与文案一致性 |
> | 20～22 | 配置校验 / 远程部署 / 代理出口真实性 |
> | 23 | 验证流程（合并前必做项） |
> | 24 | 协议字段兼容性（对端收尾契约） |
> | 25 | 本机中文编码（GBK vs UTF-8） |
> | 26 | 本机代理与浏览器（Tailscale 段绕过） |
> | 27 | 合并上游的「提前 return」语义回退 |
> | 28 | 真机旁路测试的隔离判据 |
> | 29 | 远端构建与密钥外显（apk 源 / agent 脱敏） |
> | 30 | 客户端版本跟版（4 处常量 / CN-GL CLI 不同步 / 安装包静态取证） |
> | 31 | 浏览器冒烟（agent-browser 登录与清理） |
> | 32 | 选择性吸收上游提交（cherry-pick 冲突与 reset --merge 陷阱） |
> | 33 | 积分包单位过滤（CapacityUnit=point 资源点包不算积分） |
> | 34 | 代理池自愈边界（0 值 omitempty / 退役解耦额度 / 熔断 / 手动修复 / 同出口 IP / 多探针 / 按需探测 / 告警桥接） |
> | 35 | 出站脱敏（请求级会话 / 128 位占位符 / 精确模板豁免 / 变异判据） |
> | 36 | 出站工具整理（无名占位工具 / 顶层 name 扁平工具 / 裸服务端工具） |
> | 37 | 本轮验证与浏览器实操（容器装 PyYAML / config API 裸对象 / agent-browser 登录与截图） |
> | 38 | 真 merge 上游消 behind 横幅（-race 抓上游测试 race / 合并冲掉本地测试 / 语义回退再查） |
> | 39 | 共享底层副作用式落盘的 FilePath 归属 |
> | 40 | 不补签哨兵被当瞬时失败 |
> | 41 | DOM insertBefore 参照节点必须是直接子节点 |
> | 42 | 前端未保存预览不能拿后端按已保存配置算的派生值 |
> | 43 | 隔离容器真 Chrome E2E 实操清单 |
> | 44 | merge 上游前确认上游 main 是否只推了测试（生产实现被误留后推） |
> | 45 | 发 Release 的命名与历史照上游规则（每次 Release 必须有 history 正文） |
> | 46 | 积分闸门只看当前余额被并发/大请求穿透（预估扣费 + 在途占用 + 同锁原子选号占住） |
> | 47 | 改了需重启的配置键必须进 restartRequiredFields + 分叉分支融合后在同一棵树重验 + E2E 夹具不写死绝对日期 |
> | 48 | WARP 节点 E2E（mock 注册 + 私钥打码 + 失败路径）/ 上游 4001 与 429 Retry-After 借鉴 / 收尾清理 .omc/tmp |
> | 49 | 真 merge 5.13.x 语义冲突与执行端脚本验证（sh PIPESTATUS / open(wb) 截断 / cliVersion 透传） |
> | 50 | Release --generate-notes 无 PR 时只有链接——CI 兜底补写 git log 并回读核对 |
> | 51 | 浏览器 E2E 选择器与中文编码、git checkout 临时还原后必须核对恢复 |
> | 52 | 解冲突切片删共有行、codeMarker 子串误匹配尾号相邻数字码 |
> | 53 | git archive 在 Windows 转 CRLF 致 tidy 假差异、E2E 标记被出站改码、页面 fetch 缺 Bearer |

1. **签到判据两处漂移**（`f6c4a45`）：面板登录入口的签到判据没对齐 `SupportsPersonalGrowth`，同一账号「能不能签到」在 UI 显示和实际执行不一致。**凡「某账号该不该做某事」的判据，只许一份实现，UI 与引擎必须同源。**

2. **默认网关档位降级到 off 的静默破坏**（PR #148 / `b954462`）：档位配置面板可配后，非法/缺省值被静默降级成 off，网关能力悄悄关闭且无任何告警。**配置项的非法值应回落默认或显式报错，不能静默钳到最弱档；新增「全局约束」类配置要沿「面板控件 → 配置 → 引擎消费」逐段确认。**

3. **企业版 / API Key 账号误跑个人版动作**（PR #151 / `27217e4`、`6ddbaf8`）：自动签到与成长任务没按账号类型分支，企业版 / API Key 账号也跑 → 报错或产生垃圾请求。**凡按账号类型分叉的行为，三种账号各自核一遍；判据同源（踩坑 1）。**

4. **面板鉴权默认放行**（`6020a64`）：原鉴权是「默认允许 + 逐个列保护」，新增路由漏包即静默公开。已改「默认拒绝」。**凡白名单式豁免，先问默认状态是否为真/放行——默认项做豁免键等于没有豁免；新增路由先确认被鉴权覆盖。**

5. **代理全停用后不走直连**（`8d48ee5`）：proxypool 在全部代理被停用时随机绑定逻辑出错，请求没回落直连。**「兜底回落」路径要写测试钉住，别只测正常路径。**

6. **成长任务重复执行与无节流**（`5866d6f`）：成长任务未按「阶段 0 快照」跳过已完成项，且项间无统一节流。**幂等/增量任务必须记录已完成态并跳过；对外部接口的批量调用统一节流。**

7. **经代理的 HTTPS 丢指纹 / SOCKS 绕过代理直连**（PR #135~#137 / `673a446`、`f909de7`、`bbf2bb9`）：HTTP 代理下 TLS 指纹握手丢在隧道之前、SOCKS 场景绕过代理直连。已修为先建隧道再走指纹握手，并按域命中降级标注。**网络层修复用真实连接测试钉死行为（见「验证与验收」）。**

8. **AutoBot 的假绿与误触发**（`41a2d39`、`d8cb1db`、`9a122b6`、`ac22925`、`edcfdf8`）：日志出现 429 就重放整轮、implement 零报告也报绿、靠 PR 标题正则认仓库失效、禁区扫描误扫对比表、patch 失败静默吞。**自动化流水线的成功判定要按「产物是否存在」而非日志关键词；识别信号用稳定字段；失败要显式，不静默。**

9. **无 node 环境下前端测试静默跳过，验收报「全绿」其实是假的**（2026-11-18 合上游 177 个提交时踩到）：用 `golang:1.26` 镜像裸跑 `go test ./...`，输出 30 个包全 `ok`、退出码 0，但 `internal/panel` 里有 **60 个测试被 `t.Skip` 跳过**（其中 48 个是 `TestAppJS*` 系列，靠 `exec.LookPath("node")` 兜底）。装 node 后 SKIP 从 60 降到 1，`internal/panel` 耗时从 32.7s 涨到 38.7s——多出来的 6 秒才是真实执行 JS 的时间。**「测试全绿」必须同时看 SKIP 数，不能只看 ok/退出码；验收环境缺依赖时的 t.Skip 兜底会把「没跑」伪装成「通过」，与踩坑 8 的假绿同族。**

10. **账号文件名不匹配 `workbuddy*.json` 时热重载静默不生效**（同上轮实测）：验证账号目录热重载（`accounts.reload_*`，issue #199）时用 `a.json` / `b.json` 造号，`POST /panel/api/accounts/reload` 每次都返回 `ok:true` 且 `skipped:false`，但 `files:0`、池子一个号都没加载——`auth.LoadDirReport` 里是 `filepath.Match("workbuddy*.json", ...)`，别的名字连候选都进不去。**「接口返回 ok」不等于「事情做成了」：判成功要看结果字段（`files` / `added` / `pool`），不看 `ok` 和 HTTP 200（同族踩坑 8 的假绿）。**

11. **`break` 只跳出 `switch`，不终止轮转循环**（2026-12-02 加 401 失效潮暂停时踩到）：在 `applyErrorPolicy` 的 `case upstream.ErrSessionDead` 里写 `break` 想「本请求不再换号」，实际只跳出 `switch kind`，调用方 `chatCompletions` 的 `for i < MaxRotate` 照常 `continue`，下一个号立刻被选中。**「在错误处置函数里终止轮转」这个念头本身是错的——处置函数拿不到循环控制权。** 正确做法是把「该域已暂停」变成选号侧的事实：`pool.SetRealmHold` 注入判断，`pick` / `PickByUIDForModel` 返回 nil，轮转自然拿不到号而结束（顺带覆盖 images / search / fetch / videos / 3D / embeddings 全部端点）。同族：WAF IP 级拦截用的是 `break` 但它在轮转循环体内，所以有效——**先确认自己写在哪个函数里**。

12. **修改 `if` 块内的代码时缩进漂移会把语句挪出/挪进作用域，编译器不报错**（同一轮）：给网关 401 分支加代码时，`h.cfg.Pool.Disable(uid, "上游 12153 session dead...")` 被多缩进了一层，从 `case ErrSessionDead` 的作用域掉进了 `if IsGatewayUnauthorized(...)` 块内——12153 带 JSON 信封，永远进不了那个 `if`，于是「一次即禁」静默失效，`TestChatSessionDeadDisables` 变红。**大段 `Edit` 后必须看 `git diff` 的缩进变化，不能只看「编译过了」；失败测试先怀疑「语句被挪了位置」而不是「逻辑写错了」。** 定位手法：`git clone` 一份干净 HEAD 跑同一个测试，确认是不是自己引入的（本轮就是这样排除掉 `internal/auth` 那个既有的时间夹具失败的）。

13. **Playwright 快照会把页面表单值原样写进 yml，含明文密钥**（2026-12-02 安全审查命中）：用 Playwright MCP 打开面板做真实渲染验证后，`.playwright-mcp/page-*.yml` 里出现了配置页「API 密钥」输入框的完整 `sk-...` 值。**浏览器自动化产物、agent 运行态（`.omc/`）一律不入库**，已在 `.gitignore` 里显式忽略并写明原因；做过浏览器验证后要检查有没有生成这类目录。同族纪律见「报告与脱敏」：对外产物只记状态与哈希，不复制原值。

14. **「重跑一次配置」把稳定状态打乱，本身就是风险信号**（2026-12-04 加批量分配出口时踩到）：批量分配的 `overwrite` 最初语义是「覆盖已有固定绑定」，回归测试立刻抓到重跑会把已经摊平的绑定全部换一遍。多账号网关里**账号的出口 IP 是风控看的历史属性**，不是每次都能重算的无状态选择——「重跑一次全池换 IP」比「分布不均」更危险。**批量/幂等操作要问一句「重跑会不会改动已经正确的状态」**，会就改成只修复坏的那部分（现在是：绑在可用节点上的号重跑不动，`overwrite` 只修复绑在已删/停用节点上的号）。同族：`ReloadAccounts` 的七道护栏、池子「只增不删」原则。

15. **「随机挑」在批量场景会静默失效**（同一轮）：加号出口原本从健康节点里随机挑，10 个新号有相当概率全落在同一条出口上，而它们从此被钉在那里（绑定持久、批量分配又不重排可用节点上的号）——「不同账号不同 IP」这个目标悄悄落空，且没有任何报错。**凡「挑一个」的逻辑都要问「挑到重复的会怎样」**：在还能自动摊开的时机（登录那一刻，还没有 uid）按负载挑，之后就没有「自动」可言了。验证这类概率性缺陷时，判据必须是**确定性**的（构造「a 背 5 个、b/c 空载，30 次里一次都不该挑 a」），「6 次分 3 条恰好每条 2 个」这种判据随机实现也有约 12% 概率通过，抓不住回归。

16. **「随机」在每请求粒度的语义错误，会静默制造风险信号**（2026-12-04 加出口租约时修）：代理池的 `random` 绑定原来是**每个 HTTP 请求**重新抽节点，于是同一个账号的连续请求从不同 IP 出去。运维说的「随机」是「从池里挑一条给我」，不是「每次换一条」——在多账号场景里，出口漂移比固定更显眼（风控看的是账号维度的历史）。已改成**出口租约**（`lease.go`，`lease_minutes` 缺键 = 30 分钟）：期内同一 uid 固定同一条节点，到期按「被租账号数最少」重挑并尽量避开原节点。**凡「随机/轮换」类选择都要先问「粒度是什么」**——请求级、连接级、账号级、天级是完全不同的风险画像；本项目要的是账号级粘性（同族：`internal/session` 的会话粘性）。配套：节点停用/删除/探测失败/分区默认改动都要**立刻失效指向它的租约**，否则「停用」对已租出去的号静默不生效。

17. **「探测健康」不能当「节点坏了」的判据做持久决定**（同一轮）：批量分配原先把候选集定为「启用且探测健康」，一次探测抖动就会让整批号换出口——正是要避免的漂移。健康是**瞬时**结论，只该影响「这个请求走不走它」；「这个号绑不绑它」要看**运维的持久决定**（启用/删除）。现在分配只看启用集；停用/删除才触发重排。代价是可能绑到当下不通的节点，但 `fixed` 不可用会**报错**而不是静默直连，运维看得见。**判据要分清「瞬时状态」与「配置意图」**，拿瞬时的去改持久的，就是在制造不可见的抖动。

18. **给结构体加指针字段后，原来的 `==` 比较会静默变成「永远不相等」**（2026-12-04 自查命中）：`Settings` 为了区分「缺键」与「显式 0」把 `LeaseMinutes` 改成 `*int`，而 `Configure` 里的 `if d.Settings == s { return nil }` 原本是**值比较**，改完变成比指针——面板每次保存都传新对象，于是永远判成「变了」，清空全部出口租约、所有账号重挑出口。恰好是这次改动要修的毛病，而且面板显示「保存成功」。**加指针字段后必须 grep 该类型的所有 `==` / `map` 键用法**，改成显式逐字段比较（并在函数上钉一句「新增字段必须同步」）。同族：踩坑 2 的静默半生效。

19. **面板文案是「判据」的一部分，不是装饰**（同一轮，代码审查两条 MEDIUM 都是它）：确认框写「已绑定的固定出口会被改写」，而实现是「绑在启用节点上的号一律不动」；文案写「摊到启用且可用」，而实现刻意只看「启用」不看探测健康（该 UI 里「可用」一贯 = 健康）。两处都会让运维做出错误决定——要么怕「全池换 IP」不敢跑本该跑的修复，要么以为会跳过红节点、结果账号被绑到不通的节点上。**改行为时必须回头改所有向用户描述该行为的文字（确认框、note、下拉项、README），逐条对上**，这是踩坑 1/3「界面显示与实际执行不一致」在文案层的同一件事。

20. **「配置校验」把运营常态当损坏，会让进程起不来**（2026-12-05 端到端实测命中）：`proxypool.New()` 原先对每条落盘绑定调 `validateBindingLocked`，而它对 `fixed` 要求 `proxy_id` 指向**现存的**节点。订阅更新会把节点整条换掉（URL 变了就是新 ID），旧绑定必然悬空——这在运营里是常态，不是损坏。结果：换过订阅的服务器**重启直接退出**，报 `proxy pool: proxy not found`，而本可以自动修复它的 `AutoRepair` 根本没机会跑。**校验要分清「配置写坏了」与「配置指向的东西暂时不在了」**：前者拒绝启动，后者留给修复逻辑。现在只拒 `fixed` 缺 `proxy_id`、`random` 带 `proxy_id`、`mode` 拼错三种真损坏。同族：踩坑 17（瞬时状态 vs 配置意图）。

21. **远程部署前先确认「这台机器能不能被自己连上」，别默认 SSH 可用**（2026-12-05；2026-12-11 更新通道用法）：远端服务器 `100.114.203.61` 的 22 端口从本机连不上（electerm 走的是别的通道），但同一台机器上有 **QwenPaw**（`http://100.114.203.61:8088`，Web 控制台 + `execute_shell_command` 工具）可以执行任意 shell。**排查「连不上」时先看有没有别的执行通道**（Web 控制台 / agent 工具 / 云厂商 VNC），不要卡在 SSH 上。
    **2026-12-11 更正：优先走 REST API，别死磕它的 Web 控制台。** 实测控制台的对话区会「控制台启动失败」（后端 API 响应 4~7s，前端并发启动超时；直连/走代理都复现，与代理无关），此时 UI 完全不可用，而 REST API 一直正常：
    - 登录：`POST /api/auth/login`，body `{"username":..,"password":..}` → 把返回的 `token` 放进 `localStorage.qwenpaw_auth_token`；之后所有请求带 `Authorization: Bearer <token>`。
    - 下指令：`POST /api/console/chat/task`，body 形如
      `{"channel":"console","user_id":"default","agent_id":"default","session_id":"<已有会话id>","input":[{"role":"user","type":"message","content":[{"type":"text","text":"<指令>"}]}]}`
      → 返回 `{"task_id":"task-<hex12>"}`；**同一个 session_id 复用**，agent 会带着上文。
    - 取结果：`GET /api/console/chat/task/{task_id}` 轮询到 `status:"finished"`，`result.output[]` 里能看到每次 `execute_shell_command` 的真实 command 与输出。
    - `input` 是**消息对象数组**（`content:[{type:text,text:...}]`），不是字符串；字段名或结构错都会得到 `400 There was an error parsing the body`（这个错误信息不区分「字段错」和「编码错」，见踩坑 25）。
    - token 在 `localStorage.qwenpaw_auth_token`；登录/对话的 API 前缀是 `/api/`。**「走 UI 更省事」是过时结论**——逆向 API 花的时间远超收益，但 UI 挂掉时 API 是唯一出路，两者都要会。

22. **「配了代理池」不等于「IP 隔离了」——先确认出口是不是真的多个**（2026-12-05）：v2rayA 的 20170/20171/20172 三个端口看起来像三条节点，实测出口 IP **全是 `43.255.191.6`**——它们只是同一个 `v2raya_core` 的三个 inbound，共用一条出站。把 26 个号分配到 3 个「节点」上，风控看到的仍是同一个 IP，而且因为集中反而更显眼。**配代理池前必须验证每个节点的实际出口 IP**（`curl -x <proxy> https://api.ipify.org` 逐个比），不同端口 ≠ 不同出口。另外容器连宿主机代理还有两层坑：`v2raya_core` 只绑 `127.0.0.1`，以及 `-A INPUT ! -i lo -p tcp --dports 20170:20172 -j DROP` 的显式防火墙——后者是**刻意的安全设计**，别为了连通去拆它，改容器 `--network host` 更合适。

23. **「测试大体都绿了」不是跳过浏览器冒烟的理由，更不是提前合 main 的理由**（2026-12-09）：合上游 65 个提交时，`go build` / `go test ./...`（32 包全绿、0 SKIP、68 个 `TestAppJS*` 真实执行）/ `-race` / 端到端 curl 冒烟全过，就在**没做浏览器真实渲染冒烟**的情况下合了 main 并推送，验证报告里自己写着"未验证项：未做浏览器真实渲染冒烟"——用户当场指出。**"写了未验证项"不等于"已经告知风险"**：把未验证项写进报告却照常合并，只是把风险记录下来了，不是处置了。正确顺序是**先在分支上把冒烟跑完再合**；跑不完就停下来问用户，而不是合完再补。补做冒烟本身没查出缺陷（本地面板控件、上游新页、三页签、状态筛选都正常），但**"没查出问题"不能反证"当时可以跳过"**——如果那次真有问题，线上已经带着它了。同族：踩坑 8/9 的假绿，区别在于那两条是"测试没真跑"，这条是"该跑的验证压根没排进流程"。

24. **「为兼容某类客户端而伪造协议字段」之前，先核对另一类客户端的收尾判据**（2026-12-11 修；缺陷由 31d1e21 引入）：空 choices 帧补假 choice 的严格客户端（Antigravity）兼容改动，把末段 usage 帧变成 `choices:[{index:0,delta:{}}] + usage`。而 OpenAI 兼容网关（new-api）的 OpenAI→Claude 流转换只认两种收尾信号——(a) usage 帧 choices 为空数组；(b) finish_reason 与 usage 同帧——假 choice 帧**两条都不满足**，于是不补 `message_delta` / `message_stop`，Claude Code 报 "Connection lost mid-response"、usage 与输出 token 全丢。**协议字段不是「多给一个总没坏处」：在对端实现里它可能是控制信号**，「信息量等价」不等于「行为等价」。修法不是二选一，而是让两类判据都成立：续写层把 usage 并进最后一条带 finish_reason 的终态帧（`continue.go` 的 `attachUsageToTerminal`），`normalizeFrame` 只在帧不带 usage 时才补假 choice；没有终态帧的异常路径才退回标准纯 usage 帧 `choices:[]`。改协议形态前把「OpenAI SDK / OpenAI 兼容网关 / 严格客户端」三类对端的收尾契约当检查清单过一遍（同族：踩坑 1/3 的判据同源，只不过这里的判据在**对端实现**里）。这类缺陷本仓测试全绿也照样漏：验收必须用**变异判据**——把两处实现回退成旧版，新增用例必须红（本轮实测全红，且输出正是报告里的坏帧形态）。

25. **本机生成 JSON body 发远端时，中文必须显式 UTF-8——Windows 默认是 GBK**（2026-12-11，本次最耗时的坑）：本机 Git Bash 里 `python -c "print(json.dumps({...中文...}))"` 的输出编码是 **GBK**（Windows locale），重定向进文件再 `curl --data-binary` 发给远端，远端按 UTF-8 解析 → 一律 `400 There was an error parsing the body`。**换成纯 ASCII 立刻 200**。教训是**判别顺序**：先用纯英文发一次，通了就别再查字段名 / API 路径——问题在编码不在接口（我反着做，白花了大量时间逆向端点）。配套：`sys.stdout.reconfigure(encoding='utf-8')` 或 `io.open(path,'w',encoding='utf-8')` 写文件、`json.dumps(...,ensure_ascii=True)` 直接转义；本机控制台打印含特殊字符的响应也会 `UnicodeEncodeError: 'gbk' codec`，那是**本机显示问题**，不代表远端执行失败，别误判。

26. **Tailscale 段不在本机代理绕过列表里，浏览器/Chrome 要单独处理**（2026-12-11）：本机系统代理 `127.0.0.1:7897` 的 `ProxyOverride` 有 `10.*` 但**没有 `100.64.0.0/10`**，于是对 `100.114.203.61` 的请求全被送进代理：curl 000 超时、Chrome 502。curl 一律加 `--noproxy '*'`（仅对这些内网地址）或设 `NO_PROXY=100.64.0.0/10,...`（**不改系统代理设置**）。agent-browser 启动 Chrome：`--args` 是**逗号分隔**（写成空格分隔的两个参数会让 Chrome 起不来，报 `exit code 3 ... DevToolsActivePort`），正确写法 `--args "--no-sandbox"` + `--proxy-bypass "100.114.203.61"`。**别用 `--no-proxy-server`**——那会把外网依赖也直连，QwenPaw 前端要拉的外网资源随之挂掉，页面只剩空白。另外 QwenPaw 前端对话区**依赖的启动 API 慢**（后端 4~7s）会导致「控制台启动失败」，与代理无关，此时改走 REST API（踩坑 21）。

27. **合并上游时，上游新增的「提前 return」会静默回退本地的补偿逻辑**（2026-12-14）：`NoteModelCost` 里上游加了 `if tokens <= 0 { return }`（「没 token 就不记单价账本」），而本地 H-6 的语义是「tokens=0 的 3D 按次计费**仍然扣余额**」。文本合并零冲突、编译通过，只有 `TestNoteModelCostZeroTokensStillDeducts` 变红才暴露。**看到上游新增 early return 时，先问「本地有没有依赖后半段副作用的路径」**；合并后第一时间跑全量测试而不是只跑编译。同族：踩坑 12（缩进漂移把语句挪出作用域），都是「代码还在，但语义被挪走了」。

28. **真机旁路测试的隔离判据要「可证明」，不能靠「我没动」**（2026-12-14）：在 `100.114.203.61` 上做合并验证时，隔离要素逐项钉住——测试容器 **另一个名字**（`wb2api-test-merge`）、**另一个宿主端口**（7865，且额外绑 Tailscale IP 以便本机浏览器访问）、**独立 config/data**（`/root/wbtest-run`）、**生产 auths 只读挂载**（`docker inspect` 里 `RW=false` 可证）、**关闭全部 schedule 主动任务**（启动日志逐个打印「已禁用」可证）。验收时还要反向证明生产没被碰：`docker inspect` 的 `StartedAt`/`RestartCount`、`healthz`、`overview` 账号数、`config.json` 的 mtime、以及生产日志里 `Fatal|panic|拒绝启动` 计数为 0。**「我小心了」不是证据，「容器启动时间还是两天前」才是。** 同族：踩坑 23（写了未验证项不等于处置了风险）。

29. **远端构建卡住与密钥外显，两个都会伪装成别的问题**（2026-12-14）：① 在服务器上 `docker build` 时，`alpine:3.20` 的 `apk add` 在国内网络下极慢（几分钟才下几个包），表现为「构建没报错但一整天不动」。改用 `sed -i s#dl-cdn.alpinelinux.org#mirrors.aliyun.com#g /etc/apk/repositories` 的 `Dockerfile.test` 后数分钟完成；同时要确认没有**两个构建并行跑**（QwenPaw 的 agent 会自己补启动一条，`ps -ef | grep "docker build"` 能看到）。② 经 QwenPaw 的 `execute_shell_command` 读 `config.json` 的 `api_key` 会被 agent **脱敏**（`sk-***`），拿不到原值；`base64` 也会被识别。**正确做法是本地生成一个已知测试密钥写进测试实例的配置**（只影响测试容器），而不是想办法绕过脱敏。同族：踩坑 25（GBK 编码伪装成接口错误）——都是「先怀疑自己的取值/连接方式，别急着逆向对方」。另记：QwenPaw 的 `session_id` 串行，同一 session 有任务在跑时再提交返回 **409 `A task is already running for this chat`**，换一个 `session_id` 即可并行。

30. **客户端版本跟版要改四处常量，且 CN/GL 的 CLI 已不同步**（2026-12-15，`7d454f1`）：官方分发包 CN `5.13.1` 内置 CLI `2.185.0`、GL `5.12.5` 内置 CLI 仍是 `2.181.0`——**不能全局替换 `2.181.0 → 2.185.0`**，必须按 realm 分别改：`internal/loginsite/loginsite.go`（`ClientVersionWorkBuddyCN/GL`、`ClientVersionBuiltinCLICN/GL`）、`internal/upstream/headers.go`（`defaultClientVersionCN/Global`、`defaultCliVersionCN/Global`——出站 UA / X-Client-Version / X-IDE-Version 从这里取，漏了它测试会红）、`internal/upstream/desktop.go`（CN/GL 桌面三元组 version/commit/releaseDate）、以及 9 个测试文件（`loginsite` 的 `version_pin_test.go` / `loginsite_test.go`，`upstream` 的 `cn_contract_test.go` / `gl_contract_test.go` / `fingerprint_test.go` / `ua_family_test.go` / `useragent_test.go` / `client_identity_test.go` / `official_fixture_test.go`）。`loginsite.ClientVersion = "2.176.0"` 是 CodeBuddy CLI 登录兜底版本，不是桌面 CLI，别动。**取证方法**：官方更新接口 `https://www.workbuddy.cn/v2/update?platform=workbuddy-win32-x64-user` 与 `.ai` 返回 version/url/sha256；下载 exe 后用 7zr 可解出 `versions/<ver>/resources/install-manifest.json`（appVersion）、`cli/product.json`（genieVersion/commit/date→毫秒）、`cli/package.json`（version 即内置 CLI）。**本轮只做了静态取证与契约测试，未在真机账号上复测出站指纹**；版本号对齐不等于协议层变更（协议/逻辑零改动）。

31. **agent-browser 冒烟的三个实测坑**（2026-12-15）：① `agent-browser open` 首次启动可能超过 120s 才返回（后台继续，`get url` / `snapshot` 已可用），别急着判失败；启动参数用 `--args "--no-sandbox"`。② 面板未登录时前端每 5s 轮询会刷一批 `401 密钥无效或未填写` console 日志——这是预期行为；**登录后先 `console --clear` + `errors --clear` 再 `reload` 复检**，才能证明 0 JS 错误。登录方式：打开页面后在密钥输入框 `fill` 测试 key 并点击「进入」（key 会存 `localStorage['wb2api.key']`），不需要手动注入。③ 隔离冒烟用合成账号（`auth_dir` 指向容器内 `/tmp/smoke/auths`，文件名必须 `workbuddy*.json`）、关闭全部 `schedule.*_enabled`、`pool.quota_scan_enabled=false`、`accounts.reload_interval=0s`、`update.auto_enabled=false`，端口先 `netstat -ano | grep <端口>` 确认空闲（本轮 7863 被 electerm 占用，用 17865/17866）。

32. **选择性吸收上游提交时，cherry-pick 的冲突不能靠 `git reset --merge` 处理**（2026-12-16）：上游 `a00743c` 有 23 个提交，本地用 `git cherry-pick -n <sha>` 逐项吸收（无冲突的直接进 index；`3cd9f52` 在 `handler.go` 有 1 处文本冲突，手工保留 `abnormalFinishReason` 版本后 `git add`）。`4065421`（CN 指纹）与本地 12-15 的 `7d454f1` 冲突面很大（11 个文件 UU），此时 `git cherry-pick --abort` 报 "no cherry-pick in progress"（因为 `-n` 不写 CHERRY_PICK_HEAD），而 `git reset --merge` 会把**之前已 cherry-pick 进 index 的全部改动一起清掉**——本轮因此丢过一次工作并重做。**正确做法**：① `-n` cherry-pick 中途想放弃冲突文件，用 `git checkout HEAD -- <冲突文件>` + `git reset HEAD -- <冲突文件>` 逐个还原（或把已成功的提交先 `git commit` 落盘再试下一个）；② 冲突面大的「跟版类」提交（指纹/版本/面板大改）**别硬 cherry-pick**，直接 `git show upstream/main:<file>` 取上游文件、再手工合并本地差异（本轮 CN/GL 指纹就是手工改 `headers.go`/`client.go` + 取上游 4 个测试文件 + 改 `headorder.go`/fixture）。**同一个功能上游可能后续又修了口径**（#384 合入后又出 `25d2f84` 口径修正：`accStateOf` 保留服务端非 ok 的 auth_state、只把 paused 单列），cherry-pick 前先看该功能之后还有没有 follow-up 提交，别只挑第一个。

33. **余额聚合必须按 `CapacityUnit` 过滤，`point` 资源点包不是积分**（2026-12-16，#394/#395）：上游 12-16 起 `get-user-resource` 的 `Accounts[]` 与 global summary/明细里会混入 `CapacityUnit: "point"` 的「15000 体验版资源点包」，它不能用于对话计费。判据 `isCreditUnit(unit)`：空 / `credit` / `credits`（大小写不敏感）才算积分，其余（`point`）跳过；`CreditPackages`、`UserResourceSnapshot`、`globalUserResource` 的 summary 与 paid/free 明细、`cmd/credit` 五处都要过滤——只过滤 summary 不够，明细按同码带回的 point 包仍会进到期桶（上游变异测试实测桶变 15124）。测试见 `internal/upstream/billing_unit_filter_test.go` 与 `sse_test.go` 的 `TestResourcePointPacksAreNotCredits`。

34. **代理池自愈的边界与 0 值语义**（2026-12-17，`feat/proxy-pool-improvement-2026-12-17`）：① `Snapshot.MaxSwitchPerDay` 不能用 `omitempty`——0 是合法值（关闭自动换线），漏序列化时前端会回退成 1，出现「界面说每天换 1 次、实际关闭」（踩坑 19 同族）。改完必须由测试钉住 JSON 里含 `"max_switch_per_day":0` 且 `auto_switch_enabled=false`。② 退役修复与每日额度解耦（`subscriptions.repair_retired`，默认 `true`）：节点已从订阅消失时绑定必然失效，`MaxSwitchPerDay=0` 不应把退役修复也关掉；显式 `false` 才退回旧语义——旧测试 `TestSwitchDailyCap` / `TestSwitchMaxZeroDisables` 因此显式设 `repair_retired=false` 才验证旧语义。③ 大面积故障熔断：不健康换线在 `switch_max_accounts_per_tick`（单轮上限）或 `switch_min_healthy_nodes`（健康候选下限）触发时**整批不执行**，不修改绑定、不扣额度；退役修复不受限。④ 手动修复 `POST /panel/api/proxies/repair` 的 `dry_run` 默认 `true`（防误操作），手工停用节点永远跳过，未知 UID 记 `not_found` 而不是 404 整个请求。⑤ 同出口 IP 防护（`max_accounts_per_exit_ip` / `prefer_distinct_exit_ip`）只在出口画像新鲜（`proxy_exit_lookup` 有数据）时生效，画像未知不排除；`Configure` 在 `proxy_exit_lookup` 关闭时拒绝这两项（与 `preferred_countries` 同口径）。⑥ 多探针 `probe_urls` / `probe_mode`（`any` 默认 / `all`）：`any` 模式任一成功即健康，`all` 模式任一失败即失败；`ProbeURLs` 为空时行为与单 URL 完全一致。⑦ 按需探测 `requestCheckLocked` 只在请求路径持锁时设标记并唤醒 Run 循环（10 秒去抖），绝不在锁内做网络 I/O；错误语义仍是 `no healthy proxy available`。⑧ 换线阻塞告警经 `mon.Notify` 推送（`SwitchBlockedAlert()` 聚合计数 + 最多 5 个短 UID 样本，5 分钟节流），`mon` 在 ticker goroutine 之后创建，用闭包变量 `switchAlert` 桥接，不改变 `internal/alert` 依赖方向。

35. **出站脱敏的占位符表不能做进程级全局，豁免判据不能用宽字符集**（2026-12-17，U7 安全复查命中，同批修复）：① 初版把「占位符 → 原值」存在包级全局 map 里（且只取 sha256 前 4 字节 = 32 位），同进程的 A 请求登记过的值，B 请求的回复里只要出现同一占位符（模型复述 / 提示注入 / 日志回放）就会被还原成 A 的原值——**跨请求泄露**。改为请求级 `RedactSession`（`ChatMeta.Redact` 贯穿 `prepareBodySess` → `ChatStreamContext` → `StreamHint(WithRedactSession)` / `AggregateWithSession` / 续写 `continueReader` 共享同一会话，换号/重试/续写不丢还原），占位符升级为 sha256 前 16 字节（128 位）；只还原本会话登记过的占位符，别的请求的占位符原样保留。② `redactWorthy` 的 `strings.ContainsAny(val, "()<>$")` 宽判据会把中间带这些字符的真实密码（`Sup3r$ecret`）原样发给上游——**脱敏绕过**。改为整值精确判定：`$NAME`/`${NAME}`（合法变量名）、`<placeholder>`（整值尖括号 + 标识符字符）、`fn(`（点分标识符 + 左括号）；SECRET 规则另跳过点分标识符或全大写常量名，裸小写字面量不再豁免。③ 测试必须带变异判据：把全局 map 加回去 → `TestRedactSessionIsolationAcrossRequests` 与 `internal/server/redact_e2e_test.go` 的 `TestChatRedactDoesNotLeakAcrossRequests` 必红；把 `ContainsAny` 加回去 → `TestRedactTemplateRefPrecision` 必红。

36. **工具名过滤要兼容「顶层 name 扁平工具」，且既有占位用例会被新规则改掉**（2026-12-18，H-3 `normalizeToolList`）：① 第一版只认 Chat 形态 `tools[].function.name`，把 Responses 风格/裸 `{"type":"function","name":...}` 与本地既有 `TestToolsSurviveForClientShapes` 里的扁平声明一起丢光——`tools_survive_test.go` 当场变红。正确做法：名字先看 `function.name`，没有就看顶层 `name`（两者都无才视为裸服务端工具丢弃）；只做丢弃、不做改名（改名会让模型发出的 `tool_calls` 名与客户端已知的对不上）。② 过滤规则会改变既有测试夹具的预期：`TestPrepareBodyToolChoiceFunctionObject` 原先的 `tools:[{"type":"function"}]` 是故意不带 `name` 的占位，新规则会丢它，必须把夹具换成真实形状（带合法 `function.name`），而不是放宽过滤。③ 全丢时连 `tool_choice` 一起删——留着指向不存在工具的 `tool_choice` 上游同样拒收。

37. **本轮的容器 / 配置 API / 浏览器实操坑**（2026-12-18）：① 容器里跑 `scripts/autobot_test.py` 不能靠 stub：`autobot.py` 顶层 `import yaml`，`golang:1.26` 镜像无 pip；`apt-get update -qq && apt-get install -y -qq python3 python3-yaml` 在 Debian 官方源下可用（Python 3.13.5 + PyYAML 6.0.2），装完 4 条自检全过。② `POST /panel/api/config` 的 body 是**裸配置对象**（不是 `{"config":{...}}` 包一层）；包一层时后端 `json.Unmarshal(raw, &incoming)` 解出空 `incoming`，`mergeConfigMaps(cur, incoming)` 保留旧值 → 保存返回 200 但回读不变——很容易被当成「保存没生效」的 bug。③ agent-browser 操作面板：`open` 首次启动可能超过 180s 才返回（`get url` / `snapshot` 已可用），命令会被转到后台，别重复开；登录用 `fill` + `click 进入`，然后 `console --clear` + `errors --clear` + `reload` 复检 0 错误；`eval` 里连续点击 `document.querySelectorAll('.nav a')` 后立刻读 `hidden` 可能只看到最后一个 view，要**逐项 click 后立即读该 view 的 hidden**（或逐项 eval）才准；`screenshot` 目标目录不存在会报 `os error 3`，先 `mkdir -p`。④ `wb2api-panel-proxy-pool-improvement-plan.md` 这类计划稿被 `.gitignore` 的 `*.md` 覆盖，不要留在根目录——归到 `.omc/plans/`（整个 `.omc/` 也被忽略，不入库）。⑤ `gofmt` 校验要先把文件 `sed 's/\r$//'` 到容器 `/tmp` 再跑；新增的 map 条目若让 gofmt 报列对齐（如 `effort_catalog.go` 加 `glm-5.4` 后 key 宽度变化），要按 gofmt 结果调注释位置而不是忽略。

38. **「选择性吸收」永远消不掉 GitHub 的 behind 横幅，只有真 merge 才行**（2026-12-19，`9e1638a`）：本仓长期 cherry-pick / 手写等价吸收上游，但 `git rev-list --left-right --count main...upstream/main` 始终是 `65 59`——git 只看祖先关系，内容等价不算。用户要求消横幅后，在 `check/upstream-2026-12-19` 上 `git merge --no-ff --no-commit upstream/main`（`117210a`，59 个提交），35 个冲突文件逐个解，ff-only 合 main 并 push，compare 变为 ahead 76 / behind 0。**同类教训**：① 冲突解完跑 `-race`——上游 `internal/server/models_stale_test.go` 的 `var calls int` 在两个并发 goroutine 里 `calls++`，普通测试全绿、`-race` 才报 DATA RACE，改 `atomic.Int32`；② 冲突解完看 `go vet`/编译——合并把 `frontend_test.go` 的 `encoding/json` 导入与本地 `TestAppJSThemeCycle` 弄丢/换成上游 `ThemeThreeState`（本地 app.js 的 title 文案不同会挂），恢复本地测试与导入；③ 上游新增的 early return 又一次回退本地 H-6（见踩坑 27，`NoteModelCost` 的 `if tokens <= 0 { return }` 被合并带进来，`TestNoteModelCostZeroTokensStillDeducts` 变红，删掉恢复）；④ 上游 11153 分支 `acct.Nickname` 直读改 `NicknameValue()`。**合并流程补充**：解完冲突先 `go build ./...` + `go vet ./...` + `go test -count=1 ./...` + `go test -race` 关键包，再 ff-only 合 main；合并提交信息写清「保留哪些本地实现 / 取哪些上游 / 语义冲突修了哪几处 / 验证数字」。

39. **让底层自动落盘后，所有「用临时凭据做求证」的调用方都要检查 FilePath 归属**（2026-12-20，B-2）：refresh 拿到新令牌后立即 `SaveAtomicRetry` 到 `a.FilePath` 是 yreidev 10dc388 的一次性 RT 重放防护，但 `panel/import.go` 的「覆盖前求证」拿**候选**凭据（带正式账号的 FilePath）调 `VerifySessionByRefresh`——求证成功/失败都会把候选的新 RT 写进正式账号文件，直接打红 `TestImportCockpitKeepsCredentialWhenVerifyFails`（refreshCalls=2、原文件 old-at 被覆盖）。修法：求证期间临时清空候选 `FilePath`（只留内存），通过后再 `commit` 落盘。**教训**：给共享底层函数加「副作用式落盘」时，grep 所有 `FilePath:` 构造点（panel/import.go、login.go、apikey.go、cmd/signin|credit|trial）确认每个调用方的 `*auth.Auth` 是否真是该文件的所有者；同类测试（import_verify_test）就是哨兵。

40. **「不补签哨兵」是普通 error，会被 `IsTransientBilling` 当成网络错误放行**（2026-12-20，签到 1002/1003）：`checkinOne` 对活动已结束 / 1002 / 1003 返回 `errCheckinActivityClosed`（非 `*upstream.Error`），而 `upstream.IsTransientBilling` 对「非 `*Error` 的传输失败」恒返回 true——`runCheckin` 里 `if !done && cerr != nil && upstream.IsTransientBilling(cerr)` 会把已结束活动的账号排进补签队列，每轮补签再撞一次、永远出不来（`TestCheckinRunDoesNotQueueClosedActivityForRetry` 抓到的就是它）。修法：入队条件显式 `&& !errors.Is(cerr, errCheckinActivityClosed)`。**教训**：给「不重试」类结果复用哨兵 error 时，先 grep 所有 `IsTransientBilling`/`errors.As(&ue)` 判断点——它们把「不是 `*Error`」等价于「网络层瞬时失败」，任何自定义哨兵都会被误判；要么哨兵改成 `*upstream.Error{Kind: ErrClient}`，要么每个判断点显式排除。

41. **DOM `insertBefore` 的参照节点必须是父节点的直接子节点**（2026-12-21，浏览器 E2E 抓到，issue #334 回归）：`mdRowHtml` 把「测」按钮包在 `<div style="margin-top:4px">` 里，点击处理却写 `cell.insertBefore(box, btn)`（`cell` 是 `td`）——`btn.parentNode` 是内层 `div` 而不是 `td`，真实浏览器直接抛 `NotFoundError: Failed to execute 'insertBefore' on 'Node'`，表现为点「测」毫无反应；纯 node 级 `TestAppJS*` 没跑这段 handler 所以全绿。修法 `btn.parentNode.insertBefore(box, btn)`；`modeltest_picker_frontend_test.go` 用最小 DOM 桩复现「btn 不是 td 直接子节点」的结构（桩的 `insertBefore` 校验 `ref.parentNode === this`），旧写法必红。**教训**：动态插 DOM 前先确认参照节点与容器是直接父子关系（`btn.closest('td')` ≠ `btn.parentNode`）；凡是只有真浏览器才暴露的 DOM 异常，必须靠真实 Chrome 点击路径覆盖，不能只靠 `vm` 切函数。

42. **前端拿后端「按已保存配置算出的派生值」做未保存预览，永远对不上**（2026-12-21）：配置页「默认网关档位」降级提示原先用 `/panel/api/models` 的 `gateway_effort_wanted`（后端按**已保存**的 `thinking.default_effort` 算）与新选档位对比：默认 high 时显示「2 个模型不支持 high → medium」（其实这 2 个 global 模型确实会降级，属真实提示），但下拉改成 max/low 还没保存时 `wanted` 仍是 high，提示变空白（操作员看不到影响面），保存后才恢复。修法：前端用模型条目的 `supported_efforts` + 已保存的 `thinking.model_defaults`（逐模型覆盖优先）按 Go 侧 `ResolveGatewayEffort` 同规则本地重算（`resolveGatewayEffortJS` 镜像）；被 `model_defaults` 覆盖成别档的模型不参与「默认档」提示（与后端 `DefaultEffortFor` 口径一致）。测试 `effort_note_frontend_test.go` 钉住 JS 镜像与 Go 同口径。**教训**：派生自「已保存状态」的后端字段只能用于回显，不能用于「编辑中」的实时预览；预览逻辑要么前端按同源规则重算，要么后端提供带预览参数的接口——并写测试钉住两侧同口径。

43. **隔离容器真 Chrome E2E 的实操清单（mock 上游 + 断言写法）**（2026-12-21）：① mock 上游要按 uid 返回昵称（`/console/account` 读昵称表），否则面板 `balance_all`→`syncNicknames` 会把全部昵称改成 `MockNick-<uid4>` 并写回 auths；② mock 控制面 `null` 值重置为默认空容器（不是删键）；③ 401 失效潮第一次只累计 `session_dead_fails=1`（阈值 3 才禁用），断言应看 `auth_state=session_dead`/`session_dead_fails>=1`；④ 派发暂停卡片等 overview 刷新（5s 轮询或点刷新）后才渲染，11140/401 触发后立即断言会读到旧 DOM；⑤ `#cfgForm [data-realm]` 会先命中 tab 按钮（用 `label.fld[data-realm]`）；⑥ 日志频道单独筛选时无频道标签（`logNote` 才有 `N 行`）；种子行 7 位 uid 前缀不满足 `remarkSysLog` 的 8 位匹配（真实行 `CN主号(u-cn-ok-)` 才替换）；角色块 `innerText` 被 CSS 大写，用 `textContent`；⑦ 批量互斥 409 会作为 `console error` 出现（预期噪声），负向输入校验用例的 400/422 同理——测试里分类计数而非一律当失败；⑧ 每次改完 `app.js` 要 `docker cp` 进容器并重编 `/tmp/wb` 再跑浏览器（面板资源是 `go:embed`）；⑨ 冒烟容器固定名（`wb-smoke3`），跑完按 PID 停 mock/server、`docker rm -f`、删临时目录；⑩ 断言详情要截全（如整行 `innerText` 而非前 120 字符），否则失败时看不到后半段。

44. **merge 上游前要确认「上游 main 刚推的是不是只有测试」**（2026-12-21/22，`032612f`）：上游 `419e182`（跨站写闸标题）只提交了 `csrf_test.go`，`ff1f2c9`/`9234433`/`db4f7e5` 同样只提交了测试，生产实现（`172c639`/`9c6a652`/`8bbd685`/`c6506b7`/`7376163` 等，提交信息写明「上一批只提交了回归测试，生产改动被误留在 stash/随后才推」）在之后才推上 main。第一次 merge 到 `419e182` 后 `go test ./...` 12 项红（实测 `upstream/main@419e182` 自身也红：TestCrossSiteWriteBlocked / TestLoadCorruptFallsBackToBak / TestConcurrentUpsertKeepsAllOverrides / TestFlushStaleSnapshotCannotOverwriteNewer / TestSmallEndpointOverLimitIs413 / TestLateToolNameNotStripped / TestMessagesToolArgsBeforeNameNotLost / TestWatermarkMultipartBodyCappedBeforeSpool），核对 `git log upstream/main` 发现有新提交后 `git merge --abort` 重来。**教训**：① merge 前后各 `git fetch upstream` 一次并看 `git log --oneline <旧>..upstream/main`；② 合并产物测试红时先判断「是本地冲突解错」还是「上游自己就没实现」，可另解一份 `git archive upstream/main` 到容器跑同测试对照；③ 看到只有 `*_test.go` 的 commit 要警惕，它可能是「测试先行、实现待补」的半成品。

45. **发 Release 的命名与历史要照上游规则来**（2026-12-22，用户要求）：本仓发版标签/标题/正文对齐直接上游 `misakano7545/workbuddy2api-panel` 的 releases——标签 `v<上海日期不补零>.<HHMM>`（如 `v2026.12.19.1002`）、Release 标题 = 标签、`gh release create ... --generate-notes` 生成 `## What's Changed` + `**Full Changelog**: compare/<prev>...<cur>`；**每次 Release 必须有 history 正文**写清做了什么（自动 notes 或手写中文 `## 本次发版包含` / `### 新增` / `### 修复` / `### 验证`，`gh release edit --notes-file` 可补写），不许空 body。详规见「版本发布」。

46. **积分闸门只看「当前余额」会被并发与大请求穿透**（2026-12-22，`fix/credit-guard-projected-cost`）：用户设保留积分/积分保底 50/100 余额仍到 0。根因是 `reserveBlocked` / `floorBlockedForRealmModel` 只比 `e.credits`（请求结束才由 `NoteModelCost` 扣），① 余额 120、保留线 50 的号一笔 100+ 积分的请求照样放行；② 并发请求都看到同一份旧余额同时通过检查。修法：`upstream.EstimateCostTokens`（输入+输出预算，图片每张 1600 token）+ `pool.requestCostEstimateLocked`（实测 `CostPer1k` 优先、目录倍率 × 1/7300 兜底）预估本次扣费，`entry.creditsHeld` 记录在途占用，所有闸门按「余额 − 在途占用 − 本次预估」判；**选号与占住必须同一把锁内原子完成**（`PickExcludingForRealmTokensHold` / `PickExcludingForRealmCostHold` / `PickByUIDForModelTokensHold` 返回 `(acct, held)`，先选后占会被并发插队）；视频占用转交台账 `videoTaskOwner.releaseCredit` 并在终态/淘汰/TTL 定时器退回，否则残留占用会把账号永久算成余额不足。测试 `credit_projection_test.go`（pool/server）与 `cost_estimate_test.go` 钉住单笔大请求拦截、并发占用拦截、退回恢复、视频终态释放。

47. **「改了需重启」的配置键必须同时进 `restartRequiredFields`，且分叉分支融合后要在同一棵树上重验**（2026-12-23/24，`6670786`/`5078fba`）：① 上游 22afd9d 给 `panel.path` 的注释写明「改了需重启」，但只做了 normalize 与启动装配，没列进 `restartRequiredFields`——面板保存会报「已保存并立即生效」而实际访问路径没变（静默半生效，同族踩坑 2/18/19）。合并上游新增配置键时，凡「只在装配期读、没有热改入口」的字段逐项对照 `restartRequiredFields` 补齐并加断言（本轮补 `changed("panel.path", ...)` + `TestRestartRequiredIncludesAllAssemblyFields`）。② 两条各自验证过的分支（上游融合分支 + credit-guard 修复分支）真正 merge 后，`handler.go` 的选号路径同时被两边改过——文本自动合并零冲突不代表语义正确，融合后必须在新树上重跑 build/vet/全量测试/-race/真 Chrome E2E（本轮融合后 33 包 ok/3031 PASS/-race 6 包/526 断言全绿才确认）。③ E2E 夹具不要写死绝对日期：种子行固定 2026-12-23，跨天后「今天」预设只剩当日实时行，断言 `>=12` 失败——按「>0 且 <= 全量」或按相对日期写，否则测试会在第二天无故变红（同族踩坑 16 判据时效）。

48. **WARP 节点 E2E 与 12-25 借鉴两处的验证口径**（2026-12-25，`65b6a32` / `9e752bc`）：① 上游 `11b661c` 的 `warp://` 节点在隔离容器里无法完成 WireGuard 握手（测活 `health check timed out` 属预期），E2E 只验「注册→入库→URL 打码（`warp://172.16.0.2@162.159.192.6:2408`，私钥剥成 `password_set=true`）→编辑弹窗 URL 预填打码且密码留空→删除」链路；Cloudflare 注册用 mock 的 `/v0a4005/reg` 响应代替（需把 `api.cloudflareclient.com` 也写进容器 `/etc/hosts` 并加入自签 CA 的 SAN——第一次漏写 hosts 导致真实请求打到 Cloudflare 注册出 `162.159.192.7`，发现后删除该节点重来）。② 上游 400 + code 4001「param is invalid」归 `ErrBadParams` 必须同时登记 HTTP `Classify` 400 分支（`hasBusinessCode(body,"4001")`，避免 `40012` 前缀误伤）与 `hint.go` 的 `frameRequestCodes`（首帧 error 帧路径），只改一处会出现「HTTP 400 一次失败即停、流式首帧仍轮转」的分裂；实测 mock 注入 4001 后网关只打 1 次上游、两号均未罚。③ 全池模型限流 429（`modelBlockAllSoftRate` 分支）补 `Retry-After` 要按 `modelBlock.Until` 剩余秒数算并封顶 `maxRetryAfterSec`（600s），且不能碰 6004 配额分支「刻意不发头」的既有分流（`TestChatModelQuotaLockedReturns429` 会钉住）。④ 收尾清理：`.omc/tmp/` 里的历史合并草稿（`agents_patch.diff`/`new_merge_msg.txt`）与 `%TEMP%` 下 `e2e_*.out`/`fin_e2e_*.out` 属一次性产物，按「先看清再处理」删掉；`scripts/__pycache__`、`.playwright-mcp/` 不存在。

49. **真 merge 上游 5.13.x 头集批次的语义冲突与执行端脚本验证**（2026-12-27，`9adb627` / `99fb176`）：① `payload.go` 上游加 `cliVersion` 参数而本地有 `prepareBodyOptSess` / `prepareBodyOptSessBudget` 包装——保留本地三层包装并把 `cliVersion` 透传到底层 `injectClientExtras`；`handler.go` 上游新代码直读 `acct.Nickname` 改回 `NicknameValue()`；`cn_contract_test.go` 取上游移除 `x-codebuddy-request` 的新头集。② 容器 `sh` 不支持 `$PIPESTATUS`（报 `Bad substitution`），不要用 `cmd | tail` 判成败，直接 `go build ./...` 看退出码。③ **Python `open(p,"wb")` 先截断文件**：后续 `.write` 抛 `TypeError` 会把源码清成 0 字节——必须在内存里全部转换完再一次性写入；误清空且已 `git add` 过的可用 `git show :<path>` 从索引恢复（配合管道传内容，注意 Windows Python 读 `/tmp` 与 Git Bash `/tmp` 不是同一处）。④ 上游改 `device_token_file` 语义为文件优先后，`client.go` 字段注释不会自动更新，要同步修注释，否则 `_comment_device_token_file` 与代码注释口径漂移。

50. **`--generate-notes` 在区间内全是直推提交（无 PR）时只生成一行链接，等于没有 history**（2026-12-27）：上游 `v2026.12.25.2259` 和 `v2026.12.6.812` 的 body 只有一行 `**Full Changelog**: ...`。修法：`.github/workflows/binaries.yml` 的 `actions/checkout` 加 `fetch-depth: 0`，`gh release create --generate-notes` 后用 Python 统计 `- ` / `* ` 项目符号条目；没有则用 `git tag --list "v*" --sort=-version:refname` 找上一标签，取 `<prev>..<tag>` 的 `git log --pretty=format:"- %s (%h)"` 补写 `## 本次发版包含` 正文，`gh release edit` 后**回读 body 再核一次**；区间内零提交直接 `exit 1` 判红（不假绿）。`cmd/server/release_workflow_test.go` 用假 `gh`（`api` 子命令用 python 返回 JSON `{"body":...}`）+ 临时 git 仓实跑「有 PR 不动 / 纯直推补写 / 空区间判红」三条分支。写「规则」时必须同时有 CI/测试执行端。

51. **浏览器 E2E 夹具/选择器口径与临时还原核对**（2026-12-27，Playwright 60/60 断言轮）：① Git Bash `curl -d` 内联中文按 GBK 编码发出导致后端存乱码——改 Python `urllib` 发 UTF-8（同族踩坑 25）。② mock `/v3/config` 的 `data` 必须带 `agents: [{"name":"cli","models":[...]}]`，否则上游拉模型报 `no cli agent models found`；账号文件必须命名 `workbuddy*.json`（`LoadDir` 只匹配这个前缀）。③ 代理池提前导入未监听的节点会让账号出站报 `proxy route: no healthy proxy available`（池中有节点但无可用节点即拦截）——代理池视图放到其余视图之后测并测完删节点。④ `GET /panel/api/config` 返回外层包 `{config:{...}}`，而 POST 收裸配置对象（与踩坑 37② 同源，读写两侧不对称）。⑤ 选择器：分组下拉 `#accGroupFilter` 用 `value`（组名）选，`label` 带 ` (2)` 计数后缀；`#proxyAdd` 打开的是批量导入面板 `#proxyImportPanel`，`#proxyEditor` 由行内 `button[data-proxy-action="edit"]` 打开；`renderBalanceChart` 入参为 `[{uid, nickname, points:[{t:秒, c:余额}]}]`。⑥ **拆提交用 `git checkout HEAD -- <files>` 临时还原文件后，必须回读核对最终内容**：本轮拆 merge 提交时把 `AGENTS-pitfalls.md` 连踩坑 49–50 一起回滚掉，后续只改了「下一条为 51」字符串没生效（原文是 49），直到收尾 grep 才发现 49–50 正文缺失而 `AGENTS.md` 已写 `1–50`。改计数/编号类字符串用断言替换次数（`assert s.count(old)==n`），替换数为 0 立即报错。

52. **按冲突标记切片解冲突会删到标记外的共有行；`codeMarker` 子串匹配不防数字尾号相邻**（2026-12-27，上游 `4ea2c16` 合并轮）：① 用 Python 按 `<<<<<<< HEAD` / `=======` / `>>>>>>> upstream/main` 切片取「上游片段」时，冲突结束标记**之后**的双方共有行（如 `DeviceTokenFile string`）不在 `up_block` 里，而拼接位置若跳到共有行之后就把它静默删掉了——编译报 `c.DeviceTokenFile undefined` 才发现。规矩：解冲突片段只取标记内的行，标记外的公共上下文原样保留；解完立即 `go build ./...` 并 `git diff` 核对结构体字段数，别凭「冲突只剩两处」就信任手工切片。② 给 `IsChannelBlockedBody` 补数字码 `11128` 时先用了现成的 `HasCodeMarker`（内部 `codeMarker` 是 `strings.Contains(lower, ""code":" + code)`），结果 `{"code":111280}` 也返回 true（前缀子串命中）！**判 JSON 业务码必须优先用 `hasBusinessCode`（解析 JSON 递归比较 `code` 值，支持嵌套 `error.code`、数字与字符串形态、精确不等同前缀）**；`HasCodeMarker`/`codeMarker` 只适合宽松的文本兜底，不能拿它判「精确码」。③ 测「intl 开关开启后走账号凭证」这类多分支优先级用例时，先清理前面子步骤遗留的内存推送状态（`perUIDOnly` 会因池里残留别的号的按号推送而让本号不回退账号凭证）——多分支共享内存状态的测试每个场景开始先复位相关状态。

53. **`git archive` 在 Windows 也会把文件转成 CRLF；E2E 标记含 `11128` 被出站改码；页面内 `fetch` 不带面板密钥**（2026-12-27 复测轮实测）：① 以为 `git archive HEAD` 导出到 Linux 容器就是纯 LF，结果容器里 `go mod tidy -diff` 把 `go.sum` 46 行全判为差异（`-` 行每行末尾带 `\r`）——`git show HEAD:go.sum` 在对象库明明是 LF，根因是 **Windows `core.autocrlf=true` 下 `git archive` 会对未在 `.gitattributes` 显式钉 `eol=lf` 的文件套用工作区换行转换**（本仓 `.gitattributes` 只钉了 `*.js`，所以 `TestAppJS` 不受影响，Go 编译测试也不受影响，只有按字节比较 `go.sum`/`gofmt` 的工具会误报）。正确导出纯 LF 提交树：`git -c core.autocrlf=false archive HEAD | docker exec -i <c> tar -x -C /src`（或管道进 `docker run -i` 解 tar）。② 后台脚本里写 `> /logs/xxx` 但容器没挂载 `/logs` 卷时，shell 先报 `cannot create /logs/...: Directory nonexistent`（退出码 2）**压根没执行命令**——不能把重定向失败的退出码当成被测命令的结果；要看真实退出码就输出到容器 `/tmp` 或确保挂载目录存在。③ E2E 想测试 `11128` 渠道拦截重发，在 mock 里匹配请求文本标记 `__E2E_11128_RETRY__`，结果 mock 收到的是 `__E2E_11-128_RETRY__`——**本仓出站清洗会把消息文本里的 `11128` 规范成 `11-128`**！测试标记不要含业务码数字，用无语义串（如 `__E2E_CHANCHECK_RETRY__`）。④ Playwright 里 `page.evaluate(() => fetch("/v1/chat/completions", ...))` **不会自动携带 `localStorage` 里的面板密钥**（面板只在 `api()` 辅助函数里手动加 `Authorization: Bearer`）——直连测试 `/v1/*` 接口必须显式传 `headers: { Authorization: "Bearer " + key }`，否则拿到 401 还以为是上游或模型问题。⑤ 手动用 `Pool.AuthByUID` 或直读 `auth` 结构字段前先看有没有加锁访问器（`DeviceTokenValue()` / `NicknameValue()` 等），别给 `-race` 埋雷。
