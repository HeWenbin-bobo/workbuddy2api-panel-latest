# X-Device-Token 供给与接入（内置供给器 / 外部供给器）

WorkBuddy 5.13.x 桌面端在登录、刷新、对话等第一方请求都带 `X-Device-Token`（`v3:...`，
尺寸随软件清单增长：干净机器实测约 1.2KB，软件多的机器 22–30KB）。本仓库**不下载、不分发**官方 `native/turing-sdk` / Node / Wine，
也不伪造令牌：令牌必须由官方 SDK 生成（SDK 目录由用户自备），再交给网关。

> 仅用于个人自用、本人合法授权的账号。令牌是设备凭据：不要提交、截图或贴到公开 issue。
> 干净机器 `v3:` 基础令牌约 1.2 KB，官方 5.13.2 Windows 完整特征块实测可达 **28–38 KB**（issue #441）。
> 网关单令牌上限由 `upstream.device_token_max_len` 决定（默认 **131072 字节 = 128 KiB**，合法 1024..1048576，保存即热生效），
> HTTP 推送 body 上限同步跟随（令牌上限 + 8 KiB 信封余量）。脚本侧默认上限同为 131072（可用环境变量 `DEVICE_TOKEN_MAX_LEN` 覆盖）。
> 只接受单行可见 ASCII（0x21–0x7e）。

## 1. 供给方式

### 方式 A：内置供给器（推荐，配置即用，无需 cron/systemd）

在 `config.json` 的 `upstream` 里配 `device_token_sdk_dir`（+ 可选 `device_token_node`），
网关进程自己每 **4 分钟**（失败后 1 分钟重试）拉起官方 SDK 取一枚令牌，写入内存全局
推送槽位（TTL 5 分钟，对齐官方令牌约 5 分钟寿命上限；供给器停掉或持续失败后最迟 5 分钟自动失效，不发过期令牌）。保存配置即热生效，无需重启，也不用再
单独装 Node 或配定时任务。

```json
{
  "upstream": {
    "device_token_sdk_dir": "/opt/turing-linux/turing-sdk",
    "device_token_node": "/opt/turing-linux/node.exe"
  }
}
```

- 对应环境变量：`WB2A_DEVICE_TOKEN_SDK_DIR`、`WB2A_DEVICE_TOKEN_NODE`。
- `device_token_node` 空 = 用 `PATH` 里的 `node`。Windows 上可填桌面端
  `WorkBuddy-app.exe`（自动以 `ELECTRON_RUN_AS_NODE=1` 运行，不弹控制台窗口）；
  非 Windows 上填 `.exe` 路径会自动经 `wine64` / `wine` 执行，并自动把脚本与 SDK
  路径转成 `Z:\...`；子进程 stdout/stderr 落临时文件（规避 wineserver 管道阻塞）。
- SDK 目录兼容两种客户端布局：带 `index.cjs` 的垫片目录，或只有
  `build/Release/turing_sdk.node` 的国内客户端目录（社区实测缺 `index.cjs`）。
- 启动子进程前，SDK 根目录与 `build/Release` 两处的 `turing-sdk-variant.json`
  若存在都必须有效且为 `domestic`；非国内版、冲突或损坏时直接拒绝加载。
- 官方 SDK 的异步完成回调挂在宿主 UI 循环上：macOS 需要推动 `CFRunLoop`，
  Windows 需要推动 Win32 消息队列。供给器会在临时目录按需编译一份极小的
  N-API 消息泵（macOS 用 `clang`，Windows 用 `cl` / `clang-cl`，Wine 下用
  `x86_64-w64-mingw32-gcc`）；没有对应编译器时退回直连 SDK。令牌写出后
  原子落地到临时文件，即使 Wine 子进程析构异常退出也能取回；Windows 原生
  子进程只继承必需的系统变量，不把面板宿主凭据透传给 SDK。
- 状态：`GET /panel/api/device_token` 的 `auto` 块给出是否启用、上次尝试/成功时间、
  下次尝试时间与最近错误（不含令牌正文）；此模式下全局状态 `mode/source` 为 `auto`。
