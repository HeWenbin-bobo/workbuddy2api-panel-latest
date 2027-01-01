# AGENTS 参考资料：验证与验收（Docker / 浏览器冒烟 / 远端部署 / QwenPaw）

> 本文件从 `AGENTS.md` 拆出（2026-12-24）。**跑测试、起服务、做浏览器冒烟、远端部署或 QwenPaw 通道操作时读这里**；规则类约束仍以 `AGENTS.md` 为准。

## 验证与验收

### 本机工具链与 Docker 测试

- 改动后至少跑 `go build ./...`；有测试的包跑 `go test ./...`（全仓跑，别只跑自己改的那个包）。
- **本机（Windows / 开发机）没有 Go 工具链，但 `node.exe` 在 PATH 里**（2026-12-11 实测更正，旧文写成"没有 node"是错的）：`go build` / `go test` 仍必须走 Docker（`golang:1.26` 镜像，实际 1.26.11 满足 `go 1.26.10`），而**浏览器冒烟可以直接用宿主机的 node + agent-browser**，不必为浏览器再装一套。**不要**因为本机 `go: command not found` 就跳过编译与测试，也不要把「没跑」说成「跑过了」。每次先 `where node` / `docker version` 实测，别照抄旧结论。
- **用 Docker 跑测试必须装 node，否则前端测试会被静默跳过**：`internal/panel` 有大量 `exec.LookPath("node")` 兜底 `t.Skip`，`golang` 官方镜像里**没有 node**，所以裸跑 `go test ./...` 会输出 `ok ... 32s`（退出码 0）却把整批 `TestAppJS*` 前端渲染用例跳过。**不要写死 SKIP 数**——它随上游新增测试浮动（2026-12-14 实测 24 个；当前 `TestAppJS*` 92 个（会随增删测试浮动，以实测 PASS 数与 0 非预期 SKIP 为准，见顶部「当前基线」））。SKIP 的构成稳定（另有一个时段浮动项：每天 **CST 21:00–24:00** 之间 `internal/pool/expiring_today_first_test.go` 的 `expFirstNow` 会主动 `t.Skip("测试临近 CST 零点，跳过")` 保护「今天 +2h 仍落在今天」假设，此时会多 9 个 `TestExpiringFirst*` SKIP、总数变 33，属既有设计不是回归；其余时段固定为 24 个）：root 下权限用例 4 个（`TestSaveConfigWhenDirNotWritable` / `TestLoadDirReportDirErrors` / `TestSaveAtomicPermissionHint` / `TestFaultReadOnlyDirPOSIX`）、升级/fixture 冒烟 4 个（`TestUpgBinaryUpgradeSmoke` 需 `WB2API_UPGRADE_OLD_SRC`，`TestRestartFixtureProcess` / `TestInstallFixtureProcess` / `TestInstallReplacesRestartsAndRecovers`）、`TestOfficialParity` 对拍 1 个、需真实账号/真实网络的 live 探针 15 个。验收口径是**逐个列出 SKIP 并说明原因**，而不是拿旧数字比对；同时打印 `--- PASS: TestAppJS` 的条数证明 JS 真跑了。
- **Debian 官方源会 502，node 从 npmmirror 下 tarball 更可靠**（2026-12-09 实测）：`apt-get install nodejs` 连续失败（`Connection failed` / `502 Bad Gateway`，换阿里云镜像又 404）。可用做法：`curl -fsSL -o /tmp/node.tar.gz https://npmmirror.com/mirrors/node/v20.19.2/node-v20.19.2-linux-x64.tar.gz && tar -xzf /tmp/node.tar.gz -C /usr/local && ln -sf /usr/local/node-v20.19.2-linux-x64/bin/node /usr/local/bin/node`。**别用 `.tar.xz`**——`golang:1.26` 镜像里没有 `xz`，`tar` 会直接失败。
- **依赖下载失败要换 GOPROXY，别当成代码问题**：`proxy.golang.org` 在本机网络下会 `EOF`，导致整批包报 `[setup failed]`（不是编译错误，很容易误判）。加 `-e GOPROXY=https://goproxy.cn,direct` 重跑即可。
- **`set -e` + 只读挂载会让测试"静默不跑"**：`go mod download all` 在 `:ro` 挂载下写 `go.sum` 失败，`set -e` 会把整个脚本中断，`go test` 压根没执行，输出却是 `EXIT=0`、FAIL/SKIP 全空——和"全绿"长得一模一样（同族踩坑 9 的假绿）。验证脚本里别对 `go mod download` 用 `set -e`，并且**跑完必须打印 `ok` 包数与 SKIP 数**，两者都对才算真跑过。