- 内置供给器产生的是**本机单一设备令牌**，优先级同全局推送（低于按号推送和
  `device_token_file`）。需要多号隔离仍用按号目录 / 按号推送。

### 方式 B：外部供给器脚本（跨机器 / 不想让网关拉子进程）

`scripts/device-token/generate.cjs` 用官方 SDK 生成一枚令牌并（原子）写文件，
或直接 `PUT` 到面板 API。每次运行只取一枚，外部每 3–4 分钟执行一次（官方约 5 分钟刷新）。

```bash
# 写文件（网关侧配 upstream.device_token_file 指向它）
node scripts/device-token/generate.cjs \
  --sdk /path/to/resources/app.asar.unpacked/native/turing-sdk \
  --out /var/lib/workbuddy/device-token.txt

# 写到文件同时推送到面板（按号推送加 --uid；不加为全局）
node scripts/device-token/generate.cjs --sdk <sdk> --out <file> \
  --push http://127.0.0.1:7863 --api-key <面板 api_key> --uid <uid> --ttl 600
```

参数：`--channel 109144`（CN 默认）、`--product WorkBuddy`、`--version 5.13.2`、
`--timeout-ms 15000`。也可以用环境变量 `WB_TURING_SDK_DIR` 等。脚本只打印令牌长度，不打印正文。`generate.cjs` 与内置供给器一致：`configure` 传第 4 参 `false` / `TURING_KEYCHAIN_STORAGE=0` 关闭系统钥匙串写入（不改写桌面端本机凭据，上游 PR #459），`includesOutdatedMessage: true`、`timeoutMs` 内部提前 2s 并带进程级超时看门狗（超时退出码 2，绝不悬挂）；在存在 `turing-sdk-variant.json` 目录标记的内置供给器模式下会先校验 `variant == "domestic"` 再加载 SDK（`generate.cjs` 支持 `--channel` 自定义，故不强制 domestic 标记）。

> **宿主消息泵（macOS / Windows 原生直跑，对照 justinhub `428b4fa6`）**：TuringShield 的异步回调挂在宿主 UI 循环（macOS `CFRunLoop` / Windows 消息队列）上，纯 Node 的 libuv 循环不会推它——以前直接 `node generate.cjs` 在 macOS 上会空等到超时。现在 `generate.cjs` 在 `darwin` / `win32`（含 Wine 下 Windows `node.exe` 配宿主 `x86_64-w64-mingw32-gcc`）会现场用 `clang` / `cl` / `clang-cl` 编译一个极小的临时 N-API 消息泵（单次编译 20s 超时，临时目录用完即删），每 15ms 推一次宿主消息循环；**没有编译器或编译失败自动回落无泵直连 SDK**，不报错退出。

#### Windows

1. 找到已安装的官方 WorkBuddy 的 `resources\app.asar.unpacked\native\turing-sdk`。
2. 不装 Node 也能用桌面端自带的 Electron 以 Node 模式跑：
   ```powershell
   $env:ELECTRON_RUN_AS_NODE = "1"
   & "C:\path\to\WorkBuddy-app.exe" scripts\device-token\generate.cjs `
     --sdk "C:\path\to\resources\app.asar.unpacked\native\turing-sdk" `
     --out "C:\workbuddy\device-token.txt" --push http://127.0.0.1:7863 --api-key <key>
   ```
3. 任务计划程序每 3 分钟跑一次；网关如果在另一台机器，用 `--push` 免共享文件。
   （网关和桌面端在同一台机器时直接用上面的内置供给器更省事。）

#### Linux + Wine（无 Windows 主机）

1. `sudo apt-get install -y --no-install-recommends wine64`。
2. 拷贝官方 Windows 版 `native/turing-sdk` 目录和 Windows 版 `node.exe`（Node 22）到
   `/opt/turing-linux/`。
3. 推荐直接用内置供给器（`device_token_sdk_dir` + `device_token_node` 指向
   `/opt/turing-linux/node.exe`），无需 systemd timer。若坚持用脚本，记得
   **stdout/stderr 重定向到临时文件**再读（wineserver 可能继承管道句柄导致调用方永久卡住）。
4. 外部脚本 + systemd timer 示例（每 3 分钟）：
   ```ini
   # /etc/systemd/system/wb-device-token.service
   [Service]
   Type=oneshot
   ExecStart=/usr/bin/wine64 /opt/turing-linux/node.exe /opt/turing-linux/generate.cjs \
     --sdk Z:\\opt\\turing-linux\\turing-sdk --out Z:\\var\\lib\\workbuddy\\device-token.txt \
     --push http://127.0.0.1:7863 --api-key <key>
   ```
   `wb-device-token.timer`：`OnBootSec=15s`、`OnUnitActiveSec=180s`、`Unit=wb-device-token.service`。

#### macOS 官方客户端（Inspector 免 Wine，官方 WorkBuddy.app 运行中）

macOS 上 SDK 动态库为 arm64/x86_64 Mach-O，Linux Wine 不适用，也不依赖解包 SDK：若本机已运行官方
`WorkBuddy.app`，`scripts/device-token/generate-macos-inspector.cjs` 经回环 `127.0.0.1:9229` 的
Node Inspector（CDP）调用官方主进程已加载的 `main/turing-sdk.js` 里的 `fetchDeviceToken()`，
取得原生 `v3:` 令牌（上游 PR #455，含 `909a2fa` 安全说明）。需要 macOS、官方 WorkBuddy 正在运行、
**Node.js 22+**（内置 WebSocket / fetch）。

```bash
# 仅写文件
node scripts/device-token/generate-macos-inspector.cjs --out /tmp/wb-device-token/device-token.txt

# 写文件同时按号推送到面板（与 generate.cjs 相同的 --out / --push / --uid / --ttl 用法）
node scripts/device-token/generate-macos-inspector.cjs \
  --out /tmp/wb-device-token/device-token.txt \
  --push http://127.0.0.1:7863 --api-key <面板 api_key> --uid <uid> --ttl 600
```

脚本先探测 `127.0.0.1:9229/json/list`；没有 Inspector 时找到正在运行的官方 WorkBuddy 主进程并发送
`SIGUSR1` 打开只监听回环的 Inspector，再通过 CDP 读取已加载的 Turing SDK 服务。可选 `--app <WorkBuddy.app 路径>`
与 `--timeout-ms 15000`。只输出令牌长度，不打印令牌正文；多号场景按 uid 分别调用（每次生成不同令牌）
再推到 `/panel/api/accounts/<uid>/device_token`。脚本默认令牌上限 **131072 字节 = 128 KiB**
（可用环境变量 `DEVICE_TOKEN_MAX_LEN` 覆盖，与网关 `device_token_max_len` 默认一致）。

> **安全提醒（上游 `909a2fa`）**：`SIGUSR1` 打开的 9229 调试端口在脚本退出后**不会自动关闭**（Node 无法从外部撤销），
> 在官方客户端重启前一直开着——它虽只监听 `127.0.0.1`，但本机任意进程都能借它在官方客户端主进程里执行代码
> （主进程持有账号令牌）。定时取令牌期间不要把 9229 暴露到公网；**不再需要定时取令牌后，重启一次官方 WorkBuddy 即可关掉 9229**。

#### Docker / NAS（外部供给器写文件时）

挂载**目录**而不是单文件（宿主机 `mv` 原子替换会让单文件 bind mount 脱钩）：
`-v /host/turing-token:/app/turing-token:ro`，网关填容器内路径 `/app/turing-token/device-token.txt`。
宿主机更新后最多 5 秒热读到（或 `POST /panel/api/device_token/refresh` 立即刷新）。

## 2. 网关侧接入

三种方式（可叠加，按下面优先级解析）：