- **本机检出的 Go 文件是 CRLF，`gofmt -l` 会全量误报**（2026-12-09）：`core.autocrlf=true` 下 `gofmt -l ./cmd ./internal` 报出 721 个文件"未格式化"，那不是真的格式问题。要判格式就把工作区拷进容器后先 `dos2unix`/`sed -i 's/\r$//'` 再跑；或者只对本次改动的文件用 `git diff --check` + 人工看。**别为了消这个警告去全仓 `gofmt -w`**，那会把整个仓库刷成一次巨大 diff。
- **用 Python 脚本批量改文件后要把行尾改回去**：`io.open(..., "w")` 写出的是 LF，而 Windows 检出的工作区是 CRLF，混用后 `gofmt` 与 `git diff` 都会出噪音。要么统一走 `Edit` 工具，要么写完把该文件转回 CRLF（`b.replace(b"\n", b"\r\n")`）。
- **用 `git archive HEAD` 导出干净提交树到 Linux 容器验证时加 `-c core.autocrlf=false`**（2026-12-27 实测）：Windows 默认 `core.autocrlf=true` 会让 `git archive` 把 `.gitattributes` 未显式钉 `eol=lf` 的文件（如 `go.sum`）转成 CRLF 打进 tar，Linux 里 `go mod tidy -diff` 会报全文件换行假差异。正确写法：`git -c core.autocrlf=false archive HEAD | MSYS_NO_PATHCONV=1 docker run --rm -i ... sh -c 'mkdir -p /work/src && tar -x -C /work/src && cd /work/src && ...'`；验证产物日志写容器内 `/tmp` 或已挂载且已存在的目录（写未挂载的 `/logs` 会在 shell 重定向阶段失败，退出码不是被测命令的）。往容器跑多行 Python 优先 `docker exec -i <c> python3 - <<'EOF'` 走 stdin，避免宿主 cmd/bash 双重引号转义。
- **验证要在 Docker 里做、不要把测试脚本落到本机**：脚本走 stdin 传给容器（`docker run -i ... node - <<'EOF'`），源码目录用 `:ro` 只读挂载，产物留在容器 `/tmp`。Windows 下 Git Bash 会把容器内路径 `/src` 改写成 `C:/Program Files/Git/src`，**必须加 `MSYS_NO_PATHCONV=1`**。
- **源码同步进容器用 `docker cp` 或本地临时 tar + `docker cp`，同步后核对 sha256（2026-12-28 踩坑 55）**：Windows Git Bash 下 `git ls-files -z | tar --null -T - -cf - ... | docker exec -i ... tar -x` 长管道偶发静默漏拷部分文件（表现为「代码改了但容器里测试/页面还是旧逻辑」）。稳妥做法：先在宿主 `$TEMP` 生成 tar 文件再 `docker cp` 进容器解压，或直接 `docker cp <目录>/. <容器>:/path/`；编译 E2E 二进制前在容器内 `grep` 新增标识并核对容器内 `/panel/app.js` 的 `sha256sum` 与宿主一致。`docker cp` 一次只接一个源路径（`docker cp a b c dst` 会报错）。
- **全细节浏览器 E2E 的稳定性要点（2026-12-28）**：① 面板有 5s 轮询与保活，`page.goto(..., {waitUntil: 'networkidle'})` 会超时，统一用 `waitUntil: 'domcontentloaded'` 再 `waitForFunction` 等具体 DOM；② 主动 `SIGTERM` 重启网关前先 `await page.close()`，重启后新建 `page` 重连，避免停机窗口的 `Failed to fetch` 被误记成产品 console.error；③ 「测」按钮走的是能力探针（`Scheduler.ProbeModel`），mock 上游若只回普通文本会挂到 60s 超时——mock 要识别消息里的 `/external/probe-<nonce>.txt` 并回 `name:"Read"`、`file_path` 带同一 nonce 的 `tool_calls` SSE，且 SSE 响应写显式 `Content-Length` + `Connection: close`（不写长度又不 chunked 的 HTTP/1.1 keep-alive SSE 客户端读不到 EOF）；④ 测「再点同一按钮收起浮层」必须发真实鼠标点击（`pointerdown` 捕获阶段 + `click` 完整序列），只调 `click` handler 测不出 `pointerdown` 先关后 `click` 又重开的冲突；⑤ `paused` 等 `omitempty` 布尔字段在 false 时 JSON 里省略，断言写 `!obj.paused` 不要写 `obj.paused === false`。

- **统计 `TestAppJS` PASS 数与 SKIP 明细必须加 `-v`（2026-12-30）**：`go test ./...` 不带 `-v` 时即使全部通过也不打印 `--- PASS:` / `--- SKIP:` 行，`grep -c "^--- PASS: TestAppJS"` 会得到 `0`（误判成前端没跑）。正式验收跑 `go test -v ./... -count=1` 后统计 `OK_PKGS`（`^ok` 行数，不含 `[no test files]`）、`grep -c '^--- PASS: TestAppJS'`、`grep -c '^--- PASS:'` 与逐个 `grep '^--- SKIP:'`。
- **容器内重启被测网关必须确认旧进程彻底退出（2026-12-30 踩坑 60④）**：`kill $PID; sleep 1; 重启` 在优雅停机超过 1s 时会让新进程 `bind: address already in use` 失败退出，后续测试一直打**旧进程**（表现为「配置已写盘但行为还是旧的」）。用 Python 遍历 `/proc/<pid>/cmdline` 精确匹配二进制绝对路径，SIGTERM 后轮询进程目录消失（超时补 SIGKILL），确认 0 个残留后用 `subprocess.Popen(..., start_new_session=True, stdin=subprocess.DEVNULL)` 启动，并同时校验 `p.poll() is None` + HTTP 200 + 匹配 PID 唯一。所有经 `docker exec ... bash -c` 传复杂多行脚本时，优先 `docker exec -i <c> bash -s <<'EOF'` 走 stdin，绝不用多层引号嵌套转义。
- **容器无 pip 时跑 `scripts/autobot_test.py`（2026-12-30）**：`autobot.py` 依赖 `yaml`；容器没 pip 时可从宿主机其它 Python 环境拷 `site-packages/yaml/*.py`（纯 Python 文件，不带平台相关的 `_yaml` 扩展）到容器 `/tmp/pyyaml_pure/yaml/`，加 `PYTHONPATH=/tmp/pyyaml_pure` 运行——PyYAML 会自动回落纯 Python `SafeLoader`，测试与 YAML 校验结果等价。

- **面板前端渲染不能靠 grep HTML 判断**：`app.js` 里的列表/表格是 JS 动态渲染，静态 HTML 里根本没有那些文本。要看渲染结果就真实执行 `app.js`（在容器里用 node + `vm` 切出目标函数跑），或起服务真正打开页面。

### 本机真实账号探针与凭证边界（2027-01-01）

- 用户提供的 `wb-accounts-export.zip` 含 CN/global 真实授权，仅限本机最小必要测试；先 `git check-ignore -v -- wb-accounts-export.zip` 与 `git ls-files --error-unmatch` 确认忽略且未跟踪，不解包到仓库或 Docker build context。
- 解包到独立 `%TEMP%` 目录，只读文件名/结构时也不要把凭证字段输出到终端；凭证不得进入 URL、命令参数、日志、截图、浏览器 profile、mock 夹具或对外报告。临时目录与浏览器测试目录分开，结束清理。
- 默认只执行只读、低成本的余额/目录/最小业务探针，且显式关闭所有 `schedule.*_enabled`、`pool.quota_scan_enabled`、自动更新与账号热重载写回。**不得**为了闭合 SKIP 自动执行签到、领奖、建分享渠道、出图/视频、任务 accept/report 或其它非幂等/计费动作；须用户另行明确授权。
- 真实探针与 mock E2E 不共用配置、账号目录、profile 或输出目录。`git archive` 只含提交树，不含被忽略 ZIP；但自行打工作区 tar / Docker context 时必须显式排除真实授权及解包目录。
- **真实探针验收口径（2027-01-02 补充）**：真实测试结果必须同时记录 Go 退出码、HTTP 状态和业务语义。`TestZZLiveProbe*` 旧实现只打印结果，遇到 401/403/无 HTTP 响应仍可能 `PASS`；新增 `requireLiveProbeResult` 对认证/传输失败 fail-fast，但保留对预期参数 4xx/5xx 的观察。出现 `Session has been revoked` 且 `VerifySessionByRefresh` 返回 `dead` 时立即停该域后续请求，不用重试刷绿；报告只记录脱敏状态、错误码、数量与阻断，不记录凭证、UID、账号名或请求 ID。`#257` 的 CN/GL 两侧 `X-Client-*` 契约以 `headers.go`、`client_identity_test.go` 与官方 5.13.x 抓包为准，旧断言不得覆盖现行契约。
- Git Bash 调 Docker 时，除了 `MSYS_NO_PATHCONV=1`，镜像内 Go 可能未写入 `PATH`：可直接用 `/usr/local/go/bin/go`，`-w /work/src` 也必须禁路径转换；容器 `sleep 3600` 到期退出不是测试失败。恢复历史 E2E 脚本后先审查并跑 `node --check`，`/n`、`/x00` 是已知转义损坏，不得把脚本语法错误当产品 RED。