1. **按号推送**：`PUT /panel/api/accounts/{uid}/device_token`
2. **`upstream.device_token_file`**：普通文件，或**按号目录**（`<dir>/<uid>.txt` → `<dir>/<uid>`，
   缺号严格不回退，避免串号；登录发起阶段读 `default.txt`）
3. **全局推送**：`PUT /panel/api/device_token`
4. 账号凭证文件里的 `device_token`
5. **`upstream.device_token`** 静态全局兜底（启用按号推送且无全局推送时，未推送的 uid 不回退本项）

`upstream.device_token_file` / `device_token` / `device_token_intl` / `device_token_max_len` 面板保存配置即热生效，无需重启（最后一项默认 131072 字节 = 128 KiB，环境变量 `WB2A_DEVICE_TOKEN_MAX_LEN`；背景见 issue #441）。

### 面板推送 API（Bearer 面板 `api_key`）

```bash
# 全局推送（ttl_seconds 可选 0..86400，0 = 不设硬过期）
curl -fsS -X PUT "http://127.0.0.1:7863/panel/api/device_token" \
  -H "Authorization: Bearer <key>" -H "Content-Type: application/json" \
  -d '{"token":"v3:...","ttl_seconds":600}'

# 按号推送（多号各自独立令牌，推荐）
curl -fsS -X PUT "http://127.0.0.1:7863/panel/api/accounts/<uid>/device_token" \
  -H "Authorization: Bearer <key>" -H "Content-Type: application/json" \
  -d '{"token":"v3:..."}'

# 脱敏状态（只有前缀/长度/来源/过期，不回显正文）
curl -fsS "http://127.0.0.1:7863/panel/api/device_token" -H "Authorization: Bearer <key>"

# 立即重读文件并淘汰过期推送
curl -fsS -X POST "http://127.0.0.1:7863/panel/api/device_token/refresh" -H "Authorization: Bearer <key>"

# 清除全局 / 清除某号 / 清除全部
curl -fsS -X DELETE "http://127.0.0.1:7863/panel/api/device_token" -H "Authorization: Bearer <key>"
curl -fsS -X DELETE "http://127.0.0.1:7863/panel/api/accounts/<uid>/device_token" -H "Authorization: Bearer <key>"
curl -fsS -X DELETE "http://127.0.0.1:7863/panel/api/device_token?all=1" -H "Authorization: Bearer <key>"
```

推送令牌只驻留内存、不落盘；删除账号会自动清理该号推送。最多 2048 个按号条目。

### 国际版开关

`upstream.device_token_intl`（默认 `false`）只让 CN 账号（以及 CN 登录站点）携带该头；
国际版共用同一设备令牌会让多个号被关联。需要时设为 `true` 或环境变量 `WB2A_DEVICE_TOKEN_INTL=1`。

### 关键一步：重新登录 CN 号

已经创建/已被吊销的旧会话，事后补令牌不会恢复。确认文件或推送已就绪后，对 CN 号重新
OAuth 扫码登录一次；登录 `auth/state`、`auth/token` 会带上令牌并把该值写进账号文件。
（登录只读 `CODEBUDDY_LOGIN_DEVICE_TOKEN(_FILE)` 与全局/默认来源，不读按号推送。）

## 3. 多号隔离提醒

- 全局单文件/全局推送 = 所有 CN 号共用同一台设备令牌，上游会把这些号关联成同一设备。
  多号建议用**按号目录**或**按号推送**。
- 但同一台机器跑同一套官方 SDK 只能生成同一设备的令牌；要让每个号有不同设备画像，
  需要不同机器，或用社区更重的方案（`ithtelab/workbuddy-manager` 的 Frida 替换设备画像，
  需 Windows / Wine + 官方 DLL）。本仓不打包这类运行时。
- 社区参考：`niyouqianma/workbuddy2api-hub`（MIT，`docs/DEVICE-TOKEN.md`）、
  `yreidev/workbuddy2api-panel`（AGPL，`docs/device-token.md`）、
  `cv-superding/WorkBuddy-Switch2api`（MIT，`device_token.rs`，实测令牌长度）。