- **Docker 里能做的验证不止 build/test，还包括起真实二进制做端到端冒烟**（2026-12-02 补）：`golang:1.26` 容器里 `go build -o /tmp/wb ./cmd/server` 后直接跑，配 `-p <宿主机端口>:7863` 暴露给宿主机，就能用 curl / Playwright 打真实 HTTP。要点：
  - 服务默认只绑 `127.0.0.1`，容器内要改 `WB2A_LISTEN=0.0.0.0:7863`（**不是** `LISTEN`——环境变量名以 `cmd/server/config.go` 的 `os.Getenv` 为准，猜错会静默回落配置文件值）。
  - 配置不存在时会**自动生成并写入随机 `api_key`**；脚本里要读回该值再带 `Authorization: Bearer`，否则全是 `invalid_api_key`。
  - 关容器用 `docker rm -f <name>`，冒烟容器命名固定（如 `wb-smoke`）便于清理。
  - **冒烟端口先查占用，别默认 7863 空闲**（2026-12-11 实测）：宿主机 7863 当时已被一个**本任务之外的现有进程**占用（`netstat -ano | grep 7863` 能看到 PID），而容器映射到已占用端口时 `docker run` 仍会成功、`docker port` 却打不出映射。此时 curl 打到的是**那个旧实例**：`/panel/` 404、带新 key 的 overview 401，很容易被误判成「本次改动把鉴权改坏了」。正确做法：`netstat -ano | grep <端口>` 先看，被占就换一个（本轮用 17863）；**绝不按进程名去杀那个占用者**，它不是本任务派生的（同 OMC 进程安全线）。判别信号：同一 key 在**容器内** `wget` 自测能通、宿主机不通，就说明打错地方了。
  - **Windows 上 `docker exec <容器> ls /tmp/...` 也要加 `MSYS_NO_PATHCONV=1`**：否则容器内路径会被 Git Bash 改写成本机临时目录，报 `cannot access 'C:/Users/.../AppData/Local/Temp/wbhome'`——这是路径转换问题，不是文件真不存在。同样地，`curl -o /tmp/x.json` 写到的是 Git Bash 的 `/tmp`（不是 Windows Python 看到的那个），**JSON 结果直接管道进 `python -I` 读 stdin**，别跨程序传 `/tmp` 路径。

### 浏览器冒烟（真 Chrome / Playwright / agent-browser）

- **全细节浏览器 E2E（2026-12-21 落地）**：隔离容器（固定名 `wb-smoke3`，镜像 `wb-gonode:1.26` = golang:1.26 + node v20.19.2 + python3）+ 容器内 mock 上游（HTTP 18900–18904 / TLS :443 / CONNECT 隧道代理，`/etc/hosts` 把上游域名指到 127.0.0.1 + 自签 CA 进系统信任库）+ **宿主机 Playwright 真 Chrome**（`NODE_PATH="$(npm root -g)" node e2e.js`，脚本与 mock 都只放 `%TEMP%`/容器 `/tmp`，不入库）。改 `app.js` 后要 `docker cp` 进容器并重编 `/tmp/wb`（资源是 `go:embed`）。每轮先跑 reset 脚本回到种子态，断言详情要截全；跑完按 PID 停 mock/server → `docker rm -f wb-smoke3` → 删临时目录。覆盖口径与实操坑见踩坑 43。
- **真实浏览器验证用 Playwright，但产物要立刻清掉**：MCP 会把快照/console 日志写到 `.playwright-mcp/`，**快照含页面表单明文**（踩坑 13）。验证完 `rm -rf .playwright-mcp`，该目录已在 `.gitignore`。面板 key 存 `localStorage['wb2api.key']`，注入后重载页面即可免登录。
- 面板行为改动要实际起服务、开页面做真实渲染冒烟；改判定函数必须对应改 UI 展示，两侧口径一致（见「面板与引擎判据同源」）。
- **浏览器真实渲染冒烟属于「合并前必做」，且必须在分支上完成**（2026-12-09 实测教训）：合并上游或较大面板改动时，先把服务真实起起来、用 Playwright 打开页面逐个点过**再**合 main。顺序不能反——「先合 main、再说稍后补冒烟」会把未验证的 UI 直接推到线上分支。起服务的做法：`golang:1.26` 容器里 `go build -o /tmp/wb ./cmd/server`，`WB2A_LISTEN=0.0.0.0:7863` 起进程，宿主机 `-p <端口>:7863` 暴露；配置不存在时服务会自动生成并写入随机 `api_key`，读回它再注入 `localStorage['wb2api.key']` 并重载页面免登录。
- **冒烟要覆盖「有数据」的渲染路径，不能只看空态**：空账号池下很多卡片/表格本来就隐藏（如「派发暂停」`holdsBox` 无暂停时 `hidden`），只看空页会漏掉渲染缺陷。做法是真实点击每个页签/视图，再对纯前端渲染函数（如 `renderHolds`）直接喂构造数据，确认表格行数、按钮文案、格式化后的时间/计数都对。
- **切视图要用真实点击，不要在 evaluate 里直接改 `location.hash`**：hash 赋值不触发 `hashchange` 监听时，视图 `hidden` 仍为 true，会误判成"导航坏了"。用 `browser_click` / agent-browser 的 `document.querySelectorAll('[data-view]')[i].click()` 点导航项，点完等一帧再读 `section.view` 的 `hidden`。
- **agent-browser 是 Playwright 的可用替代，本机已装**（2026-12-11 首次实测跑通）：`agent-browser skills get core` 先看用法，然后 `open` / `snapshot -i` / `eval` / `close` 即可驱动真实 Chrome。两个实测坑：Chrome 自动拉起失败（`exit code 3 ... DevToolsActivePort`）时 **`--args "--no-sandbox"`** 就能开；`eval` 传 JS 时**别用单行 `if (x) a=1; else a=2;`**（CLI 会报 `Invalid left-hand side in assignment`），改成 `x ? (a=1) : (a=2)` 或完整 if/else 块。面板 key 同样注入 `localStorage['wb2api.key']` 后重载。
- **验证「值真的生效」要读计算样式，不能只读属性字符串**：余额趋势色板那类 bug 的现场就是「DOM 里 6 条 `<path>` 都在、`stroke` 属性写着 `var(--bh-1)`，但变量没定义」。正确断言是 `getComputedStyle(path).stroke` 去重后有 6 个不同颜色（本轮实测 `rgb(240,224,112)` / `rgb(167,250,112)` …），而不是 `path.getAttribute('stroke')` 非空。**深/浅两套主题要分别测**：先把 `data-theme` 原值存下来，测完还原；`document.documentElement` 初始没有 `data-theme` 属性时代表深色（`:root`），设成 `light` 才走浅色块——只测当前主题等于另一半没验。同理，配色/曲线类改动要**喂构造数据**调用渲染函数（`renderBalanceChart(series)` / `renderAccounts(list)` / `renderHolds(rows)`），空态看不到任何曲线。
- **页面控件「没找到」先查它是不是在折叠的 `<details>` 里**：代理池的租约 / 国家偏好 / 单节点账号上限都在默认收起的「高级」区块，`innerText` 查不到关键词不代表控件丢了。用 `el.closest('details').open = true` 展开后再断言；`index.html` 里 grep 到、浏览器里"没有"，多半是这个原因，而不是合并时被删了。

### 协议与响应形态验收

- **改动协议形态 / 收尾帧时，测试必须带「变异判据」**（2026-12-11 实测）：本仓自己的测试全绿也漏掉了「假 choice 帧让 new-api 收不了尾」（踩坑 24），因为旧断言本身就是按旧行为写的。有效做法两步：① 把对端的收尾契约写成断言（这里复刻 new-api 只认「空 choices 的 usage 帧」或「finish+usage 同帧」两条）；② **把实现临时回退成旧版（测试保留）跑一遍，新用例必须红**，并留下旧形态确实收不了尾的对照组，然后恢复修复版。只写「新行为应该长这样」的正向断言，抓不住「对端根本不认这个形态」这类缺陷。回退/恢复用 `git checkout HEAD -- <文件>` 前先备份修复版到临时目录，恢复后 `git diff --stat` 确认与预期一致。
- **协议改动要在真机上用「对端断言」验一遍，不要只验 HTTP 200**（2026-12-14 补充）：本地单测只能证明「本仓输出符合本仓预期」。12-14 合入有状态 responses 后，真机验证的判据是**语义**而不是状态码——`previous_response_id` 续链必须让模型答出上一轮内容（本轮答出「42」），`cancel` 对已完成响应必须 409 而非 200，`DELETE` 后 `GET` 必须 404。流式则数三类帧：`data:` 帧数、**空 choices 帧必须为 0**、`[DONE]` **恰好 1 条**，以及 usage 是否落在带 `finish_reason` 的终态帧上（踩坑 24 的回归点）。**「HTTP 200」在协议层几乎不携带信息。**
- **有状态 `/v1/responses` 的验收清单**（2026-12-14）：`store:true` 落库 → 用返回的 `resp_*` 作 `previous_response_id` 续链 → `GET /v1/responses/{id}` 200 且 `status=completed` → `input_items` 分页字段齐全 → 对已完成 id `cancel` 得 409 `response_not_cancellable` → `DELETE` 后再 `GET` 得 404。注意 `max_output_tokens` 太小（如 64）时上游可能把预算全烧在思考上、正文为空，**这时续链仍然成功但看起来"没答"**，验历史回放要用 512 量级的预算。

### 其他验收口径

- 定时任务/签到类改动：核对「企业版 / API Key 账号不签到」之类账号类型分支。
- 网络/代理层改动（`internal/upstream` / `internal/proxypool`）优先用真实连接写钉行为的测试（参考 `internal/upstream/testdata` 的做法：用真实 TLS 连接钉死 Connection 头不破坏连接复用）。
- CI 与发布改动先在分支上验证工作流语法，再合 main。
- **验收口径要落到「代码判定 + 面板展示 + 文档」三处，只改一处必然失配**（同族踩坑 1/2/3：引擎说能签、面板说不能签、README 说第三种口径的分裂）。
- **「零命中」日志先怀疑「定位假设错了」或「前一步刚补过」，再下「本来就没有」的结论**：零命中是最需要追的证据信号，不是安全信号。
- **「补充/扩展/规范化」类后处理，先问「目标字段有没有硬性长度或格式约束」，有就排除**：避免把合规字段改坏（同族：模型别名通配、配置项补全）。
- **「以模板为准」的判据必须用相对比，不能用绝对常量**：先去模板真实值里数一遍，别把「我以为应该是 X」写成硬编码常量。
- 每轮实测发现的缺陷要回写为「踩过的坑」新条目（最大编号 +1），并在下轮改动时按编号复核，不让同一缺陷换皮复发。

### 远端部署与 QwenPaw 通道

**远端服务器（Docker 部署）的升级流程**（2026-12-05 实证，服务器 `100.114.203.61`）：

```bash
# 1) 备份（镜像 tar + 配置 + 账号 + 状态 + 容器 inspect）
TS=$(date +%Y%m%d%H%M); mkdir -p /root/wb2api-backup-$TS
cp -a /opt/wb2api-panel/{config.json,auths,data} /root/wb2api-backup-$TS/
docker inspect wb2api-panel > /root/wb2api-backup-$TS/container-inspect.json
docker save wb2api-panel:<旧标签> -o /root/wb2api-backup-$TS/image.tar

# 2) 构建（服务器 git/docker/goproxy 都通，直接在上面构建）
git clone --depth 1 --branch <分支> <repo> /root/wb2api-src && cd /root/wb2api-src
docker build --build-arg GOPROXY=https://goproxy.cn,direct -t wb2api-panel:new-$TS .

# 3) 切换：旧的改名保留（秒级回滚），新的用**完全相同**的参数起
docker stop wb2api-panel && docker rename wb2api-panel wb2api-panel-old
docker run -d --name wb2api-panel --restart unless-stopped --user 10001:10001 \
  -e TZ=Asia/Shanghai -e WB2A_LISTEN=0.0.0.0:7863 \
  -p 127.0.0.1:7863:7863 -p <tailscale-ip>:7863:7863 -p 172.17.0.1:7863:7863 \
  -v /opt/wb2api-panel/auths:/app/auths -v /opt/wb2api-panel/data:/app/data \
  -v /opt/wb2api-panel/config.json:/app/config.json wb2api-panel:new-$TS
```

升级后必查：`docker ps` 状态 healthy、启动日志**没有** `Fatal` / `拒绝启动` / `proxy pool: proxy not found`（见踩坑 20）、`GET /panel/api/overview` 的 `version` 变了而 `accounts` 数量与升级前一致、发一个真实 chat 请求确认 200。**升级前必须先把 `docker inspect` 的 Mounts/Env/Ports 抄下来**，`docker run` 的参数要逐字一致（端口有三份绑定、`--user` 与 `WB2A_LISTEN` 都不能漏）。

**远端没有 SSH 时用 QwenPaw**（见踩坑 21）：它在这台服务器上有 `execute_shell_command` 工具，能跑上面全部命令。**优先走 REST API 而不是它的 Web 控制台**（控制台对话区会启动失败，见踩坑 21 更正）：`POST /api/console/chat/task` 提交任务 → `GET /api/console/chat/task/{task_id}` 轮询到 `finished`，返回里能看到每次 `execute_shell_command` 的真实命令与输出。**发 JSON body 时必须纯 ASCII 或显式 UTF-8**，本机 Python 默认把中文编成 GBK，会一律报「解析 body 错误」（踩坑 25）。

**QwenPaw 通道的四个实操要点**（2026-12-14 实测补充）：
- 用户名是 **`hwb`**（不是 `admin`/`root`；服务端 `GET /api/auth/status` 返回 `{"enabled":true,"has_users":true}`，版本 `2.3.0.post1`）。
- 同一 `session_id` **串行**：正在跑时再提交返回 `409 A task is already running for this chat`，换一个 `session_id` 即可并行。轮询到 `status:"finished"` 才算完；`plugin_call_output` 里 `data.arguments` 是命令、`data.output` 是输出。
- **agent 会把密钥类输出脱敏**（`sk-***`），`base64` 也会被识别。需要测试实例的密钥时**本地生成一个已知值写进测试配置**，别想办法绕过脱敏（踩坑 29）。
- 一次任务里可以跑多行 shell（`set -e` + heredoc 都行），但**长命令（>2 分钟）要放后台**：`nohup ... > log 2>&1 &` 后轮询日志，否则任务会等到超时。

**在服务器上构建测试镜像**（2026-12-14 实测，比在本机 Docker 里跑更有说服力）：
```bash
git clone --depth 1 --branch <分支> <repo> /root/wbtest-src
cd /root/wbtest-src && sed -i 's#dl-cdn.alpinelinux.org#mirrors.aliyun.com#g' Dockerfile   # 或复制成 Dockerfile.test
docker build -f Dockerfile.test --build-arg GOPROXY=https://goproxy.cn,direct -t wb2api-panel:test-<日期> .
```
**`alpine:3.20` 的 `apk add` 在国内网络下极慢**（几分钟只下几个包），不换源会误以为卡死（踩坑 29）。构建前先 `ps -ef | grep "docker build"` 确认没有**并行构建**（QwenPaw 的 agent 可能自己补起一条）。

**真机旁路测试容器的标准参数**（12-14 实测可用，逐项都是安全边界）：
```bash
docker run -d --name wb2api-test-merge --restart no --user 10001:10001 \
  -e TZ=Asia/Shanghai -e WB2A_LISTEN=0.0.0.0:7863 \
  -p 127.0.0.1:7865:7863 -p <tailscale-ip>:7865:7863 \
  -v /opt/wb2api-panel/auths:/app/auths:ro \
  -v /root/wbtest-run/data:/app/data \
  -v /root/wbtest-run/config.json:/app/config.json \
  wb2api-panel:test-<日期>
```
配置从生产 `config.json` 复制后**改这几项**：`schedule.{checkin,travel,activity,keepalive,growth,balance_refresh,task_sweep,window_probe,web_activity,blackcat}_enabled=false`、`pool.quota_scan_enabled=false`、`accounts.reload_interval="0s"`、`update.auto_enabled=false`、`state_file=/app/data/state.json`、**`api_key` 换成本地生成的已知值**。启动日志应逐个打印「已禁用」——那是隔离生效的证据。
